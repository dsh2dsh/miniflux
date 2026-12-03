//go:build e2e

package e2e

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"miniflux.app/v2/internal/client"
	"miniflux.app/v2/internal/googlereader"
	"miniflux.app/v2/internal/model"
)

func (self *TestSuite) googleReader(t *testing.T) *googleReader {
	t.Helper()

	user, logged := self.googleReaderUser(t, self.user, self.client)
	self.user = user
	return logged
}

func (self *TestSuite) googleReaderUser(t *testing.T, u *model.User,
	client *client.Client,
) (*model.User, *googleReader) {
	t.Helper()

	m := model.UserModificationRequest{
		GoogleReaderPassword: &self.cfg.GoogleReaderPassword,
	}
	user, err := client.UpdateUser(u.ID, &m)
	require.NoError(t, err)
	require.NotNil(t, user)

	var login googlereader.LoginResponse
	greader := googleReader{BaseURL: self.cfg.BaseURL}
	greader.PostJSON(t, "/accounts/ClientLogin", url.Values{
		"Email":  {user.Username},
		"Passwd": {self.cfg.GoogleReaderPassword},
	}, &login)

	require.NotEmpty(t, login.Auth, "ClientLogin returned an empty token")
	require.Equal(t, googlereader.LoginResponse{
		SID:  login.Auth,
		LSID: login.Auth,
		Auth: login.Auth,
	}, login, "Unexpected ClientLogin response")

	return user, &googleReader{self.cfg.BaseURL, login.Auth}
}

func (self *TestSuite) TestGoogle_ClientLogin_unauthorized(t *testing.T) {
	self.googleReader(t)

	disabled, _ := self.makeRandomUser(t)
	greader := googleReader{BaseURL: self.cfg.BaseURL}

	scenarios := []struct {
		name     string
		username string
		password string
	}{
		{"wrong password", self.user.Username, "wrong password"},
		{"Miniflux password", self.user.Username, self.cfg.RegularPassword},
		{"unknown username", "unknown_googlereader_user", self.cfg.GoogleReaderPassword},
		{"empty username", "", self.cfg.GoogleReaderPassword},
		{"empty password", self.user.Username, ""},
		{"Google Reader disabled", disabled.Username, self.cfg.GoogleReaderPassword},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			status, body := greader.Post(t, "/accounts/ClientLogin", url.Values{
				"Email":  {scenario.username},
				"Passwd": {scenario.password},
				"output": {"json"},
			})
			assert.Equal(t, http.StatusUnauthorized, status,
				"unexpected status, got %s", string(body))
		})
	}
}

func (self *TestSuite) TestGoogle_invalidToken(t *testing.T) {
	logged := self.googleReader(t)

	greader := googleReader{
		BaseURL: self.cfg.BaseURL,
		Token:   strings.Repeat("0", len(logged.Token)),
	}

	status, body := greader.Get(t, "/reader/api/0/user-info",
		url.Values{"output": {"json"}})
	assert.Equal(t, http.StatusUnauthorized, status,
		"unexpected status from GET, got %s", string(body))

	postScenarios := []struct {
		name  string
		token string
	}{
		{"no T field", ""},
		{"tampered T field", greader.Token},
	}

	for _, scenario := range postScenarios {
		t.Run("POST with "+scenario.name, func(t *testing.T) {
			form := url.Values{"output": {"json"}}
			if scenario.token != "" {
				form.Set("T", scenario.token)
			}

			request, err := http.NewRequest(http.MethodPost,
				self.cfg.BaseURL+"/reader/api/0/stream/items/contents",
				strings.NewReader(form.Encode()))
			require.NoError(t, err)

			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			request.Header.Set("Authorization", "GoogleLogin auth="+logged.Token)

			status, body := greader.Send(t, request)
			assert.Equal(t, http.StatusUnauthorized, status,
				"unexpected status, got %s", string(body))
		})
	}
}

func (self *TestSuite) TestGoogle_tokenEndpoint(t *testing.T) {
	logged := self.googleReader(t)

	status, body := logged.Get(t, "/reader/api/0/token", nil)
	require.Equal(t, http.StatusOK, status,
		"unexpected status, got %s", string(body))
	assert.Equal(t, logged.Token, string(body), "unexpected token response")
}

func (self *TestSuite) TestGoogle_userInfo(t *testing.T) {
	logged := self.googleReader(t)

	var result googlereader.UserInfoResponse
	logged.GetJSON(t, "/reader/api/0/user-info", nil, &result)

	userID := strconv.FormatInt(self.user.ID, 10)
	expected := googlereader.UserInfoResponse{
		UserID:        userID,
		UserName:      self.user.Username,
		UserProfileID: userID,
		UserEmail:     self.user.Username,
	}
	assert.Equal(t, expected, result, "Unexpected user info")
}

func (self *TestSuite) TestGoogle_unimplemented(t *testing.T) {
	logged := self.googleReader(t)

	status, body := logged.Get(t, "/reader/api/0/unread-count", nil)
	require.Equal(t, http.StatusOK, status,
		"unexpected status, got %s", string(body))
	assert.Equal(t, "[]", strings.TrimSpace(string(body)),
		"Expected an empty list for GET")

	status, body = logged.Post(t, "/reader/api/0/subscription/export", nil)
	require.Equal(t, http.StatusOK, status,
		"unexpected status, got %s", string(body))
	assert.Equal(t, "[]", strings.TrimSpace(string(body)),
		"Expected an empty list for POST")
}

func (self *TestSuite) TestGoogle_subscriptionList(t *testing.T) {
	logged := self.googleReader(t)

	category := self.createCategory(t)
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		CategoryID: category.ID,
	})

	var result googlereader.SubscriptionsResponse
	logged.GetJSON(t, "/reader/api/0/subscription/list", nil, &result)
	require.Len(t, result.Subscriptions, 1, "Expected 1 subscription")

	subscription := result.Subscriptions[0]
	subscription.IconURL = ""

	expected := googlereader.SubscriptionResponse{
		ID:    googlereader.FeedStreamID(feedID),
		Title: self.cfg.FeedTitle,
		Categories: []googlereader.SubscriptionCategoryResponse{
			{
				ID:    googlereader.UserLabelStreamID(self.user.ID, category.Title),
				Label: category.Title,
				Type:  "folder",
			},
		},
		URL:     self.cfg.FeedURL,
		HTMLURL: self.cfg.WebsiteURL,
	}
	assert.Equal(t, expected, subscription, "Unexpected subscription")
}

