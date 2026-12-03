// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package googlereader

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/sync/errgroup"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/mux"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/http/route"
	"miniflux.app/v2/internal/integration"
	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/mediaproxy"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/reader/fetcher"
	mff "miniflux.app/v2/internal/reader/handler"
	mfs "miniflux.app/v2/internal/reader/subscription"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/template"
	"miniflux.app/v2/internal/urllib"
	"miniflux.app/v2/internal/validator"
)

const (
	LoginPath  = "/accounts/ClientLogin"
	PathPrefix = "/reader/api/0"
)

type handler struct {
	store     *storage.Storage
	router    *mux.ServeMux
	templates *template.Engine
}

var (
	errEmptyFeedTitle   = errors.New("googlereader: empty feed title")
	errFeedNotFound     = errors.New("googlereader: feed not found")
	errCategoryNotFound = errors.New("googlereader: category not found")
	errSimultaneously   = fmt.Errorf("googlereader: %s and %s should not be supplied simultaneously", keptUnreadStreamSuffix, readStreamSuffix)

	errInvalidFeedStream   = errors.New("googlereader: invalid feed stream")
	errInvalidSubscription = errors.New("googlereader: invalid subscription")
)

// Serve handles Google Reader API calls.
func Serve(m *mux.ServeMux, store *storage.Storage, t *template.Engine) {
	h := &handler{store: store, router: m, templates: t}
	m.HandleFunc(LoginPath, h.clientLogin)

	m = m.PrefixGroup(PathPrefix)
	m.Use(WithKeyAuth(store), requestUserSession)

	m.HandleFunc("/", response.JSON(h.serveHandler))
	m.HandleFunc("/token", h.tokenHandler)
	m.HandleFunc("/edit-tag", h.editTagHandler)
	m.HandleFunc("/rename-tag", h.renameTagHandler)
	m.HandleFunc("/disable-tag", h.disableTagHandler)
	m.HandleFunc("/tag/list", response.JSON(h.tagListHandler))
	m.HandleFunc("/user-info", response.JSON(h.userInfoHandler))
	m.HandleFunc("/subscription/list", response.JSON(h.subscriptionListHandler))
	m.HandleFunc("/subscription/edit", h.editSubscriptionHandler)
	m.HandleFunc("/subscription/quickadd", response.JSON(h.quickAddHandler))
	m.HandleFunc("/stream/items/ids", response.JSON(h.streamItemIDsHandler))
	m.NameHandleFunc("/stream/items/contents",
		response.JSON(h.streamItemContentsHandler), "StreamItemsContents")
	m.HandleFunc("/mark-all-as-read", h.markAllAsReadHandler)
}

// checkAndSimplifyTags returns the read and starred states requested by the
// added and removed tags. kept-unread is stored as ReadStream=false, so
// a=read&r=kept-unread both mean read and are accepted. Tags are rejected only
// when they ask for opposite states, like a=read&r=read.
func checkAndSimplifyTags(addTags, removeTags []Stream) (map[StreamType]bool, error) {
	tags := make(map[StreamType]bool)
	for _, s := range addTags {
		switch s.Type {
		case ReadStream:
			if read, ok := tags[ReadStream]; ok && !read {
				return nil, errSimultaneously
			}
			tags[ReadStream] = true
		case KeptUnreadStream:
			if read, ok := tags[ReadStream]; ok && read {
				return nil, errSimultaneously
			}
			tags[ReadStream] = false
		case StarredStream:
			tags[StarredStream] = true
		case BroadcastStream, LikeStream:
			slog.Debug("Broadcast & Like tags are not implemented!")
		default:
			return nil, fmt.Errorf("googlereader: unsupported tag type: %s", s.Type)
		}
	}
	for _, s := range removeTags {
		switch s.Type {
		case ReadStream:
			if read, ok := tags[ReadStream]; ok && read {
				return nil, errSimultaneously
			}
			tags[ReadStream] = false
		case KeptUnreadStream:
			if read, ok := tags[ReadStream]; ok && !read {
				return nil, errSimultaneously
			}
			tags[ReadStream] = true
		case StarredStream:
			if starred, ok := tags[StarredStream]; ok && starred {
				return nil, fmt.Errorf("googlereader: %s should not be supplied for add and remove simultaneously", starredStreamSuffix)
			}
			tags[StarredStream] = false
		case BroadcastStream, LikeStream:
			slog.Debug("Broadcast & Like tags are not implemented!")
		default:
			return nil, fmt.Errorf("googlereader: unsupported tag type: %s", s.Type)
		}
	}

	return tags, nil
}

func checkOutputFormat(r *http.Request) error {
	var output string
	if r.Method == http.MethodPost {
		err := r.ParseForm()
		if err != nil {
			return fmt.Errorf("googlereader: failed parse form: %w", err)
		}
		output = r.Form.Get("output")
	} else {
		output = request.QueryStringParam(r, "output", "")
	}
	if output != "json" {
		err := errors.New("googlereader: only json output is supported")
		return err
	}
	return nil
}

