// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json/jsontext"
	json_parser "encoding/json/v2"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/model"
	feedHandler "miniflux.app/v2/internal/reader/handler"
	"miniflux.app/v2/internal/validator"
)

func (h *handler) createFeed(w http.ResponseWriter, r *http.Request,
) (*feedCreationResponse, error) {
	ctx := r.Context()
	userID := request.UserID(r)

	var createRequest model.FeedCreationRequest
	dec := jsontext.NewDecoder(r.Body)
	if err := json_parser.UnmarshalDecode(dec, &createRequest); err != nil {
		return nil, response.WrapBadRequest(err)
	}

	// Make the feed category optional for clients who don't support categories.
	if createRequest.CategoryID == 0 {
		category, err := h.store.FirstCategory(ctx, userID)
		if err != nil {
			return nil, err
		} else if category == nil {
			return nil, response.ErrNotFound
		}
		createRequest.CategoryID = category.ID
	}

	lerr := validator.ValidateFeedCreation(ctx, h.store, userID, &createRequest)
	if lerr != nil {
		return nil, response.WrapBadRequest(lerr)
	}

	feed, localizedError := feedHandler.New(h.store, userID, h.templates).
		FromRequest(ctx, &createRequest)
	if localizedError != nil {
		return nil, localizedError
	}
	return &feedCreationResponse{FeedID: feed.ID}, nil
}

func (h *handler) refreshFeed(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id := request.RouteInt64Param(r, "feedID")
	userID := request.UserID(r)

	if exists, err := h.store.FeedExists(ctx, userID, id); err != nil {
		return err
	} else if !exists {
		return response.ErrNotFound
	}

	// force=true mirrors the web UI's forced refresh: it bypasses the HTTP cache
	// and reprocesses (and re-scrapes) entries that are already stored.
	forceRefresh := request.QueryBoolParam(r, "force", false)
	_, err := feedHandler.RefreshFeed(ctx, h.store, h.templates, userID, id,
		feedHandler.WithForceUpdate(forceRefresh))
	if err != nil {
		return err
	}
	return nil
}

func (h *handler) refreshAllFeeds(w http.ResponseWriter, r *http.Request,
) error {
	ctx := r.Context()
	userID := request.UserID(r)

	_, err := h.store.NewBatchBuilder().
		WithUserID(userID).
		WithoutDisabledFeeds().
		WithErrorLimit(config.PollingErrorLimit()).
		ResetNextCheckAt(ctx)
	if err != nil {
		return err
	}

	logging.FromContext(ctx).Info(
		"Triggered a manual refresh of all feeds from the API",
		slog.Int64("user_id", userID))

	h.pool.Wakeup()
	return nil
}

func (h *handler) updateFeed(w http.ResponseWriter, r *http.Request,
) (*model.Feed, error) {
	var modifyRequest model.FeedModificationRequest
	dec := jsontext.NewDecoder(r.Body)
	if err := json_parser.UnmarshalDecode(dec, &modifyRequest); err != nil {
		return nil, response.WrapBadRequest(err)
	}

	ctx := r.Context()
	userID := request.UserID(r)
	id := request.RouteInt64Param(r, "feedID")

	feed, err := h.store.FeedByID(ctx, userID, id)
	if err != nil {
		return nil, err
	} else if feed == nil {
		return nil, response.ErrNotFound
	}

	lerr := validator.ValidateFeedModification(ctx, h.store, userID,
		feed.ID, &modifyRequest)
	if lerr != nil {
		return nil, response.WrapBadRequest(lerr)
	}

	modifyRequest.Patch(feed)
	feed.ResetErrorCounter()
	if err := h.store.UpdateFeed(ctx, feed); err != nil {
		return nil, err
	}

	feed, err = h.store.FeedByID(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	return feed, nil
}

func (h *handler) markFeedAsRead(w http.ResponseWriter, r *http.Request) error {
	id := request.RouteInt64Param(r, "feedID")
	userID := request.UserID(r)

	affected, err := h.store.MarkFeedAsRead(r.Context(), userID, id, time.Now())
	if err != nil {
		return err
	} else if !affected {
		return response.ErrNotFound
	}
	return nil
}

func (h *handler) getCategoryFeeds(w http.ResponseWriter, r *http.Request,
) (model.Feeds, error) {
	userID := request.UserID(r)
	id := request.RouteInt64Param(r, "categoryID")

	g, ctx := errgroup.WithContext(r.Context())
	var category *model.Category
	g.Go(func() (err error) {
		category, err = h.store.Category(ctx, userID, id)
		return err
	})

	var feeds model.Feeds
	g.Go(func() (err error) {
		feeds, err = h.store.FeedsByCategoryWithCounters(ctx, userID, id)
		return err
	})

	if err := g.Wait(); err != nil {
		return nil, err //nolint:wrapcheck // from our package inside Go
	} else if category == nil {
		return nil, response.ErrNotFound
	}
	return feeds, nil
}

func (h *handler) getFeeds(w http.ResponseWriter, r *http.Request,
) (model.Feeds, error) {
	feeds, err := h.store.Feeds(r.Context(), request.UserID(r))
	if err != nil {
		return nil, err
	}
	return feeds, nil
}

func (h *handler) fetchCounters(w http.ResponseWriter, r *http.Request,
) (*model.FeedCounters, error) {
	counters, err := h.store.FetchCounters(r.Context(), request.UserID(r))
	if err != nil {
		return nil, err
	}
	return &counters, nil
}

func (h *handler) getFeed(w http.ResponseWriter, r *http.Request,
) (*model.Feed, error) {
	id := request.RouteInt64Param(r, "feedID")
	feed, err := h.store.FeedByID(r.Context(), request.UserID(r), id)
	if err != nil {
		return nil, err
	} else if feed == nil {
		return nil, response.ErrNotFound
	}
	return feed, nil
}

func (h *handler) removeFeed(w http.ResponseWriter, r *http.Request) error {
	id := request.RouteInt64Param(r, "feedID")
	userID := request.UserID(r)

	affected, err := h.store.RemoveFeed(r.Context(), userID, id)
	if err != nil {
		return err
	} else if !affected {
		return response.ErrNotFound
	}
	return nil
}