func (self *TestSuite) TestGoogle_quickAdd_feed(t *testing.T) {
	logged := self.googleReader(t)

	var result googlereader.QuickAddResponse
	logged.PostJSON(t, "/reader/api/0/subscription/quickadd",
		url.Values{
			"quickadd": {self.cfg.FeedURL},
		}, &result)

	feeds, err := self.client.Feeds()
	require.NoError(t, err)
	require.Len(t, feeds, 1, "Expected 1 feed")

	expected := googlereader.QuickAddResponse{
		NumResults: 1,
		Query:      self.cfg.FeedURL,
		StreamID:   googlereader.FeedStreamID(feeds[0].ID),
		StreamName: self.cfg.FeedTitle,
	}
	assert.Equal(t, expected, result, "unexpected quick add response")
}

func (self *TestSuite) TestGoogle_quickAdd_site(t *testing.T) {
	logged := self.googleReader(t)

	var result googlereader.QuickAddResponse
	logged.PostJSON(t, "/reader/api/0/subscription/quickadd",
		url.Values{
			"quickadd": {self.cfg.WebsiteURL},
		}, &result)

	feeds, err := self.client.Feeds()
	require.NoError(t, err)
	require.Len(t, feeds, 1, "Expected 1 feed")

	expected := googlereader.QuickAddResponse{
		NumResults: 1,
		Query:      self.cfg.FeedURL,
		StreamID:   googlereader.FeedStreamID(feeds[0].ID),
		StreamName: self.cfg.FeedTitle,
	}
	assert.Equal(t, expected, result, "unexpected quick add response")
}

func (self *TestSuite) TestGoogle_quickAdd_notFound(t *testing.T) {
	logged := self.googleReader(t)

	website := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}

			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(`<!DOCTYPE html><html><head><title>No feed</title></head><body><p>Nothing to subscribe to.</p></body></html>`))
		}))
	t.Cleanup(website.Close)

	var result googlereader.QuickAddResponse
	logged.PostJSON(t, "/reader/api/0/subscription/quickadd",
		url.Values{
			"quickadd": {website.URL + "/"},
		}, &result)
	require.Empty(t, result, "Expected no result")

	feeds, err := self.client.Feeds()
	require.NoError(t, err)
	assert.Empty(t, feeds, "Expected no feed")
}

func (self *TestSuite) TestGoogle_quickAdd_invalidURL(t *testing.T) {
	logged := self.googleReader(t)

	urls := [...]string{"", "/feed.xml", "example.org/feed.xml"}
	for _, quickAdd := range urls {
		status, body := logged.Post(t, "/reader/api/0/subscription/quickadd",
			url.Values{"quickadd": {quickAdd}})
		assert.Equal(t, http.StatusBadRequest, status,
			"%q: unexpected status, got %s", quickAdd, string(body))
	}
}

func (self *TestSuite) TestGoogle_quickAdd_existing(t *testing.T) {
	feedID := self.createFeed(t)

	logged := self.googleReader(t)
	status, body := logged.Post(t, "/reader/api/0/subscription/quickadd",
		url.Values{"quickadd": {self.cfg.FeedURL}})
	assert.Equal(t, http.StatusBadRequest, status,
		"%q: unexpected status, got %s", status, string(body))

	feeds, err := self.client.Feeds()
	self.Require().NoError(err)
	self.Len(feeds, 1, "Invalid number of feeds")
	self.Equal(feedID, feeds[0].ID, "Invalid feedID")
	self.Equal(self.cfg.FeedURL, feeds[0].FeedURL, "Invalid feed URL")
}

func (self *TestSuite) TestGoogle_subscriptionEdit_subscribe(t *testing.T) {
	scenarios := []struct {
		name     string
		form     url.Values
		title    string
		category string
	}{
		{"without title and label", url.Values{}, self.cfg.FeedTitle, "All"},
		{
			"with title and new label",
			url.Values{
				"t": {"Custom title"},
				"a": {googlereader.LabelStreamID("Tech")},
			},
			"Custom title",
			"Tech",
		},
	}

	for _, scenario := range scenarios {
		self.Run(t, scenario.name, func(t *testing.T) {
			logged := self.googleReader(t)
			form := url.Values{
				"ac": {"subscribe"},
				"s":  {"feed/" + self.cfg.FeedURL},
			}
			maps.Copy(form, scenario.form)
			logged.PostOK(t, "/reader/api/0/subscription/edit", form)

			feeds, err := self.client.Feeds()
			require.NoError(t, err)
			require.Len(t, feeds, 1, "Expected 1 feed")
			assert.Equal(t, self.cfg.FeedURL, feeds[0].FeedURL, "unexpected feed URL")
			assert.Equal(t, scenario.title, feeds[0].Title, "unexpected feed title")
			assert.Equal(t, scenario.category, feeds[0].Category.Title,
				"unexpected category title")
		})
	}
}

func (self *TestSuite) TestGoogle_subscriptionEdit_edit(t *testing.T) {
	scenarios := []struct {
		name     string
		form     url.Values
		title    string
		category string
	}{
		{"rename", url.Values{"t": {"Renamed"}}, "Renamed", "All"},
		{
			"move to an existing label",
			url.Values{"a": {googlereader.LabelStreamID("My category")}},
			self.cfg.FeedTitle,
			"My category",
		},
		{
			"move to a new label",
			url.Values{"a": {googlereader.LabelStreamID("Tech")}},
			self.cfg.FeedTitle,
			"Tech",
		},
		{
			"rename and move",
			url.Values{
				"t": {"Renamed"},
				"a": {googlereader.LabelStreamID("My category")},
			},
			"Renamed",
			"My category",
		},
	}

	for _, scenario := range scenarios {
		self.Run(t, scenario.name, func(t *testing.T) {
			logged := self.googleReader(t)

			feedID := self.createFeed(t)
			category := self.createCategory(t)

			form := url.Values{
				"ac": {"edit"},
				"s":  {googlereader.FeedStreamID(feedID)},
			}
			maps.Copy(form, scenario.form)
			logged.PostOK(t, "/reader/api/0/subscription/edit", form)

			feed, err := self.client.Feed(feedID)
			require.NoError(t, err)
			require.NotNil(t, feed)

			assert.Equal(t, scenario.title, feed.Title,
				"unexpected feed title")
			assert.Equal(t, scenario.category, feed.Category.Title,
				"unexpected category title")

			if scenario.category == "My category" {
				assert.Equal(t, category.ID, feed.Category.ID,
					"Expected the existing category")
			}
		})
	}
}

func (self *TestSuite) TestGoogle_subscriptionEdit_unsubscribe(t *testing.T) {
	feedID := self.createFeed(t)
	keptFeedID, _ := self.createFeedURL(t, "/releases.atom")

	logged := self.googleReader(t)
	logged.PostOK(t, "/reader/api/0/subscription/edit", url.Values{
		"ac": {"unsubscribe"},
		"s":  {googlereader.FeedStreamID(feedID)},
	})

	feeds, err := self.client.Feeds()
	require.NoError(t, err)
	require.Len(t, feeds, 1, "Expected 1 feed to remain")
	assert.Equal(t, keptFeedID, feeds[0].ID, "unexpected feed ID")
}