func (h *handler) clientLogin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := logging.FromContext(ctx).With(
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))
	log.Debug("[GoogleReader] Handle /accounts/ClientLogin",
		slog.String("handler", "clientLoginHandler"))

	if err := r.ParseForm(); err != nil {
		log.Warn("[GoogleReader] Could not parse request form data",
			slog.Bool("authentication_failed", true),
			slog.Any("error", err))
		response.UnauthorizedJSON(w, r)
		return
	}

	username := r.Form.Get("Email")
	password := r.Form.Get("Passwd")
	if username == "" || password == "" {
		log.Warn("[GoogleReader] Empty username or password",
			slog.Bool("authentication_failed", true))
		response.UnauthorizedJSON(w, r)
		return
	}
	log = log.With(slog.String("username", username))

	const invalidUserMsg = "[GoogleReader] Invalid username or password"
	user, err := h.store.UserByUsername(ctx, username)
	if err != nil {
		log.Warn(invalidUserMsg,
			slog.Bool("authentication_failed", true),
			slog.Any("error", err))
		response.UnauthorizedJSON(w, r)
		return
	}

	if user == nil || !user.Integration().GoogleReaderEnabled {
		// Perform a dummy bcrypt comparison against the hashed `password` string to
		// avoid leaking whether the user exists via response timing.
		dummyHash := []byte("$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy")
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		log.Warn(invalidUserMsg,
			slog.Bool("authentication_failed", true),
			slog.String("error",
				"unable find user with google reader integration enabled"))
		response.UnauthorizedJSON(w, r)
		return
	}

	err = bcrypt.CompareHashAndPassword(
		[]byte(user.Integration().GoogleReaderPassword),
		[]byte(password))
	if err != nil {
		log.Warn(invalidUserMsg,
			slog.Bool("authentication_failed", true),
			slog.Any("error", err))
		response.UnauthorizedJSON(w, r)
		return
	}
	log.Info("[GoogleReader] User authenticated successfully",
		slog.Bool("authentication_successful", true))

	if err := h.store.SetLastLogin(ctx, user.ID); err != nil {
		log.Warn("[GoogleReader] Unable update last login",
			slog.Bool("authentication_successful", true),
			slog.Any("error", err))
		response.UnauthorizedJSON(w, r)
		return
	}

	sess, err := h.store.CreateAppSessionForUser(ctx, user, r.UserAgent(),
		request.ClientIP(r))
	if err != nil {
		log.Warn("[GoogleReader] Unable create user session",
			slog.Bool("authentication_successful", true),
			slog.Any("error", err))
		response.UnauthorizedJSON(w, r)
		return
	}

	token := sess.ID
	log.Debug("[GoogleReader] Created token", slog.String("token", token))

	result := LoginResponse{SID: token, LSID: token, Auth: token}
	if r.Form.Get("output") == "json" {
		response.MarshalJSON(w, r, &result)
		return
	}
	response.Text(w, r, result.String())
}

func (h *handler) tokenHandler(w http.ResponseWriter, r *http.Request) {
	log := logging.FromContext(r.Context()).With(
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))

	log.Debug("[GoogleReader] Handle /token",
		slog.String("handler", "tokenHandler"))

	if !request.IsAuthenticated(r) {
		log.Warn("[GoogleReader] User is not authenticated")
		response.UnauthorizedJSON(w, r)
		return
	}

	token := request.GoogleReaderToken(r)
	if token == "" {
		log.Warn("[GoogleReader] User does not have token",
			slog.Int64("user_id", request.UserID(r)))
		response.UnauthorizedJSON(w, r)
		return
	}

	log.Debug("[GoogleReader] Token handler",
		slog.Int64("user_id", request.UserID(r)),
		slog.String("token", token))
	response.Text(w, r, token)
}

