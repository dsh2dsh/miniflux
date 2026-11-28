//go:build e2e

package e2e

import (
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

	"miniflux.app/v2/internal/googlereader"
	"miniflux.app/v2/internal/model"
)

func (self *TestSuite) googleReader(t *testing.T) *googleReader {
	t.Helper()

	m := model.UserModificationRequest{
		GoogleReaderPassword: &self.cfg.GoogleReaderPassword,
	}
	user, err := self.client.UpdateUser(self.user.ID, &m)
	require.NoError(t, err)
	require.NotNil(t, user)
	self.user = user

	var login googlereader.LoginResponse
	greader := googleReader{BaseURL: self.cfg.BaseURL}
	greader.PostJSON(t, "/accounts/ClientLogin", url.Values{
		"Email":  {self.user.Username},
		"Passwd": {self.cfg.GoogleReaderPassword},
	}, &login)

	require.NotEmpty(t, login.Auth, "ClientLogin returned an empty token")
	require.Equal(t, googlereader.LoginResponse{
		SID:  login.Auth,
		LSID: login.Auth,
		Auth: login.Auth,
	}, login, "Unexpected ClientLogin response")

	return &googleReader{self.cfg.BaseURL, login.Auth}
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

	feedURL := self.makeFeedURL(t, "/releases.atom")
	keptFeedID := self.createFeedWith(t, model.FeedCreationRequest{
		FeedURL: feedURL.String(),
	})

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
			"move an unknown feed",
			url.Values{
				"ac": {"edit"},
				"s":  {unknownFeed},
				"a":  {googlereader.LabelStreamID("Tech")},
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
	require.NoError(t, err)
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

		// The store refuses to remove the last category, and the handler reports it
		// as a server error.
		{
			"last category",
			[]string{googlereader.LabelStreamID("All")},
			http.StatusInternalServerError,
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