func (self *TestSuite) TestGoogle_subscriptionEdit_invalid(t *testing.T) {
	logged := self.googleReader(t)
	feedID := self.createFeed(t)
	unknownFeed := googlereader.FeedStreamID(feedID + 1_000_000)

	// A label whose title is the feed ID must not be taken for the feed.
	numericLabel := googlereader.LabelStreamID(strconv.FormatInt(feedID, 10))

	scenarios := []struct {
		name string
		form url.Values
	}{
		{
			"unknown action",
			url.Values{
				"ac": {"archive"},
				"s":  {googlereader.FeedStreamID(feedID)},
			},
		},
		{
			"missing action",
			url.Values{
				"s": {googlereader.FeedStreamID(feedID)},
				"t": {"Renamed"},
			},
		},
		{
			"missing stream",
			url.Values{
				"ac": {"edit"},
				"t":  {"Renamed"},
			},
		},
		{
			"invalid stream",
			url.Values{
				"ac": {"edit"},
				"s":  {"invalid"},
				"t":  {"Renamed"},
			},
		},
		{
			"invalid label",
			url.Values{
				"ac": {"edit"},
				"s":  {googlereader.FeedStreamID(feedID)},
				"a":  {"invalid"},
			},
		},
		{
			"subscribe to an existing feed",
			url.Values{
				"ac": {"subscribe"},
				"s":  {"feed/" + self.cfg.FeedURL},
			},
		},
		{
			"subscribe to an invalid URL",
			url.Values{
				"ac": {"subscribe"},
				"s":  {"feed/invalid"},
			},
		},
		{
			"move to a state instead of a label",
			url.Values{
				"ac": {"edit"},
				"s":  {googlereader.FeedStreamID(feedID)},
				"a":  {googlereader.StarredStreamID()},
			},
		},
		{
			"rename an unknown feed",
			url.Values{
				"ac": {"edit"},
				"s":  {unknownFeed},
				"t":  {"Renamed"},
			},
		},
		{
			"rename an invalid feed ID",
			url.Values{
				"ac": {"edit"},
				"s":  {"feed/invalid"},
				"t":  {"Renamed"},
			},
		},
		{
			"rename a label",
			url.Values{
				"ac": {"edit"},
				"s":  {numericLabel},
				"t":  {"Renamed"},
			},
		},
		{
			"move an unknown feed",
			url.Values{
				"ac": {"edit"},
				"s":  {unknownFeed},
				"a":  {googlereader.LabelStreamID("Tech")},
			},
		},
		{
			"move an invalid feed ID",
			url.Values{
				"ac": {"edit"},
				"s":  {"feed/invalid"},
				"a":  {googlereader.LabelStreamID("Tech")},
			},
		},
		{
			"unsubscribe from an invalid feed ID",
			url.Values{
				"ac": {"unsubscribe"},
				"s":  {googlereader.FeedStreamID(feedID), "feed/invalid"},
			},
		},
		{
			"unsubscribe from a zero feed ID",
			url.Values{
				"ac": {"unsubscribe"},
				"s":  {googlereader.FeedStreamID(feedID), "feed/0"},
			},
		},
		{
			"unsubscribe from a negative feed ID",
			url.Values{
				"ac": {"unsubscribe"},
				"s":  {googlereader.FeedStreamID(feedID), "feed/-1"},
			},
		},
		{
			"unsubscribe from a label",
			url.Values{
				"ac": {"unsubscribe"},
				"s":  {numericLabel},
			},
		},
	}

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			status, body := logged.Post(t, "/reader/api/0/subscription/edit",
				scenario.form)
			assert.Equal(t, http.StatusBadRequest, status,
				"unexpected status, got %s", string(body))
		})
	}

	feed, err := self.client.Feed(feedID)
	require.NoError(t, err, "Expected the feed to remain")
	require.NotNil(t, feed)

	assert.Equal(t, self.cfg.FeedTitle, feed.Title,
		"Expected the feed title to be unchanged")
	assert.Equal(t, "All", feed.Category.Title,
		"Expected the category title to be unchanged")

	categories, err := self.client.Categories()
	require.NoError(t, err)
	assert.Len(t, categories, 1, "Expected no new category")
}

func (self *TestSuite) TestGoogle_tagList(t *testing.T) {
	category := self.createCategory(t)

	logged := self.googleReader(t)
	var result googlereader.TagsResponse
	logged.GetJSON(t, "/reader/api/0/tag/list", nil, &result)

	expected := []googlereader.SubscriptionCategoryResponse{
		{ID: googlereader.UserStarredStreamID(self.user.ID)},
		{ID: googlereader.UserLabelStreamID(
			self.user.ID,
			"All",
		), Label: "All", Type: "folder"},
		{
			ID:    googlereader.UserLabelStreamID(self.user.ID, category.Title),
			Label: category.Title,
			Type:  "folder",
		},
	}
	assert.Equal(t, expected, result.Tags, "Unexpected tags")
}

func (self *TestSuite) TestGoogle_renameTag_ok(t *testing.T) {
	scenarios := []struct {
		name   string
		source string
	}{
		{"exact title", googlereader.LabelStreamID("My category")},
		{"title in another case", googlereader.LabelStreamID("my category")},
	}

	for _, scenario := range scenarios {
		self.Run(t, scenario.name, func(t *testing.T) {
			logged := self.googleReader(t)
			category := self.createCategory(t)
			logged.PostOK(t, "/reader/api/0/rename-tag", url.Values{
				"s":    {scenario.source},
				"dest": {googlereader.LabelStreamID("World")},
			})

			categories, err := self.client.Categories()
			require.NoError(t, err)

			i := slices.IndexFunc(categories, func(c *model.Category) bool {
				return c.ID == category.ID
			})
			assert.NotEqual(t, -1, i,
				"Expected category %d not found, got %+v", category.ID, categories)
			assert.Equal(t, "World", categories[i].Title, "unexpected category title")
		})
	}
}