func (h *handler) editTagHandler(w http.ResponseWriter, r *http.Request) {
	user := request.User(r)
	clientIP := request.ClientIP(r)
	ctx := r.Context()
	log := logging.FromContext(ctx).With(
		slog.String("handler", "editTagHandler"),
		slog.String("client_ip", clientIP),
		slog.String("user_agent", r.UserAgent()),
		slog.Int64("user_id", user.ID))
	log.Debug("[GoogleReader] Handle /edit-tag")

	if err := r.ParseForm(); err != nil {
		response.BadRequestJSON(w, r, err)
		return
	}

	addTags, err := getStreams(r.PostForm[paramTagsAdd], user.ID)
	if err != nil {
		response.BadRequestJSON(w, r, err)
		return
	}

	removeTags, err := getStreams(r.PostForm[paramTagsRemove], user.ID)
	if err != nil {
		response.BadRequestJSON(w, r, err)
		return
	}

	if len(addTags) == 0 && len(removeTags) == 0 {
		response.BadRequestJSON(w, r, errors.New(
			"googlreader: add or/and remove tags should be supplied"))
		return
	}

	tags, err := checkAndSimplifyTags(addTags, removeTags)
	if err != nil {
		response.BadRequestJSON(w, r, err)
		return
	}

	itemIDs, err := parseItemIDsFromRequest(r)
	if err != nil {
		response.BadRequestJSON(w, r, err)
		return
	}

	log.Debug("[GoogleReader] Edited tags",
		slog.Any("item_ids", itemIDs),
		slog.Any("tags", tags))

	entries, err := h.store.NewEntryQueryBuilder(user.ID).
		WithEntryIDs(itemIDs).
		WithoutStatus(model.EntryStatusRemoved).
		GetEntries(ctx)
	if err != nil {
		response.ServerErrorJSON(w, r, err)
		return
	}

	var n int
	readEntryIDs := make([]int64, 0)
	unreadEntryIDs := make([]int64, 0)
	starredEntryIDs := make([]int64, 0)
	unstarredEntryIDs := make([]int64, 0)
	for _, entry := range entries {
		if markRead, exists := tags[ReadStream]; exists {
			switch entry.Status {
			case model.EntryStatusUnread:
				if markRead {
					readEntryIDs = append(readEntryIDs, entry.ID)
				}
			case model.EntryStatusRead:
				if !markRead {
					unreadEntryIDs = append(unreadEntryIDs, entry.ID)
				}
			}
		}
		if markStarred, exists := tags[StarredStream]; exists {
			switch entry.Starred {
			case true:
				if !markStarred {
					unstarredEntryIDs = append(unstarredEntryIDs, entry.ID)
				}
			default:
				if markStarred {
					starredEntryIDs = append(starredEntryIDs, entry.ID)
					// filter the original array
					entries[n] = entry
					n++
				}
			}
		}
	}
	entries = entries[:n]

	g, ctx := errgroup.WithContext(ctx)
	if len(readEntryIDs) > 0 {
		g.Go(func() error {
			return h.store.SetEntriesStatus(ctx, user.ID, readEntryIDs,
				model.EntryStatusRead)
		})
	}

	if len(unreadEntryIDs) > 0 {
		g.Go(func() error {
			return h.store.SetEntriesStatus(ctx, user.ID, unreadEntryIDs,
				model.EntryStatusUnread)
		})
	}

	if len(unstarredEntryIDs) > 0 {
		g.Go(func() error {
			return h.store.SetEntriesBookmarkedState(ctx, user.ID, unstarredEntryIDs,
				false)
		})
	}

	if len(starredEntryIDs) > 0 {
		g.Go(func() error {
			return h.store.SetEntriesBookmarkedState(ctx, user.ID, starredEntryIDs,
				true)
		})
	}

	if err := g.Wait(); err != nil {
		response.ServerErrorJSON(w, r, err)
		return
	}

	for _, entry := range entries {
		integration.SendEntry(ctx, entry, user)
	}
	response.Text(w, r, "OK")
}

func (h *handler) quickAddHandler(w http.ResponseWriter, r *http.Request,
) (*QuickAddResponse, error) {
	user := request.User(r)
	clientIP := request.ClientIP(r)
	ctx := r.Context()
	log := logging.FromContext(ctx).With(
		slog.String("handler", "quickAddHandler"),
		slog.String("client_ip", clientIP),
		slog.String("user_agent", r.UserAgent()),
		slog.Int64("user_id", user.ID))
	log.Debug("[GoogleReader] Handle /subscription/quickadd")

	if err := r.ParseForm(); err != nil {
		return nil, response.WrapBadRequest(err)
	}

	feedURL := r.Form.Get(paramQuickAdd)
	if !urllib.IsAbsoluteURL(feedURL) {
		return nil, response.WrapBadRequest(fmt.Errorf(
			"googlereader: invalid URL: %s", feedURL))
	}

	subscriptions, lerr := mfs.
		NewSubscriptionFinder().
		FindSubscriptions(ctx, fetcher.NewRequestBuilder(), feedURL,
			user.Integration().RSSBridgeURLIfEnabled(),
			user.Integration().RSSBridgeTokenIfEnabled())
	if lerr != nil {
		return nil, response.WrapServerError(lerr)
	}

	if len(subscriptions) == 0 {
		return &QuickAddResponse{NumResults: 0}, nil
	}

	toSubscribe := Stream{FeedStream, subscriptions[0].URL}
	category := Stream{NoStream, ""}
	feed, err := h.subscribe(ctx, toSubscribe, category, "", user.ID)
	if err != nil {
		return nil, wrapErrorResponse(err)
	}

	log.Debug("[GoogleReader] Added a new feed",
		slog.String("feed_url", feed.FeedURL))

	return &QuickAddResponse{
		NumResults: 1,
		Query:      feed.FeedURL,
		StreamID:   FeedStreamID(feed.ID),
		StreamName: feed.Title,
	}, nil
}

func getFeed(ctx context.Context, stream Stream, store *storage.Storage,
	userID int64,
) (*model.Feed, error) {
	id, err := getFeedID(stream)
	if err != nil {
		return nil, err
	}
	return store.FeedByID(ctx, userID, id)
}

// getFeedID returns the ID of a feed stream, and rejects invalid feed streams.
func getFeedID(stream Stream) (int64, error) {
	feedID, err := strconv.ParseInt(stream.ID, 10, 64)
	if err != nil || stream.Type != FeedStream || feedID <= 0 {
		return 0, fmt.Errorf("%w: %s", errInvalidFeedStream, stream)
	}
	return feedID, nil
}

func getOrCreateCategory(ctx context.Context, streamCategory Stream,
	store *storage.Storage, userID int64,
) (*model.Category, error) {
	if streamCategory.ID == "" {
		category, err := store.FirstCategory(ctx, userID)
		if err != nil {
			return nil, err
		} else if category == nil {
			return nil, errCategoryNotFound
		}
		return category, nil
	}

	category, err := store.CategoryByTitle(ctx, userID, streamCategory.ID)
	if err != nil {
		return nil, err
	} else if category == nil {
		return store.CreateCategory(ctx, userID, &model.CategoryCreationRequest{
			Title: streamCategory.ID,
		})
	}
	return category, nil
}

func (h *handler) subscribe(ctx context.Context, newFeed, category Stream, title string,
	userID int64,
) (*model.Feed, error) {
	destCategory, err := getOrCreateCategory(ctx, category, h.store, userID)
	if err != nil {
		return nil, err
	}

	createRequest := model.FeedCreationRequest{
		FeedURL:    newFeed.ID,
		CategoryID: destCategory.ID,
	}
	lerr := validator.ValidateFeedCreation(ctx, h.store, userID, &createRequest)
	if lerr != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidSubscription, lerr)
	}

	feed, lwerr := mff.New(h.store, userID, h.templates).FromRequest(ctx,
		&createRequest)
	if lwerr != nil {
		return nil, lwerr
	}

	if title != "" {
		modifyRequest := model.FeedModificationRequest{
			Title: &title,
		}
		modifyRequest.Patch(feed)
		if err := h.store.UpdateFeed(ctx, feed); err != nil {
			return nil, err
		}
	}
	return feed, nil
}

func unsubscribe(ctx context.Context, streams []Stream, store *storage.Storage,
	userID int64,
) error {
	// Check every stream before removing any feed.
	feedIDs := make([]int64, len(streams))
	for i, stream := range streams {
		feedID, err := getFeedID(stream)
		if err != nil {
			return err
		}
		feedIDs[i] = feedID
	}

	if err := store.RemoveMultipleFeeds(ctx, userID, feedIDs); err != nil {
		return err
	}
	return nil
}

func rename(ctx context.Context, feedStream Stream, title string,
	store *storage.Storage, userID int64,
) error {
	logging.FromContext(ctx).Debug("[GoogleReader] Renaming feed",
		slog.Int64("user_id", userID),
		slog.Any("feed_stream", feedStream),
		slog.String("new_title", title))

	if title == "" {
		return errEmptyFeedTitle
	}

	feed, err := getFeed(ctx, feedStream, store, userID)
	if err != nil {
		return err
	} else if feed == nil {
		return errFeedNotFound
	}

	modifyRequest := model.FeedModificationRequest{Title: &title}
	modifyRequest.Patch(feed)
	return store.UpdateFeed(ctx, feed)
}

func move(ctx context.Context, feedStream, labelStream Stream,
	store *storage.Storage, userID int64,
) error {
	logging.FromContext(ctx).Debug("[GoogleReader] Moving feed",
		slog.Int64("user_id", userID),
		slog.Any("feed_stream", feedStream),
		slog.Any("label_stream", labelStream))

	feed, err := getFeed(ctx, feedStream, store, userID)
	if err != nil {
		return err
	} else if feed == nil {
		return errFeedNotFound
	}

	category, err := getOrCreateCategory(ctx, labelStream, store, userID)
	if err != nil {
		return err
	} else if category == nil {
		return errCategoryNotFound
	}

	modifyRequest := model.FeedModificationRequest{CategoryID: &category.ID}
	modifyRequest.Patch(feed)
	return store.UpdateFeed(ctx, feed)
}

func (h *handler) feedIconURL(f *model.Feed) string {
	if f.Icon == nil || f.Icon.ExternalId() == "" {
		return ""
	}
	return config.RootURL() + route.Path(h.router, "feedIcon", "externalIconID",
		f.Icon.ExternalId())
}