func (self *TestSuite) TestGoogle_renameTag_invalid(t *testing.T) {
	logged := self.googleReader(t)
	category := self.createCategory(t)

	categories, err := self.client.Categories()
	require.NoError(t, err)

	scenarios := []struct {
		name   string
		form   url.Values
		status int
	}{
		{
			"unknown label",
			url.Values{
				"s":    {googlereader.LabelStreamID("Unknown")},
				"dest": {googlereader.LabelStreamID("World")},
			},
			http.StatusNotFound,
		},
		{
			"invalid source",
			url.Values{
				"s":    {"invalid"},
				"dest": {googlereader.LabelStreamID("World")},
			},
			http.StatusBadRequest,
		},
		{
			"source is not a label",
			url.Values{
				"s":    {googlereader.FeedStreamID(1)},
				"dest": {googlereader.LabelStreamID("World")},
			},
			http.StatusBadRequest,
		},
		{
			"missing destination",
			url.Values{"s": {googlereader.LabelStreamID(category.Title)}},
			http.StatusBadRequest,
		},
		{
			"destination is not a label",
			url.Values{
				"s":    {googlereader.LabelStreamID(category.Title)},
				"dest": {googlereader.StarredStreamID()},
			},
			http.StatusBadRequest,
		},
		{
			"empty destination",
			url.Values{
				"s":    {googlereader.LabelStreamID(category.Title)},
				"dest": {googlereader.LabelStreamID("")},
			},
			http.StatusBadRequest,
		},
		{
			"existing destination",
			url.Values{
				"s":    {googlereader.LabelStreamID(category.Title)},
				"dest": {googlereader.LabelStreamID("All")},
			},
			http.StatusBadRequest,
		},
	}

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			status, body := logged.Post(t, "/reader/api/0/rename-tag", scenario.form)
			assert.Equal(t, scenario.status, status,
				"unexpected status, got %s", string(body))
		})
	}

	got, err := self.client.Categories()
	require.NoError(t, err)
	assert.Equal(t, categories, got, "Expected the categories to be unchanged")
}

func (self *TestSuite) TestGoogle_disableTag_ok(t *testing.T) {
	category := self.createCategory(t)
	tech := self.createCategoryName(t, "Tech")
	self.createCategoryName(t, "World")

	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		FeedURL:    self.cfg.FeedURL,
		CategoryID: category.ID,
	})

	categories, err := self.client.Categories()
	require.NoError(t, err)
	categories = slices.DeleteFunc(categories, func(c *model.Category) bool {
		return c.ID == category.ID || c.ID == tech.ID
	})

	logged := self.googleReader(t)
	logged.PostOK(t, "/reader/api/0/disable-tag", url.Values{
		"s": {
			googlereader.LabelStreamID(category.Title),
			googlereader.LabelStreamID(tech.Title),
		},
	})

	got, err := self.client.Categories()
	require.NoError(t, err)
	assert.Equal(t, categories, got,
		"Expected the remaining categories to be All and World")

	feed, err := self.client.Feed(feedID)
	require.NoError(t, err)
	require.NotNil(t, feed)
	assert.Equal(t, "All", feed.Category.Title,
		`Expected the feed to move to "All"`)
}

func (self *TestSuite) TestGoogle_disableTag_invalid(t *testing.T) {
	scenarios := []struct {
		name    string
		streams []string
		status  int
	}{
		{"missing stream", nil, http.StatusBadRequest},
		{"invalid stream", []string{"invalid"}, http.StatusBadRequest},
		{
			"not a label",
			[]string{googlereader.FeedStreamID(1)},
			http.StatusBadRequest,
		},
		{
			"a label and a state",
			[]string{
				googlereader.LabelStreamID("All"),
				googlereader.StarredStreamID(),
			},
			http.StatusBadRequest,
		},
		{
			"last category",
			[]string{googlereader.LabelStreamID("All")},
			http.StatusBadRequest,
		},
	}

	logged := self.googleReader(t)

	categories, err := self.client.Categories()
	require.NoError(t, err)

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			status, body := logged.Post(t, "/reader/api/0/disable-tag",
				url.Values{"s": scenario.streams})
			assert.Equal(t, scenario.status, status,
				"unexpected status, got %s", string(body))
		})
	}

	got, err := self.client.Categories()
	require.NoError(t, err)
	assert.Equal(t, categories, got, "Expected the categories to be unchanged")
}

func (self *TestSuite) TestGoogle_streamItemsIDs_ok(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "desc"
	})

	require.Greater(t, len(entries), 3, "expected more feed entries")
	first, last := entries[0], entries[len(entries)-1]
	ids := entries.IDs()
	stringIDs := entries.StringIDs()

	revIDs := slices.Clone(stringIDs)
	slices.Reverse(revIDs)

	t.Logf("Mark entry ID %d as read", ids[0])
	require.NoError(t,
		self.client.UpdateEntries([]int64{ids[0]}, model.EntryStatusRead))

	t.Logf("Mark entry ID %d as starred", ids[2])
	require.NoError(t,
		self.client.UpdateEntriesStarred([]int64{ids[2]}, true))

	scenarios := []struct {
		name  string
		query url.Values
		// expected lists the entries in the order of the response, unless unordered is set:
		// the entries of both feeds are published at the same times.
		expected  []string
		unordered bool
	}{
		{
			"feed newest first",
			url.Values{"s": {googlereader.FeedStreamID(feedID)}},
			stringIDs,
			false,
		},
		{
			"feed oldest first",
			url.Values{
				"s": {googlereader.FeedStreamID(feedID)},
				"r": {"o"},
			},
			revIDs,
			false,
		},
		{
			"feed without read items",
			url.Values{
				"s":  {googlereader.FeedStreamID(feedID)},
				"xt": {googlereader.ReadStreamID()},
			},
			stringIDs[1:],
			false,
		},
		{
			"feed without starred items",
			url.Values{
				"s":  {googlereader.FeedStreamID(feedID)},
				"xt": {googlereader.StarredStreamID()},
			},
			slices.Concat(stringIDs[0:2], stringIDs[3:]),
			false,
		},
		{
			"feed with only read items",
			url.Values{
				"s":  {googlereader.FeedStreamID(feedID)},
				"it": {googlereader.ReadStreamID()},
			},
			stringIDs[0:1],
			false,
		},
		{
			"feed with only starred items",
			url.Values{
				"s":  {googlereader.FeedStreamID(feedID)},
				"it": {googlereader.StarredStreamID()},
			},
			stringIDs[2:3],
			false,
		},
		{
			"feed with an unsupported filter",
			url.Values{
				"s":  {googlereader.FeedStreamID(feedID)},
				"it": {googlereader.LabelStreamID("All")},
			},
			stringIDs,
			false,
		},
		{
			"reading list",
			url.Values{
				"s": {googlereader.ReadingListStreamID()},
			},
			stringIDs,
			true,
		},
		{
			"reading list without read items",
			url.Values{
				"s":  {googlereader.ReadingListStreamID()},
				"xt": {googlereader.ReadStreamID()},
			},
			stringIDs[1:],
			true,
		},
		{
			"reading list without read or starred items",
			url.Values{
				"s":  {googlereader.ReadingListStreamID()},
				"xt": {googlereader.ReadStreamID(), googlereader.StarredStreamID()},
			},
			slices.Concat(stringIDs[1:2], stringIDs[3:]),
			true,
		},
		{
			"reading list with only starred items",
			url.Values{
				"s":  {googlereader.ReadingListStreamID()},
				"it": {googlereader.StarredStreamID()},
			},
			stringIDs[2:3],
			false,
		},
		{
			"reading list published between",
			url.Values{
				"s":  {googlereader.ReadingListStreamID()},
				"ot": {strconv.FormatInt(last.Date.Unix(), 10)},
				"nt": {strconv.FormatInt(first.Date.Unix(), 10)},
			},
			stringIDs[1 : len(stringIDs)-1],
			true,
		},
		{
			"starred",
			url.Values{"s": {googlereader.StarredStreamID()}},
			[]string{stringIDs[2]},
			false,
		},
		{
			"starred with the user ID",
			url.Values{
				"s": {googlereader.UserStarredStreamID(self.user.ID)},
			},
			[]string{stringIDs[2]},
			false,
		},
		{
			"starred with only read items",
			url.Values{
				"s":  {googlereader.StarredStreamID()},
				"it": {googlereader.ReadStreamID()},
			},
			nil,
			false,
		},
		{
			"read",
			url.Values{"s": {googlereader.ReadStreamID()}},
			[]string{stringIDs[0]},
			false,
		},
		{
			"read with only starred items",
			url.Values{
				"s":  {googlereader.ReadStreamID()},
				"it": {googlereader.StarredStreamID()},
			},
			nil,
			false,
		},
	}

	logged := self.googleReader(t)

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			var result googlereader.StreamIDResponse
			logged.GetJSON(t, "/reader/api/0/stream/items/ids", scenario.query,
				&result)

			gotIDs := result.IDs()
			expected := scenario.expected
			if scenario.unordered {
				slices.Sort(gotIDs)
				expected = slices.Clone(expected)
				slices.Sort(expected)
			}

			assert.Equal(t, expected, gotIDs, "Unexpected item IDs")
			assert.Zero(t, result.Continuation, "Expected no continuation")
		})
	}
}

func (self *TestSuite) TestGoogle_streamItemsIDs_pagination(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "asc"
	})
	require.Greater(t, len(entries), 3, "expected more feed entries")
	stringIDs := entries.StringIDs()

	logged := self.googleReader(t)

	var first googlereader.StreamIDResponse
	logged.GetJSON(t, "/reader/api/0/stream/items/ids",
		url.Values{
			"s": {googlereader.FeedStreamID(feedID)},
			"r": {"o"},
			"n": {"2"},
		}, &first)
	assert.Equal(t, stringIDs[:2], first.IDs(), "Unexpected first page")
	assert.Equal(t, 2, first.Continuation, "unexpected the continuation")

	var last googlereader.StreamIDResponse
	logged.GetJSON(t, "/reader/api/0/stream/items/ids",
		url.Values{
			"s": {googlereader.FeedStreamID(feedID)},
			"r": {"o"},
			"c": {strconv.FormatInt(int64(len(entries)-1), 10)},
			"n": {"2"},
		}, &last)
	assert.Equal(t, stringIDs[len(entries)-1:len(entries)], last.IDs(),
		"Unexpected last page")
	assert.Zero(t, last.Continuation, "Expected no continuation on the last page")
}

func (self *TestSuite) TestGoogle_streamItemsIDs_invalid(t *testing.T) {
	// The handler reports these requests as server errors, and does not support
	// label streams.
	scenarios := []struct {
		name  string
		query url.Values
	}{
		{"missing stream", url.Values{}},
		{"invalid stream", url.Values{"s": {"invalid"}}},
		{"invalid feed ID", url.Values{"s": {"feed/invalid"}}},
		{"zero feed ID", url.Values{"s": {"feed/0"}}},
		{"negative feed ID", url.Values{"s": {"feed/-1"}}},
		{
			"invalid exclusion",
			url.Values{
				"s":  {googlereader.ReadingListStreamID()},
				"xt": {"invalid"},
			},
		},
		{
			"two streams",
			url.Values{
				"s": {
					googlereader.ReadingListStreamID(),
					googlereader.StarredStreamID(),
				},
			},
		},

		// Label streams are not supported.
		{"label stream", url.Values{"s": {googlereader.LabelStreamID("All")}}},
	}

	logged := self.googleReader(t)

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			query := url.Values{"output": {"json"}}
			maps.Copy(query, scenario.query)
			status, body := logged.Get(t, "/reader/api/0/stream/items/ids", query)
			assert.Equal(t, http.StatusBadRequest, status,
				"unexpected status, got %s", string(body))
		})
	}
}

func (self *TestSuite) TestGoogle_streamItemsContents_ok(t *testing.T) {
	category := self.createCategoryName(t, "News")
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		FeedURL:    self.cfg.FeedURL,
		CategoryID: category.ID,
	})

	entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "desc"
	})
	require.GreaterOrEqual(t, len(entries), 3, "expected more feed entries")
	ids := entries.IDs()
	stringIDs := entries.StringIDs()

	t.Logf("Mark entry ID %d as read", ids[0])
	require.NoError(t,
		self.client.UpdateEntries([]int64{ids[0]}, model.EntryStatusRead))

	t.Logf("Mark entry ID %d as starred", ids[1])
	require.NoError(t,
		self.client.UpdateEntriesStarred([]int64{ids[1]}, true))

	// Clients send item IDs in decimal, in the long form, or as 16 hexadecimal
	// digits.
	var stream googlereader.StreamContentItemsResponse
	logged := self.googleReader(t)
	logged.PostJSON(t, "/reader/api/0/stream/items/contents",
		url.Values{
			"i": slices.Concat(
				[]string{strconv.FormatInt(ids[0], 10)},
				[]string{googlereader.LongItemID(ids[1])},
				[]string{fmt.Sprintf("%016x", ids[2])},
				stringIDs[3:len(entries)],
			),
		}, &stream)
	require.Equal(t, googlereader.ReadingListStreamID(), stream.ID,
		"Unexpected stream")
	require.Equal(t, self.user.Username, stream.Author, "Unexpected stream")
	require.Len(t, stream.Items, len(entries), "unexpected num of stream items")

	categories := []string{
		googlereader.UserReadingListStreamID(self.user.ID),
		googlereader.UserLabelStreamID(self.user.ID, category.Title),
	}

	expected := make([]googlereader.ContentItem, len(entries))
	for i, entry := range entries {
		expected[i] = googlereader.ContentItem{
			ID:            googlereader.LongItemID(entry.ID),
			Categories:    categories,
			Title:         entry.Title,
			CrawlTimeMsec: strconv.FormatInt(entry.CreatedAt.UnixMilli(), 10),
			TimestampUsec: strconv.FormatInt(entry.Date.UnixMicro(), 10),
			Published:     entry.Date.Unix(),
			Updated:       entry.ChangedAt.Unix(),
			Author:        entry.Author,
			Alternate: []googlereader.ContentHREFType{
				{HREF: entry.URL, Type: "text/html"},
			},
			Content: googlereader.ContentItemContent{
				Direction: "ltr",
				Content:   entry.Content,
			},
			Summary: googlereader.ContentItemContent{
				Direction: "ltr",
				Content:   entry.Content,
			},
			Origin: googlereader.ContentItemOrigin{
				StreamID: googlereader.FeedStreamID(feedID),
				Title:    self.cfg.FeedTitle,
				HTMLUrl:  self.cfg.WebsiteURL,
			},
			Enclosure: []googlereader.ContentItemEnclosure{},
			Canonical: []googlereader.ContentHREF{{HREF: entry.URL}},
		}

		for _, enc := range entry.Enclosures() {
			expected[i].Enclosure = append(expected[i].Enclosure,
				googlereader.ContentItemEnclosure{
					URL:  enc.URL,
					Type: enc.MimeType,
				})
		}
	}

	expected[0].Categories = append(slices.Clone(categories),
		googlereader.UserReadStreamID(self.user.ID))
	expected[0].Updated = stream.Items[0].Updated

	expected[1].Categories = append(slices.Clone(categories),
		googlereader.UserStarredStreamID(self.user.ID))
	expected[1].Updated = stream.Items[1].Updated

	for i := range expected {
		require.Equal(t, expected[i], stream.Items[i], "Unexpected item %d", i)
	}
}