func (h *handler) editSubscriptionHandler(w http.ResponseWriter,
	r *http.Request,
) {
	ctx := r.Context()
	userID := request.UserID(r)

	logging.FromContext(ctx).Debug("[GoogleReader] Handle /subscription/edit",
		slog.String("handler", "editSubscriptionHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()),
		slog.Int64("user_id", userID),
	)

	if err := r.ParseForm(); err != nil {
		response.BadRequestJSON(w, r, err)
		return
	}

	streamIds, err := getStreams(r.Form[paramStreamID], userID)
	if err != nil || len(streamIds) == 0 {
		response.BadRequestJSON(w, r, errors.New(
			"googlereader: no valid stream IDs provided"))
		return
	}

	newLabel, err := getStream(r.Form.Get(paramTagsAdd), userID)
	if err != nil {
		response.BadRequestJSON(w, r, fmt.Errorf(
			"googlereader: invalid data in %s", paramTagsAdd))
		return
	}

	title := r.Form.Get(paramTitle)
	action := r.Form.Get(paramSubscribeAction)

	switch action {
	case "subscribe":
		_, err := h.subscribe(ctx, streamIds[0], newLabel, title, userID)
		if err != nil {
			sendErrorResponse(w, r, err)
			return
		}
	case "unsubscribe":
		err := unsubscribe(ctx, streamIds, h.store, userID)
		if err != nil {
			sendErrorResponse(w, r, err)
			return
		}
	case "edit":
		if title != "" {
			err := rename(ctx, streamIds[0], title, h.store, userID)
			if err != nil {
				sendErrorResponse(w, r, err)
				return
			}
		}

		if r.Form.Has(paramTagsAdd) {
			if newLabel.Type != LabelStream {
				response.BadRequestJSON(w, r, errors.New("destination must be a label"))
				return
			}

			err := move(ctx, streamIds[0], newLabel, h.store, userID)
			if err != nil {
				sendErrorResponse(w, r, err)
				return
			}
		}
	default:
		response.BadRequestJSON(w, r, fmt.Errorf(
			"googlereader: unrecognized action %s", action))
		return
	}

	response.Text(w, r, "OK")
}

func (h *handler) streamItemContentsHandler(w http.ResponseWriter,
	r *http.Request,
) (*StreamContentItemsResponse, error) {
	user := request.User(r)
	ctx := r.Context()
	log := logging.FromContext(ctx).With(
		slog.String("handler", "streamItemContentsHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()),
		slog.Int64("user_id", user.ID))
	log.Debug("[GoogleReader] Handle /stream/items/contents")

	if err := checkOutputFormat(r); err != nil {
		return nil, response.WrapBadRequest(err)
	}

	if err := r.ParseForm(); err != nil {
		return nil, response.WrapBadRequest(err)
	}

	modifiers, err := parseStreamFilterFromRequest(r, user)
	if err != nil {
		return nil, response.WrapBadRequest(err)
	}

	log.Debug("[GoogleReader] Request Modifiers",
		slog.Any("modifiers", modifiers))

	itemIDs, err := parseItemIDsFromRequest(r)
	if err != nil {
		return nil, response.WrapBadRequest(err)
	}

	log.Debug("[GoogleReader] Fetching item contents",
		slog.Any("item_ids", itemIDs))

	entries, err := h.store.NewEntryQueryBuilder(user.ID).
		WithContent(true).
		WithEntryIDs(itemIDs).
		WithoutStatus(model.EntryStatusRemoved).
		WithSorting(model.DefaultSortingOrder, modifiers.SortDirection).
		GetEntries(ctx)
	if err != nil {
		return nil, response.WrapServerError(err)
	}

	result := &StreamContentItemsResponse{
		Direction: "ltr",
		ID:        "user/-/state/com.google/reading-list",
		Title:     "Reading List",
		Updated:   time.Now().Unix(),
		Self: []ContentHREF{
			{HREF: config.RootURL() + route.Path(h.router, "StreamItemsContents")},
		},
		Author: user.Username,
	}

	streamPrefix := fmt.Sprintf(userStreamPrefix, user.ID)
	userReadingList := streamPrefix + readingListStreamSuffix
	userRead := streamPrefix + readStreamSuffix
	userStarred := streamPrefix + starredStreamSuffix

	labelPrefix := fmt.Sprintf(userLabelPrefix, user.ID)
	items := make([]ContentItem, len(entries))
	for i, entry := range entries {
		enclosures := make([]ContentItemEnclosure, len(entry.Enclosures()))
		for j, enclosure := range entry.Enclosures() {
			enclosures[j] = ContentItemEnclosure{
				URL:  enclosure.URL,
				Type: enclosure.MimeType,
			}
		}

		categories := make([]string, 0, 4)
		categories = append(categories, userReadingList)
		if entry.Feed.Category.Title != "" {
			categories = append(categories, labelPrefix+entry.Feed.Category.Title)
		}
		if entry.Status == model.EntryStatusRead {
			categories = append(categories, userRead)
		}
		if entry.Starred {
			categories = append(categories, userStarred)
		}

		entry.Content = mediaproxy.RewriteDocumentWithAbsoluteProxyURL(
			h.router, entry.Content)
		mediaproxy.ProxifyEnclosures(h.router, entry.Enclosures())

		items[i] = ContentItem{
			ID:            LongItemID(entry.ID),
			Title:         entry.Title,
			Author:        entry.Author,
			TimestampUsec: strconv.FormatInt(entry.Date.UnixMicro(), 10),
			CrawlTimeMsec: strconv.FormatInt(entry.CreatedAt.UnixMilli(), 10),
			Published:     entry.Date.Unix(),
			Updated:       entry.ChangedAt.Unix(),
			Categories:    categories,
			Canonical:     []ContentHREF{{HREF: entry.URL}},
			Alternate:     []ContentHREFType{{HREF: entry.URL, Type: "text/html"}},
			Content: ContentItemContent{
				Direction: "ltr",
				Content:   entry.Content,
			},
			Summary: ContentItemContent{
				Direction: "ltr",
				Content:   entry.Content,
			},
			Origin: ContentItemOrigin{
				StreamID: FeedStreamID(entry.FeedID),
				Title:    entry.Feed.Title,
				HTMLUrl:  entry.Feed.SiteURL,
			},
			Enclosure: enclosures,
		}
	}

	result.Items = items
	return result, nil
}

func (h *handler) disableTagHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID := request.UserID(r)

	logging.FromContext(ctx).Debug("[GoogleReader] Handle /disable-tags",
		slog.String("handler", "disableTagHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()),
		slog.Int64("user_id", userID))

	if err := r.ParseForm(); err != nil {
		response.BadRequestJSON(w, r, err)
		return
	}

	streams, err := getStreams(r.Form[paramStreamID], userID)
	if err != nil {
		response.BadRequestJSON(w, r, fmt.Errorf(
			"googlereader: invalid data in %s", paramStreamID))
		return
	} else if len(streams) == 0 {
		response.BadRequestJSON(w, r, fmt.Errorf(
			"googlereader: missing %s parameter", paramStreamID))
		return
	}

	titles := make([]string, len(streams))
	for i, stream := range streams {
		if stream.Type != LabelStream {
			response.BadRequestJSON(w, r, errors.New(
				"googlereader: only labels are supported"))
			return
		}
		titles[i] = stream.ID
	}

	err = h.store.RemoveAndReplaceCategoriesByName(ctx, userID, titles)
	if errors.Is(err, storage.ErrLastCategory) {
		response.BadRequestJSON(w, r, err)
	} else if err != nil {
		response.ServerErrorJSON(w, r, err)
		return
	}
	response.Text(w, r, "OK")
}

func (h *handler) renameTagHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID := request.UserID(r)

	logging.FromContext(ctx).Debug("[GoogleReader] Handle /rename-tag",
		slog.String("handler", "renameTagHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))

	if err := r.ParseForm(); err != nil {
		response.BadRequestJSON(w, r, err)
		return
	}

	source, err := getStream(r.Form.Get(paramStreamID), userID)
	if err != nil {
		response.BadRequestJSON(w, r, fmt.Errorf(
			"googlereader: invalid data in %s", paramStreamID))
		return
	}

	destination, err := getStream(r.Form.Get(paramDestination), userID)
	if err != nil {
		response.BadRequestJSON(w, r, fmt.Errorf(
			"googlereader: invalid data in %s", paramDestination))
		return
	}

	if source.Type != LabelStream || destination.Type != LabelStream {
		response.BadRequestJSON(w, r, errors.New(
			"googlereader: only labels supported"))
		return
	} else if destination.ID == "" {
		response.BadRequestJSON(w, r, errors.New(
			"googlereader: empty destination name"))
		return
	}

	category, err := h.store.CategoryByTitle(ctx, userID, source.ID)
	if err != nil {
		response.ServerErrorJSON(w, r, err)
		return
	} else if category == nil {
		response.NotFoundJSON(w, r)
		return
	}

	modifyRequest := model.CategoryModificationRequest{
		Title: new(destination.ID),
	}
	lerr := validator.ValidateCategoryModification(ctx, h.store, userID,
		category.ID, &modifyRequest)
	if lerr != nil {
		response.BadRequestJSON(w, r, lerr)
		return
	}

	modifyRequest.Patch(category)
	affected, err := h.store.UpdateCategory(ctx, category)
	if err != nil {
		response.ServerErrorJSON(w, r, err)
		return
	} else if !affected {
		response.NotFoundJSON(w, r)
		return
	}
	response.Text(w, r, "OK")
}

func (h *handler) tagListHandler(w http.ResponseWriter, r *http.Request,
) (*TagsResponse, error) {
	ctx := r.Context()
	userID := request.UserID(r)

	logging.FromContext(ctx).Debug("[GoogleReader] Handle /tags/list",
		slog.String("handler", "tagListHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))

	if err := checkOutputFormat(r); err != nil {
		return nil, response.WrapBadRequest(err)
	}

	result := &TagsResponse{}
	categories, err := h.store.Categories(ctx, userID)
	if err != nil {
		return nil, response.WrapServerError(err)
	}

	result.Tags = make([]SubscriptionCategoryResponse, 0, len(categories)+1)
	result.Tags = append(result.Tags, SubscriptionCategoryResponse{
		ID: UserStarredStreamID(userID),
	})

	labelPrefix := fmt.Sprintf(userLabelPrefix, userID)
	for _, category := range categories {
		result.Tags = append(result.Tags, SubscriptionCategoryResponse{
			ID:    labelPrefix + category.Title,
			Label: category.Title,
			Type:  "folder",
		})
	}
	return result, nil
}

func (h *handler) subscriptionListHandler(w http.ResponseWriter,
	r *http.Request,
) (*SubscriptionsResponse, error) {
	ctx := r.Context()
	userID := request.UserID(r)

	logging.FromContext(ctx).Debug("[GoogleReader] Handle /subscription/list",
		slog.String("handler", "subscriptionListHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))

	if err := checkOutputFormat(r); err != nil {
		return nil, response.WrapBadRequest(err)
	}

	feeds, err := h.store.Feeds(ctx, userID)
	if err != nil {
		return nil, response.WrapServerError(err)
	}

	result := &SubscriptionsResponse{
		Subscriptions: make([]SubscriptionResponse, len(feeds)),
	}
	labelPrefix := fmt.Sprintf(userLabelPrefix, userID)
	for i, feed := range feeds {
		result.Subscriptions[i] = SubscriptionResponse{
			ID:    FeedStreamID(feed.ID),
			Title: feed.Title,
			URL:   feed.FeedURL,
			Categories: []SubscriptionCategoryResponse{
				{
					ID:    labelPrefix + feed.Category.Title,
					Label: feed.Category.Title,
					Type:  "folder",
				},
			},
			HTMLURL: feed.SiteURL,
			IconURL: h.feedIconURL(feed),
		}
	}
	return result, nil
}

func (h *handler) serveHandler(w http.ResponseWriter, r *http.Request,
) ([]string, error) {
	logging.FromContext(r.Context()).Debug(
		"[GoogleReader] API endpoint not implemented yet",
		slog.Any("request_uri", r.URL.EscapedPath()),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))
	return []string{}, nil
}

func (h *handler) userInfoHandler(w http.ResponseWriter, r *http.Request,
) (*UserInfoResponse, error) {
	ctx := r.Context()
	logging.FromContext(ctx).Debug("[GoogleReader] Handle /user-info",
		slog.String("handler", "userInfoHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))

	if err := checkOutputFormat(r); err != nil {
		return nil, response.WrapBadRequest(err)
	}

	user := request.User(r)
	userId := strconv.FormatInt(user.ID, 10)
	userInfo := &UserInfoResponse{
		UserID:        userId,
		UserName:      user.Username,
		UserProfileID: userId,
		UserEmail:     user.Username,
	}
	return userInfo, nil
}

func (h *handler) streamItemIDsHandler(w http.ResponseWriter, r *http.Request,
) (*StreamIDResponse, error) {
	ctx := r.Context()
	user := request.User(r)

	log := logging.FromContext(ctx).With(
		slog.String("handler", "streamItemIDsHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()),
		slog.Int64("user_id", user.ID))
	log.Debug("[GoogleReader] Handle /stream/items/ids")

	if err := checkOutputFormat(r); err != nil {
		return nil, response.WrapBadRequest(err)
	}

	modifiers, err := parseStreamFilterFromRequest(r, user)
	if err != nil {
		return nil, response.WrapBadRequest(err)
	}
	log.Debug("[GoogleReader] Request Modifiers",
		slog.Any("modifiers", modifiers))

	if len(modifiers.Streams) != 1 {
		return nil, response.WrapBadRequest(errors.New(
			"googlereader: only one stream type expected"))
	}

	switch modifiers.Streams[0].Type {
	case ReadingListStream:
		return h.handleReadingListStreamHandler(r, modifiers)
	case StarredStream:
		return h.handleStarredStreamHandler(r, modifiers)
	case ReadStream:
		return h.handleReadStreamHandler(r, modifiers)
	case FeedStream:
		return h.handleFeedStreamHandler(r, modifiers)
	default:
	}

	log.Warn("[GoogleReader] Unknown Stream",
		slog.Any("stream_type", modifiers.Streams[0].Type))
	return nil, response.WrapBadRequest(fmt.Errorf(
		"googlereader: unknown stream type %s", modifiers.Streams[0].Type))
}

func (h *handler) handleReadingListStreamHandler(r *http.Request,
	rm RequestModifiers,
) (*StreamIDResponse, error) {
	ctx := r.Context()
	log := logging.FromContext(ctx).With(
		slog.String("handler", "handleReadingListStreamHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))
	log.Debug("[GoogleReader] Handle ReadingListStream")

	builder := h.store.NewEntryQueryBuilder(rm.UserID)
	applyStreamFilters(logging.WithLogger(ctx, log), builder, rm)

	builder.WithoutStatus(model.EntryStatusRemoved)
	streamId, err := makeStreamIDResp(ctx, builder, &rm)
	if err != nil {
		return nil, response.WrapServerError(err)
	}
	return &streamId, nil
}

func makeStreamIDResp(ctx context.Context, builder *storage.EntryQueryBuilder,
	rm *RequestModifiers,
) (StreamIDResponse, error) {
	builder.WithDefaultIDsLimit().
		WithLimit(rm.Count).
		WithOffset(rm.Offset).
		WithSorting(model.DefaultSortingOrder, rm.SortDirection)

	if rm.StartTime > 0 {
		builder.AfterPublishedDate(time.Unix(rm.StartTime, 0))
	}
	if rm.StopTime > 0 {
		builder.BeforePublishedDate(time.Unix(rm.StopTime, 0))
	}

	g, ctx := errgroup.WithContext(ctx)
	var rawEntryIDs []int64
	g.Go(func() (err error) {
		rawEntryIDs, err = builder.GetEntryIDs(ctx)
		return err
	})

	var totalEntries int
	g.Go(func() (err error) {
		totalEntries, err = builder.CountEntries(ctx)
		return err
	})

	if err := g.Wait(); err != nil {
		//nolint:wrapcheck // this err from our package
		return StreamIDResponse{}, err
	}

	itemRefs := make([]ItemRef, len(rawEntryIDs))
	for i, entryID := range rawEntryIDs {
		itemRefs[i] = ItemRef{ID: strconv.FormatInt(entryID, 10)}
	}

	var continuation int
	if len(itemRefs)+rm.Offset < totalEntries {
		continuation = len(itemRefs) + rm.Offset
	}
	return StreamIDResponse{itemRefs, continuation}, nil
}

func (h *handler) handleStarredStreamHandler(r *http.Request,
	rm RequestModifiers,
) (*StreamIDResponse, error) {
	ctx := r.Context()
	log := logging.FromContext(ctx).With(
		slog.String("handler", "handleStarredStreamHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))
	log.Debug("[GoogleReader] Handle StarredStream")

	builder := h.store.NewEntryQueryBuilder(rm.UserID).
		WithoutStatus(model.EntryStatusRemoved).
		WithStarred(true)
	applyStreamFilters(logging.WithLogger(ctx, log), builder, rm)

	streamId, err := makeStreamIDResp(r.Context(), builder, &rm)
	if err != nil {
		return nil, response.WrapServerError(err)
	}
	return &streamId, nil
}

func (h *handler) handleReadStreamHandler(r *http.Request, rm RequestModifiers,
) (*StreamIDResponse, error) {
	ctx := r.Context()
	log := logging.FromContext(ctx).With(
		slog.String("handler", "handleStarredStreamHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))
	log.Debug("[GoogleReader] Handle ReadStream")

	builder := h.store.NewEntryQueryBuilder(rm.UserID).
		WithoutStatus(model.EntryStatusRemoved).
		WithStatus(model.EntryStatusRead)
	applyStreamFilters(logging.WithLogger(ctx, log), builder, rm)

	streamId, err := makeStreamIDResp(r.Context(), builder, &rm)
	if err != nil {
		return nil, response.WrapServerError(err)
	}
	return &streamId, nil
}

// applyStreamFilters keeps only the items in the states the request includes
// (it), and drops the items in the states it excludes (xt). Only the read and
// starred states are supported: other filters are logged and ignored.
func applyStreamFilters(ctx context.Context, builder *storage.EntryQueryBuilder,
	rm RequestModifiers,
) {
	for _, s := range rm.ExcludeTargets {
		switch s.Type {
		case ReadStream:
			builder.WithStatuses([]string{model.EntryStatusUnread})
		case StarredStream:
			builder.WithStarred(false)
		default:
			logIgnoredStreamFilter(ctx, paramStreamExcludes, s)
		}
	}

	for _, s := range rm.FilterTargets {
		switch s.Type {
		case ReadStream:
			builder.WithStatuses([]string{model.EntryStatusRead})
		case StarredStream:
			builder.WithStarred(true)
		default:
			logIgnoredStreamFilter(ctx, paramStreamFilters, s)
		}
	}
}

func logIgnoredStreamFilter(ctx context.Context, param string, s Stream) {
	logging.FromContext(ctx).Warn(
		"[GoogleReader] Ignoring unsupported stream filter",
		slog.String("param", param),
		slog.String("stream", s.String()),
	)
}

func (h *handler) handleFeedStreamHandler(r *http.Request, rm RequestModifiers,
) (*StreamIDResponse, error) {
	id, err := getFeedID(rm.Streams[0])
	if err != nil {
		return nil, response.WrapBadRequest(err)
	}

	ctx := r.Context()
	log := logging.FromContext(ctx).With(
		slog.String("handler", "handleStarredStreamHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))
	log.Debug("[GoogleReader] Handle FeedStream")

	builder := h.store.NewEntryQueryBuilder(rm.UserID).
		WithFeedID(id).
		WithoutStatus(model.EntryStatusRemoved)
	applyStreamFilters(logging.WithLogger(ctx, log), builder, rm)

	for _, s := range rm.ExcludeTargets {
		if s.Type == ReadStream {
			builder.WithoutStatus(model.EntryStatusRead)
			break
		}
	}

	streamId, err := makeStreamIDResp(r.Context(), builder, &rm)
	if err != nil {
		return nil, response.WrapServerError(err)
	}
	return &streamId, nil
}

func (h *handler) markAllAsReadHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logging.FromContext(ctx).Debug("[GoogleReader] Handle /mark-all-as-read",
		slog.String("handler", "markAllAsReadHandler"),
		slog.String("client_ip", request.ClientIP(r)),
		slog.String("user_agent", r.UserAgent()))

	if err := r.ParseForm(); err != nil {
		response.BadRequestJSON(w, r, err)
		return
	}

	userID := request.UserID(r)
	stream, err := getStream(r.Form.Get(paramStreamID), userID)
	if err != nil {
		response.BadRequestJSON(w, r, err)
		return
	}

	var before time.Time
	if timestampString := r.Form.Get(paramTimestamp); timestampString != "" {
		ts, err := strconv.ParseInt(timestampString, 10, 64)
		if err != nil {
			response.BadRequestJSON(w, r, err)
			return
		}

		if ts > 0 {
			// It's unclear if the timestamp is in seconds or microseconds, so we try
			// both using a naive approach.
			if len(timestampString) >= 16 {
				before = time.UnixMicro(ts)
			} else {
				before = time.Unix(ts, 0)
			}
		}
	}

	if before.IsZero() {
		before = time.Now()
	}

	switch stream.Type {
	case FeedStream:
		feed, err := getFeed(ctx, stream, h.store, userID)
		if err != nil {
			sendErrorResponse(w, r, err)
			return
		}
		if feed == nil {
			response.NotFoundJSON(w, r)
			return
		}
		affected, err := h.store.MarkFeedAsRead(ctx, userID, feed.ID, before)
		if err != nil {
			response.ServerErrorJSON(w, r, err)
			return
		} else if !affected {
			response.NotFoundJSON(w, r)
			return
		}
	case LabelStream:
		category, err := h.store.CategoryByTitle(ctx, userID, stream.ID)
		if err != nil {
			response.ServerErrorJSON(w, r, err)
			return
		} else if category == nil {
			response.NotFoundJSON(w, r)
			return
		}
		affected, err := h.store.MarkCategoryAsRead(ctx, userID, category.ID,
			before)
		if err != nil {
			response.ServerErrorJSON(w, r, err)
			return
		} else if !affected {
			response.NotFoundJSON(w, r)
			return
		}
	case ReadingListStream:
		err := h.store.MarkAllAsReadBeforeDate(ctx, userID, before)
		if err != nil {
			response.ServerErrorJSON(w, r, err)
			return
		}
	default:
		response.BadRequestJSON(w, r, fmt.Errorf(
			"googlereader: unsupported stream for mark-all-as-read: %s", stream))
		return
	}

	response.Text(w, r, "OK")
}