func (self *TestSuite) TestGoogle_streamItemsContents_invalid(t *testing.T) {
	scenarios := []struct {
		name    string
		query   string
		itemIDs []string
	}{
		{"missing item ID", "", nil},
		{"invalid item ID", "", []string{"invalid"}},
		{"zero long form item ID", "", []string{googlereader.LongItemID(0)}},
		{"invalid exclusion", "?xt=invalid", []string{"1"}},
	}

	logged := self.googleReader(t)

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			status, body := logged.Post(t,
				"/reader/api/0/stream/items/contents"+scenario.query,
				url.Values{
					"output": {"json"},
					"i":      scenario.itemIDs,
				})
			assert.Equal(t, http.StatusBadRequest, status,
				"unexpected status, got %s", string(body))
		})
	}
}

func (self *TestSuite) TestGoogle_output_notJSON(t *testing.T) {
	logged := self.googleReader(t)

	for _, output := range [...]string{"", "xml"} {
		paths := [...]string{"tag/list", "subscription/list", "stream/items/ids"}
		for _, s := range paths {
			path := "/reader/api/0/" + s
			status, body := logged.Get(t, path, url.Values{
				"output": {output},
				"s":      {googlereader.ReadingListStreamID()},
			})
			assert.Equal(t, http.StatusBadRequest, status,
				"%s as %q: unexpected status, got %s", path, output, string(body))
		}

		path := "/reader/api/0/stream/items/contents"
		status, body := logged.Post(t, "/reader/api/0/stream/items/contents",
			url.Values{
				"output": {output},
				"i":      {"1"},
			})
		assert.Equal(t, http.StatusBadRequest, status,
			"%s as %q: unexpected status, got %s", path, output, string(body))
	}
}

func (self *TestSuite) TestGoogle_editTag_ok(t *testing.T) {
	read, unread := model.EntryStatusRead, model.EntryStatusUnread

	scenarios := []struct {
		name            string
		initialStatus   string
		initialStarred  bool
		form            url.Values
		expectedStatus  string
		expectedStarred bool
	}{
		{
			"add read",
			unread,
			false,
			url.Values{"a": {googlereader.ReadStreamID()}},
			read,
			false,
		},
		{
			"remove read",
			read,
			false,
			url.Values{"r": {googlereader.ReadStreamID()}},
			unread,
			false,
		},
		{
			"add kept-unread",
			read,
			false,
			url.Values{"a": {googlereader.KeptUnreadStreamID()}},
			unread,
			false,
		},
		{
			"remove kept-unread",
			unread,
			false,
			url.Values{"r": {googlereader.KeptUnreadStreamID()}},
			read,
			false,
		},
		{
			"add read and remove kept-unread",
			unread,
			false,
			url.Values{
				"a": {googlereader.ReadStreamID()},
				"r": {googlereader.KeptUnreadStreamID()},
			},
			read,
			false,
		},
		{
			"add kept-unread and remove read",
			read,
			false,
			url.Values{
				"a": {googlereader.KeptUnreadStreamID()},
				"r": {googlereader.ReadStreamID()},
			},
			unread,
			false,
		},
		{
			"add starred",
			unread,
			false,
			url.Values{"a": {googlereader.StarredStreamID()}},
			unread,
			true,
		},
		{
			"remove starred",
			unread,
			true,
			url.Values{"r": {googlereader.StarredStreamID()}},
			unread,
			false,
		},
		{
			"add read and starred",
			unread,
			false,
			url.Values{
				"a": {
					googlereader.ReadStreamID(),
					googlereader.StarredStreamID(),
				},
			},
			read,
			true,
		},
		{
			"add read and remove starred",
			unread,
			true,
			url.Values{
				"a": {googlereader.ReadStreamID()},
				"r": {googlereader.StarredStreamID()},
			},
			read,
			false,
		},
		{
			"like and broadcast are ignored",
			unread,
			false,
			url.Values{
				"a": {
					googlereader.LikeStreamID(),
					googlereader.BroadcastStreamID(),
				},
			},
			unread,
			false,
		},
	}

	for _, scenario := range scenarios {
		self.Run(t, scenario.name, func(t *testing.T) {
			feedID := self.createFeed(t)
			feedEntries := func(t *testing.T) model.Entries {
				t.Helper()
				entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
					filter.Order = "published_at"
					filter.Direction = "desc"
				})
				require.GreaterOrEqual(t, len(entries), 2, "expected more feed entries")
				return entries
			}

			entries := feedEntries(t)
			targetIDs := []int64{entries[0].ID, entries[1].ID}

			if scenario.initialStatus == read {
				t.Logf("Mark entry ID %v as read", targetIDs)
				require.NoError(t,
					self.client.UpdateEntries(targetIDs, read))
			}

			if scenario.initialStarred {
				t.Logf("Mark entry ID %v as starred", targetIDs)
				require.NoError(t,
					self.client.UpdateEntriesStarred(targetIDs, true))
			}

			form := url.Values{
				"i": {
					strconv.FormatInt(entries[0].ID, 10),
					googlereader.LongItemID(entries[1].ID),
				},
			}
			maps.Copy(form, scenario.form)

			logged := self.googleReader(t)
			logged.PostOK(t, "/reader/api/0/edit-tag", form)

			entries = feedEntries(t)
			for _, entry := range entries[:2] {
				expected := model.Entry{
					Status:  scenario.expectedStatus,
					Starred: scenario.expectedStarred,
				}
				got := model.Entry{Status: entry.Status, Starred: entry.Starred}
				assert.Equal(t, expected, got, "got unexpected entry")
			}

			expected := model.Entry{Status: unread}
			got := model.Entry{
				Status:  entries[2].Status,
				Starred: entries[2].Starred,
			}
			assert.Equal(t, expected, got,
				"Expected the entry not listed in the request to be unchanged")
		})
	}
}

func (self *TestSuite) TestGoogle_editTag_invalid(t *testing.T) {
	feedID := self.createFeed(t)
	feedEntries := func(t *testing.T) model.Entries {
		t.Helper()
		entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
			filter.Order = "published_at"
			filter.Direction = "desc"
		})
		require.NotEmpty(t, entries, "expected more feed entries")
		return entries
	}

	entries := feedEntries(t)
	itemID := googlereader.LongItemID(entries[0].ID)

	scenarios := []struct {
		name string
		form url.Values
	}{
		{
			"missing item ID",
			url.Values{"a": {googlereader.ReadStreamID()}},
		},
		{
			"invalid item ID",
			url.Values{"i": {"invalid"}, "a": {googlereader.ReadStreamID()}},
		},
		{
			"item ID with trailing characters",
			url.Values{
				"i": {itemID + "garbage"},
				"a": {googlereader.ReadStreamID()},
			},
		},
		// The handler reports invalid tags as server errors.
		{"no tags", url.Values{"i": {itemID}}},
		{
			"invalid tag",
			url.Values{"i": {itemID}, "a": {"invalid"}},
		},
		{
			"label tag",
			url.Values{"i": {itemID}, "a": {googlereader.LabelStreamID("All")}},
		},
		{
			"add and remove read",
			url.Values{
				"i": {itemID},
				"a": {googlereader.ReadStreamID()},
				"r": {googlereader.ReadStreamID()},
			},
		},
		{
			"add read then kept-unread",
			url.Values{
				"i": {itemID},
				"a": {
					googlereader.ReadStreamID(),
					googlereader.KeptUnreadStreamID(),
				},
			},
		},
		{
			"add kept-unread then read",
			url.Values{
				"i": {itemID},
				"a": {
					googlereader.KeptUnreadStreamID(),
					googlereader.ReadStreamID(),
				},
			},
		},
		{
			"add and remove kept-unread",
			url.Values{
				"i": {itemID},
				"a": {googlereader.KeptUnreadStreamID()},
				"r": {googlereader.KeptUnreadStreamID()},
			},
		},
		{
			"add and remove starred",
			url.Values{
				"i": {itemID},
				"a": {googlereader.StarredStreamID()},
				"r": {googlereader.StarredStreamID()},
			},
		},
	}

	logged := self.googleReader(t)

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			status, body := logged.Post(t, "/reader/api/0/edit-tag", scenario.form)
			assert.Equal(t, http.StatusBadRequest, status,
				"unexpected status, got %s", string(body))
		})
	}

	for _, entry := range feedEntries(t) {
		expected := model.Entry{Status: model.EntryStatusUnread}
		got := model.Entry{Status: entry.Status, Starred: entry.Starred}
		assert.Equal(t, expected, got,
			"Expected entry %d to be unchanged", entry.ID)
	}
}

func (self *TestSuite) TestGoogle_markAllRead_ok(t *testing.T) {
	feedID := self.createFeed(t)
	feedEntries := func(t *testing.T, feedID int64) model.Entries {
		t.Helper()
		entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
			filter.Order = "published_at"
			filter.Direction = "asc"
		})
		require.GreaterOrEqual(t, len(entries), 3, "expected more feed entries")
		return entries
	}

	entries := feedEntries(t, feedID)
	before := entries[2].Date
	read, unread := model.EntryStatusRead, model.EntryStatusUnread

	self.TearDownTest(t)

	scenarios := []struct {
		name             string
		form             func(feedID int64) url.Values
		expectedStatuses []string
		expectedOthers   []string
	}{
		{
			"feed",
			func(feedID int64) url.Values {
				return url.Values{"s": {googlereader.FeedStreamID(feedID)}}
			},
			[]string{read, read, read},
			[]string{unread, unread, unread},
		},
		{
			"label",
			func(feedID int64) url.Values {
				return url.Values{"s": {googlereader.LabelStreamID("All")}}
			},
			[]string{read, read, read},
			[]string{unread, unread, unread},
		},
		{
			"reading list",
			func(feedID int64) url.Values {
				return url.Values{"s": {googlereader.ReadingListStreamID()}}
			},
			[]string{read, read, read},
			[]string{read, read, read},
		},
		{
			"feed before a timestamp in seconds",
			func(feedID int64) url.Values {
				return url.Values{
					"s":  {googlereader.FeedStreamID(feedID)},
					"ts": {strconv.FormatInt(before.Unix(), 10)},
				}
			},
			[]string{read, read, unread},
			[]string{unread, unread, unread},
		},
		{
			"feed before a timestamp in microseconds",
			func(feedID int64) url.Values {
				return url.Values{
					"s":  {googlereader.FeedStreamID(feedID)},
					"ts": {strconv.FormatInt(before.UnixMicro(), 10)},
				}
			},
			[]string{read, read, unread},
			[]string{unread, unread, unread},
		},
	}

	for _, scenario := range scenarios {
		self.Run(t, scenario.name, func(t *testing.T) {
			feedID := self.createFeed(t)

			category := self.createCategoryName(t, "News")
			otherFeedID, _ := self.createFeedURL(t, "/releases.atom",
				func(r *model.FeedCreationRequest) {
					r.CategoryID = category.ID
				})

			logged := self.googleReader(t)
			logged.PostOK(t, "/reader/api/0/mark-all-as-read", scenario.form(feedID))

			entries := feedEntries(t, feedID)[:3]
			assert.Equal(t, scenario.expectedStatuses, entries.Statuses(),
				"Unexpected statuses for the feed")

			otherEntires := feedEntries(t, otherFeedID)[:3]
			assert.Equal(t, scenario.expectedOthers, otherEntires.Statuses(),
				"Unexpected statuses for the other feed")
		})
	}
}

func (self *TestSuite) TestGoogle_markAllRead_invalid(t *testing.T) {
	feedID := self.createFeed(t)

	scenarios := []struct {
		name           string
		form           url.Values
		expectedStatus int
	}{
		{
			"unknown label",
			url.Values{"s": {googlereader.LabelStreamID("Unknown")}},
			http.StatusNotFound,
		},
		{
			"unknown feed",
			url.Values{"s": {googlereader.FeedStreamID(feedID + 1_000_000)}},
			http.StatusNotFound,
		},
		{"missing stream", url.Values{}, http.StatusBadRequest},
		{
			"invalid stream",
			url.Values{"s": {"invalid"}},
			http.StatusBadRequest,
		},
		{
			"unsupported stream",
			url.Values{"s": {googlereader.StarredStreamID()}},
			http.StatusBadRequest,
		},
		{
			"invalid feed ID",
			url.Values{"s": {"feed/invalid"}},
			http.StatusBadRequest,
		},
		{"zero feed ID", url.Values{"s": {"feed/0"}}, http.StatusBadRequest},
		{"negative feed ID", url.Values{"s": {"feed/-1"}}, http.StatusBadRequest},
		{
			"invalid timestamp",
			url.Values{
				"s":  {googlereader.FeedStreamID(feedID)},
				"ts": {"yesterday"},
			},
			http.StatusBadRequest,
		},
	}

	logged := self.googleReader(t)

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			status, body := logged.Post(t, "/reader/api/0/mark-all-as-read",
				scenario.form)
			assert.Equal(t, scenario.expectedStatus, status,
				"unexpected status, got %s", string(body))
		})
	}

	entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "desc"
	})
	i := slices.IndexFunc(entries, func(e *model.Entry) bool {
		return e.Status != model.EntryStatusUnread
	})
	assert.Equal(t, -1, i, "Expected the entries to stay unread")
}

func (self *TestSuite) TestGoogle_usersCannotReadOther(t *testing.T) {
	feedID := self.createFeed(t)

	intruder, otherClient := self.makeRandomUser(t)
	t.Cleanup(func() {
		t.Helper()
		require.NoError(t, self.admin.DeleteUser(intruder.ID))
	})
	intruder, logged := self.googleReaderUser(t, intruder, otherClient)

	streams := []struct {
		name   string
		stream string
	}{
		{"item IDs of the reading list", googlereader.ReadingListStreamID()},
		{"item IDs of the feed", googlereader.FeedStreamID(feedID)},
	}

	for _, scenario := range streams {
		t.Run(scenario.name, func(t *testing.T) {
			var result googlereader.StreamIDResponse
			logged.GetJSON(t, "/reader/api/0/stream/items/ids",
				url.Values{"s": {scenario.stream}}, &result)
			assert.Empty(t, result.ItemRefs, "Expected no item")
		})
	}

	entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "desc"
	})
	require.NotEmpty(t, entries, "expected more feed entries")

	t.Run("item contents", func(t *testing.T) {
		var result googlereader.StreamContentItemsResponse
		logged.PostJSON(t, "/reader/api/0/stream/items/contents",
			url.Values{"i": entries.StringIDs()},
			&result)
		assert.Empty(t, result.Items, "Expected no item")
	})

	t.Run("subscription list", func(t *testing.T) {
		var result googlereader.SubscriptionsResponse
		logged.GetJSON(t, "/reader/api/0/subscription/list", nil, &result)
		assert.Empty(t, result.Subscriptions, "Expected no subscription")
	})

	t.Run("tag list", func(t *testing.T) {
		var result googlereader.TagsResponse
		logged.GetJSON(t, "/reader/api/0/tag/list", nil, &result)
		expected := []googlereader.SubscriptionCategoryResponse{
			{ID: googlereader.UserStarredStreamID(intruder.ID)},
			{
				ID:    googlereader.UserLabelStreamID(intruder.ID, "All"),
				Label: "All",
				Type:  "folder",
			},
		}
		assert.Equal(t, expected, result.Tags,
			"Expected only the tags of the intruder")
	})
}

func (self *TestSuite) TestGoogle_usersCannotChangeOther(t *testing.T) {
	category := self.createCategoryName(t, "Private")
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		CategoryID: category.ID,
	})

	feedEntries := func(t *testing.T) model.Entries {
		entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
			filter.Order = "published_at"
			filter.Direction = "desc"
		})
		require.NotEmpty(t, entries, "expected more feed entries")
		return entries
	}
	entries := feedEntries(t)

	intruder, otherClient := self.makeRandomUser(t)
	t.Cleanup(func() {
		t.Helper()
		require.NoError(t, self.admin.DeleteUser(intruder.ID))
	})
	intruder, logged := self.googleReaderUser(t, intruder, otherClient)

	// The requests either succeed without changing anything, or fail as if the
	// data did not exist.
	scenarios := []struct {
		name           string
		path           string
		form           url.Values
		expectedStatus int
	}{
		{
			"mark the items as read and starred",
			"/reader/api/0/edit-tag",
			url.Values{
				"i": entries.StringIDs(),
				"a": {
					googlereader.ReadStreamID(),
					googlereader.StarredStreamID(),
				},
			},
			http.StatusOK,
		},
		{
			"mark the feed as read",
			"/reader/api/0/mark-all-as-read",
			url.Values{"s": {googlereader.FeedStreamID(feedID)}},
			http.StatusNotFound,
		},
		{
			"mark the label as read",
			"/reader/api/0/mark-all-as-read",
			url.Values{"s": {googlereader.LabelStreamID(category.Title)}},
			http.StatusNotFound,
		},
		{
			"rename the feed",
			"/reader/api/0/subscription/edit",
			url.Values{
				"ac": {"edit"},
				"s":  {googlereader.FeedStreamID(feedID)},
				"t":  {"Stolen"},
			},
			http.StatusBadRequest,
		},
		{
			"move the feed",
			"/reader/api/0/subscription/edit",
			url.Values{
				"ac": {"edit"},
				"s":  {googlereader.FeedStreamID(feedID)},
				"a":  {googlereader.LabelStreamID("Stolen")},
			},
			http.StatusBadRequest,
		},
		{
			"unsubscribe from the feed",
			"/reader/api/0/subscription/edit",
			url.Values{
				"ac": {"unsubscribe"},
				"s":  {googlereader.FeedStreamID(feedID)},
			},
			http.StatusOK,
		},
		{
			"rename the label",
			"/reader/api/0/rename-tag",
			url.Values{
				"s":    {googlereader.LabelStreamID("Private")},
				"dest": {googlereader.LabelStreamID("Stolen")},
			},
			http.StatusNotFound,
		},
		{
			"remove the label",
			"/reader/api/0/disable-tag",
			url.Values{"s": {googlereader.LabelStreamID("Private")}},
			http.StatusOK,
		},
	}

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			status, body := logged.Post(t, scenario.path, scenario.form)
			assert.Equal(t, scenario.expectedStatus, status,
				"unexpected status, got %s", string(body))
		})
	}

	feed, err := self.client.Feed(feedID)
	require.NoError(t, err, "Expected the feed of the owner to remain")
	require.NotNil(t, feed)
	assert.Equal(t, self.cfg.FeedTitle, feed.Title,
		"Expected the feed title to be unchanged")
	assert.Equal(t, category.Title, feed.Category.Title,
		"Expected the feed category to be unchanged")

	i := slices.IndexFunc(feedEntries(t), func(e *model.Entry) bool {
		return e.Status != model.EntryStatusUnread || e.Starred
	})
	assert.Equal(t, -1, i, "Expected the entries to be unchanged")

	categories, err := self.client.Categories()
	require.NoError(t, err)
	assert.Equal(t, []string{"All", category.Title}, categories.Titles(),
		"Expected the categories of the owner to be unchanged")

	categories, err = otherClient.Categories()
	require.NoError(t, err)
	assert.Equal(t, []string{"All"}, categories.Titles(),
		"Expected the categories of the intruder to be unchanged")
}
