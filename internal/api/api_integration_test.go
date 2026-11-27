// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
//go:build e2e

package api

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/caarlos0/env/v11"
	dotenv "github.com/dsh2dsh/expx-dotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"miniflux.app/v2/internal/client"
	"miniflux.app/v2/internal/model"
)

type integrationConfig struct {
	BaseURL           string `env:"TEST_MINIFLUX_BASE_URL,required"`
	AdminUsername     string `env:"ADMIN_USERNAME,required"`
	AdminPassword     string `env:"ADMIN_PASSWORD,required"`
	RegularUsername   string `env:"TEST_MINIFLUX_REGULAR_USERNAME_PREFIX"`
	RegularPassword   string `env:"TEST_MINIFLUX_REGULAR_PASSWORD"`
	FeedURL           string `env:"TEST_MINIFLUX_FEED_URL"`
	FeedTitle         string `env:"TEST_MINIFLUX_FEED_TITLE"`
	SubscriptionTitle string `env:"TEST_MINIFLUX_SUBSCRIPTION_TITLE"`
	WebsiteURL        string `env:"TEST_MINIFLUX_WEBSITE_URL"`
	TestListenAddr    string `env:"TEST_LISTEN_ADDR"`

	seq atomic.Int64
}

func newIntegrationConfig(t *testing.T) *integrationConfig {
	t.Helper()

	c := &integrationConfig{
		RegularUsername:   "regular_test_user",
		RegularPassword:   "regular_test_user_password",
		FeedURL:           "http://127.0.0.1:8000/feed.xml",
		FeedTitle:         "Miniflux",
		SubscriptionTitle: "Miniflux",
		WebsiteURL:        "http://127.0.0.1:8000",
		TestListenAddr:    "127.0.0.1:8000",
	}

	err := dotenv.New().Load(func() error { return env.Parse(c) })
	require.NoError(t, err)
	return c
}

func (self *integrationConfig) RandomUsername() string {
	return self.RegularUsername + "_" + strconv.FormatInt(self.seq.Add(1), 16)
}

func TestHealthcheckEndpoint(t *testing.T) {
	cfg := newIntegrationConfig(t)
	api := client.NewClient(cfg.BaseURL)
	require.NoError(t, api.Healthcheck())
}

func TestEndpointSuite(t *testing.T) {
	cfg := newIntegrationConfig(t)
	admin := client.NewClient(cfg.BaseURL, cfg.AdminUsername,
		cfg.AdminPassword)
	require.NotNil(t, admin)
	require.NoError(t, admin.Healthcheck())

	l, err := net.Listen("tcp", cfg.TestListenAddr)
	require.NoError(t, err)
	ts := httptest.NewUnstartedServer(http.FileServer(http.Dir("testdata")))
	ts.Listener = l
	ts.Start()
	t.Log("httptest.Server listens on", ts.URL)

	t.Cleanup(func() {
		t.Log("closing httptest.Server ...")
		ts.Close()
	})

	for method := range reflect.TypeFor[*TestSuite]().Methods() {
		if !strings.HasPrefix(method.Name, "Test") {
			continue
		}
		t.Run(method.Name, func(t *testing.T) {
			t.Parallel()
			testSuite := TestSuite{cfg: cfg, admin: admin}
			testSuite.SetT(t)
			testSuite.SetupTest()
			t.Cleanup(testSuite.TearDownTest)
			method.Func.Call([]reflect.Value{
				reflect.ValueOf(&testSuite),
				reflect.ValueOf(t),
			})
		})
	}
}

type TestSuite struct {
	suite.Suite

	cfg   *integrationConfig
	admin *client.Client

	user   *model.User
	client *client.Client
}

func (self *TestSuite) SetupTest() {
	username := self.cfg.RandomUsername()
	user, err := self.admin.CreateUser(username, self.cfg.RegularPassword, false)
	self.Require().NoError(err)
	self.Require().NotNil(user)
	self.Require().Equal(username, user.Username, "Invalid username")
	self.user = user

	client := client.NewClient(self.cfg.BaseURL, user.Username,
		self.cfg.RegularPassword)
	self.Require().NotNil(client)
	self.client = client
}

func (self *TestSuite) TearDownTest() {
	if self.user == nil {
		return
	}

	self.Require().NoError(self.admin.DeleteUser(self.user.ID))
	self.user = nil
	self.client = nil
}

func (self *TestSuite) createFeed(t *testing.T) int64 {
	t.Helper()
	return self.createFeedWith(t, model.FeedCreationRequest{})
}

func (self *TestSuite) createFeedWith(t *testing.T, r model.FeedCreationRequest,
) int64 {
	t.Helper()

	if r.FeedURL == "" {
		r.FeedURL = self.cfg.FeedURL
	}

	feedID, err := self.client.CreateFeed(&r)
	require.NoError(t, err)
	assert.NotZero(t, feedID, "Invalid feedID")
	return feedID
}

func (self *TestSuite) checkFeedIsRead(t *testing.T, feedID int64) {
	t.Helper()

	results, err := self.client.FeedEntries(feedID, nil)
	require.NoError(t, err)
	require.NotNil(t, results)
	t.Log("Got entries:", len(results.Entries))

	i := slices.IndexFunc(results.Entries, func(entry *model.Entry) bool {
		return entry.Status != model.EntryStatusRead
	})

	if !assert.Equal(t, -1, i) {
		entry := results.Entries[i]
		t.Logf("Status for entry %d was %q instead of %q",
			entry.ID, entry.Status, model.EntryStatusRead)
	}
}

func (self *TestSuite) createCategory(t *testing.T) *model.Category {
	t.Helper()
	category, err := self.client.CreateCategory("My category")
	require.NoError(t, err)
	require.NotNil(t, category)
	return category
}

func (self *TestSuite) makeFeedURL(t *testing.T, p string) *url.URL {
	t.Helper()

	u, err := url.Parse(self.cfg.FeedURL)
	require.NoError(t, err)

	u2, err := url.Parse(p)
	require.NoError(t, err)
	return u.ResolveReference(u2)
}

func (self *TestSuite) TestVersionEndpoint(t *testing.T) {
	version, err := self.admin.Version()
	self.Require().NoError(err)
	self.Require().NotNil(version)

	self.NotEmpty(version.Version, "Version should not be empty")
	self.NotEmpty(version.Commit, "Commit should not be empty")
	self.NotEmpty(version.OS, "OS should not be empty")
}

func (self *TestSuite) TestInvalidCredentials(t *testing.T) {
	api := client.NewClient(self.cfg.BaseURL, "invalid", "invalid")
	self.Require().NotNil(api)

	_, err := api.Users()
	self.Require().Error(err, "Using bad credentials should raise an error")
	self.ErrorIs(err, client.ErrNotAuthorized,
		`A "Not Authorized" error should be raised`)
}

func (self *TestSuite) TestGetMeEndpoint(t *testing.T) {
	user, err := self.admin.Me()
	self.Require().NoError(err)
	self.Equal(self.cfg.AdminUsername, user.Username)
}

func (self *TestSuite) TestGetUsersEndpointAsAdmin(t *testing.T) {
	users, err := self.admin.Users()
	self.Require().NoError(err)

	self.Require().NotEmpty(users, "Users should not be empty")
	self.NotEmpty(users[0].ID, "Invalid userID")
	self.Equal(self.cfg.AdminUsername, users[0].Username, "Invalid username")
	self.Empty(users[0].Password, "Invalid password")
	self.Equal("en_US", users[0].Language, "Invalid language")
	self.Equal("system_sans_serif", users[0].Theme, "Invalid theme")
	self.Equal("UTC", users[0].Timezone, "Invalid timezone")
	self.True(users[0].IsAdmin, "Invalid role")
	self.Equal(100, users[0].EntriesPerPage, "Invalid entries per page")
	self.Equal("standalone", users[0].DisplayMode, "Invalid web app display mode")
	self.Equal("tap", users[0].GestureNav, "Invalid gesture navigation")
	self.Equal(265, users[0].DefaultReadingSpeed, "Invalid default reading speed")
	self.Equal(500, users[0].CJKReadingSpeed, "Invalid cjk reading speed")
}

func (self *TestSuite) TestGetUsersEndpointAsRegularUser(t *testing.T) {
	_, err := self.client.Users()
	self.Require().Error(err,
		"Regular users should not have access to the users endpoint")
}

func (self *TestSuite) TestCreateUserEndpointAsAdmin(t *testing.T) {
	self.Empty(self.user.Password, "Invalid password")
	self.Equal("en_US", self.user.Language, "Invalid language")
	self.Equal("system_sans_serif", self.user.Theme, "Invalid theme")
	self.Equal("UTC", self.user.Timezone, "Invalid timezone")
	self.False(self.user.IsAdmin, "Invalid role")
	self.Equal(100, self.user.EntriesPerPage, "Invalid entries per page")
	self.Equal("standalone", self.user.DisplayMode,
		"Invalid web app display mode")
	self.Equal("tap", self.user.GestureNav, "Invalid gesture navigation")
	self.Equal(265, self.user.DefaultReadingSpeed,
		"Invalid default reading speed")
	self.Equal(500, self.user.CJKReadingSpeed, "Invalid cjk reading speed")
}

func (self *TestSuite) TestCreateUserEndpointAsRegularUser(t *testing.T) {
	_, err := self.client.CreateUser(self.cfg.RandomUsername(),
		self.cfg.RegularPassword, false)
	self.Require().Error(err,
		"Regular users should not have access to the create user endpoint")
}

func (self *TestSuite) TestCannotCreateDuplicateUser(t *testing.T) {
	_, err := self.admin.CreateUser(self.cfg.AdminUsername,
		self.cfg.AdminPassword, true)
	self.Require().Error(err, "Duplicated users should not be allowed")
}

func (self *TestSuite) TestRemoveUserEndpointAsAdmin(t *testing.T) {
	user, err := self.admin.CreateUser(self.cfg.RandomUsername(),
		self.cfg.RegularPassword, false)
	self.Require().NoError(err)
	self.Require().NotNil(user)
	self.Require().NoError(self.admin.DeleteUser(user.ID))

	_, err = self.admin.UserByID(user.ID)
	self.Require().ErrorIs(err, client.ErrNotFound)
}

func (self *TestSuite) TestRemoveUserEndpointAsRegularUser(t *testing.T) {
	err := self.client.DeleteUser(self.user.ID)
	self.Require().Error(err,
		"Regular users should not have access to the remove user endpoint")
}

func (self *TestSuite) TestGetUserByIDEndpointAsAdmin(t *testing.T) {
	user, err := self.admin.Me()
	self.Require().NoError(err)
	self.Require().NotNil(user)

	userByID, err := self.admin.UserByID(user.ID)
	self.Require().NoError(err)
	self.Require().NotNil(userByID)

	self.Equal(user.ID, userByID.ID, "Invalid userID")
	self.Equal(user.Username, userByID.Username, "Invalid username")
	self.Empty(userByID.Password, "The password field must be empty")
	self.Equal(user.Language, userByID.Language, "Invalid language")
	self.Equal(user.Theme, userByID.Theme, "Invalid theme")
	self.Equal(user.Timezone, userByID.Timezone, "Invalid timezone")
	self.Equal(user.IsAdmin, userByID.IsAdmin, "Invalid role")
	self.Equal(user.EntriesPerPage, userByID.EntriesPerPage,
		"Invalid entries per page")
	self.Equal(user.DisplayMode, userByID.DisplayMode,
		"Invalid web app display mode")
	self.Equal(user.GestureNav, userByID.GestureNav,
		"Invalid gesture navigation")
	self.Equal(user.DefaultReadingSpeed, userByID.DefaultReadingSpeed,
		"Invalid default reading speed")
	self.Equal(user.CJKReadingSpeed, userByID.CJKReadingSpeed,
		"Invalid cjk reading speed")
	self.Equal(user.EntryDirection, userByID.EntryDirection,
		"Invalid entry direction")
	self.Equal(user.EntryOrder, userByID.EntryOrder, "Invalid entry order")
}

func (self *TestSuite) TestGetUserByIDEndpointAsRegularUser(t *testing.T) {
	_, err := self.client.UserByID(self.user.ID)
	self.Require().Error(err,
		"Regular users should not have access to the user by ID endpoint")
}

func (self *TestSuite) TestGetUserByUsernameEndpointAsAdmin(t *testing.T) {
	user, err := self.admin.Me()
	self.Require().NoError(err)
	self.Require().NotNil(user)

	userByUsername, err := self.admin.UserByUsername(user.Username)
	self.Require().NoError(err)

	self.Equal(user.ID, userByUsername.ID, "Invalid userID")
	self.Equal(user.Username, userByUsername.Username, "Invalid username")
	self.Empty(userByUsername.Password, "The password field must be empty")
	self.Equal(user.Language, userByUsername.Language, "Invalid language")
	self.Equal(user.Theme, userByUsername.Theme, "Invalid theme")
	self.Equal(user.Timezone, userByUsername.Timezone, "Invalid timezone")
	self.Equal(user.IsAdmin, userByUsername.IsAdmin, "Invalid role")
	self.Equal(user.EntriesPerPage, userByUsername.EntriesPerPage,
		"Invalid entries per page")
	self.Equal(user.DisplayMode, userByUsername.DisplayMode, "Invalid web app display mode")
	self.Equal(user.GestureNav, userByUsername.GestureNav,
		"Invalid gesture navigation")
	self.Equal(user.DefaultReadingSpeed, userByUsername.DefaultReadingSpeed,
		"Invalid default reading speed")
	self.Equal(user.CJKReadingSpeed, userByUsername.CJKReadingSpeed,
		"Invalid cjk reading speed")
	self.Equal(user.EntryDirection, userByUsername.EntryDirection,
		"Invalid entry direction")
}

func (self *TestSuite) TestGetUserByUsernameEndpointAsRegularUser(t *testing.T) {
	_, err := self.client.UserByUsername(self.user.Username)
	self.Require().Error(err,
		"Regular users should not have access to the user by username endpoint")
}

func (self *TestSuite) TestUpdateUserEndpoint(t *testing.T) {
	const js = "alert('Hello, World!');"

	tests := []struct {
		name    string
		req     model.UserModificationRequest
		wantErr bool
		assert  func(updatedUser *model.User)
	}{
		{
			name: "default theme",
			req: model.UserModificationRequest{
				Theme: new("dark_serif"),
			},
			assert: func(updatedUser *model.User) {
				self.Equal("dark_serif", updatedUser.Theme, "Invalid theme")
			},
		},
		{
			name: "external fonts",
			req: model.UserModificationRequest{
				ExternalFontHosts: new("  fonts.example.org  "),
			},
			assert: func(updatedUser *model.User) {
				self.Equal("fonts.example.org", updatedUser.ExternalFontHosts,
					"Invalid external font hosts")
			},
		},
		{
			name: "invalid external fonts",
			req: model.UserModificationRequest{
				ExternalFontHosts: new("'self' *"),
			},
			wantErr: true,
		},
		{
			name: "custom js",
			req: model.UserModificationRequest{
				CustomJS: new(js),
			},
			assert: func(updatedUser *model.User) {
				self.Equal(js, updatedUser.CustomJS, "Invalid custom JS")
			},
		},
		{
			name: "invalid theme",
			req: model.UserModificationRequest{
				Theme: new("invalid_theme"),
			},
			wantErr: true,
		},
		{
			name: "AlwaysOpenExternalLinks",
			req: model.UserModificationRequest{
				AlwaysOpenExternalLinks: new(true),
			},
			assert: func(updatedUser *model.User) {
				self.True(updatedUser.Extra.AlwaysOpenExternalLinks)
			},
		},
	}

	for _, tt := range tests {
		self.Run(tt.name, func() {
			updatedUser, err := self.client.UpdateUser(self.user.ID, &tt.req)
			if tt.wantErr {
				self.T().Log(err)
				self.Require().Error(err)
				return
			}
			tt.assert(updatedUser)
		})
	}
}

func (self *TestSuite) TestRegularUsersCannotUpdateOtherUsers(t *testing.T) {
	adminUser, err := self.admin.Me()
	self.Require().NoError(err)
	self.Require().NotNil(adminUser)

	userUpdateRequest := model.UserModificationRequest{
		Theme: new("dark_serif"),
	}

	_, err = self.client.UpdateUser(adminUser.ID, &userUpdateRequest)
	self.Require().Error(err,
		"Regular users should not be able to update other users")
}

func (self *TestSuite) TestAPIKeysEndpoint(t *testing.T) {
	apiKeys, err := self.client.APIKeys()
	self.Require().NoError(err)
	self.Empty(apiKeys, "Expected no API keys")

	// Create an API key for the user.
	apiKey, err := self.client.CreateAPIKey("Test API Key")
	self.Require().NoError(err)
	self.NotZero(apiKey.ID, "Invalid API key ID")
	self.Equal(self.user.ID, apiKey.UserID, "Invalid user ID for API key")
	self.NotEmpty(apiKey.Token, "Invalid API key token")
	self.Equal("Test API Key", apiKey.Description, "Invalid API key description")

	// Create a duplicate API key with the same description.
	_, err = self.client.CreateAPIKey("Test API Key")
	self.T().Log(err)
	self.Require().Error(err,
		"Creating a duplicate API key with the same description should raise an error")

	// Fetch the API keys again.
	apiKeys, err = self.client.APIKeys()
	self.Require().NoError(err)
	self.Equal([]model.APIKey{*apiKey}, apiKeys)

	// Create a new client using the API key.
	apiKeyClient := client.NewClient(self.cfg.BaseURL, apiKey.Token)
	self.Require().NotNil(apiKeyClient)

	// Fetch the user using the API key client.
	user, err := apiKeyClient.Me()
	self.Require().NoError(err)

	// Verify the user matches the regular test user.
	self.Equal(self.user.ID, user.ID)

	// Delete the API key.
	err = self.client.DeleteAPIKey(apiKey.ID)
	self.Require().NoError(err)

	// Verify the API key is deleted.
	apiKeys, err = self.client.APIKeys()
	self.Require().NoError(err)
	self.Empty(apiKeys, "Expected no API keys after deletion")

	// Try to delete the API key again, it should return an error.
	err = self.client.DeleteAPIKey(apiKey.ID)
	self.T().Log(err)
	self.Require().ErrorIs(err, client.ErrNotFound,
		"Deleting a non-existent API key should raise 'not found' error")

	// Try to create an API key with an empty description.
	_, err = self.client.CreateAPIKey("")
	self.T().Log(err)
	self.Require().Error(err,
		"Creating an API key with an empty description should raise an error")
}

func (self *TestSuite) TestMarkUserAsReadEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	self.Require().NoError(self.client.MarkAllAsRead(self.user.ID))
	self.checkFeedIsRead(t, feedID)
}

func (self *TestSuite) TestCannotMarkUserAsReadAsOtherUser(t *testing.T) {
	adminUser, err := self.admin.Me()
	self.Require().NoError(err)
	self.Require().NotNil(adminUser)

	err = self.client.MarkAllAsRead(adminUser.ID)
	self.Require().Error(err,
		"Non-admin users should not be able to mark another user as read")
}

func (self *TestSuite) TestCreateCategoryEndpoint(t *testing.T) {
	category := self.createCategory(t)
	self.NotEmpty(category.ID, "Invalid categoryID")
	self.Positive(category.UserID, "Invalid userID")
	self.Equal("My category", category.Title, "Invalid title")
	self.False(category.HideGlobally, "Invalid hide globally value")
}

func (self *TestSuite) TestCreateCategoryWithEmptyTitle(t *testing.T) {
	_, err := self.client.CreateCategory("")
	self.T().Log(err)
	self.Require().Error(err,
		"Creating a category with an empty title should raise an error")
}

func (self *TestSuite) TestCannotCreateDuplicatedCategory(t *testing.T) {
	category := self.createCategory(t)
	_, err := self.client.CreateCategory(category.Title)
	self.T().Log(err)
	self.Require().Error(err, "Duplicated categories should not be allowed")
}

func (self *TestSuite) TestCreateCategoryWithOptions(t *testing.T) {
	categoryCreate := model.CategoryCreationRequest{
		Title:        "My category",
		HideGlobally: true,
	}
	newCategory, err := self.client.CreateCategoryWithOptions(&categoryCreate)
	self.Require().NoError(err,
		"Creating a category with options should not raise an error")

	categories, err := self.client.Categories()
	self.Require().NoError(err)

	i := slices.IndexFunc(categories, func(c *model.Category) bool {
		return c.ID == newCategory.ID
	})
	self.Require().GreaterOrEqual(i, 0)

	category := categories[i]
	self.Equal(newCategory.Title, category.Title, "Invalid title")
	self.True(category.HideGlobally, "Invalid hide globally value")
}

func (self *TestSuite) TestUpdateCategoryEndpoint(t *testing.T) {
	category := self.createCategory(t)

	const title = "new title"
	updatedCategory, err := self.client.UpdateCategory(category.ID, title)
	self.Require().NoError(err)
	self.Equal(category.ID, updatedCategory.ID, "Invalid categoryID")
	self.Equal(self.user.ID, updatedCategory.UserID, "Invalid userID")
	self.Equal(title, updatedCategory.Title, "Invalid title")
	self.False(updatedCategory.HideGlobally, "Invalid hide globally value")
}

func (self *TestSuite) TestUpdateCategoryWithOptions(t *testing.T) {
	categoryCreate := model.CategoryCreationRequest{Title: "My category"}
	newCategory, err := self.client.CreateCategoryWithOptions(&categoryCreate)
	self.Require().NoError(err,
		"Creating a category with options should not raise an error")

	const title = "new title"
	categoryModify := model.CategoryModificationRequest{
		Title: new(title),
	}
	updatedCategory, err := self.client.UpdateCategoryWithOptions(
		newCategory.ID, &categoryModify)
	self.Require().NoError(err)
	self.Equal(newCategory.ID, updatedCategory.ID, "Invalid categoryID")
	self.Equal(title, updatedCategory.Title, "Invalid title")
	self.False(updatedCategory.HideGlobally, "Invalid hide globally value")

	categoryModify = model.CategoryModificationRequest{
		HideGlobally: new(true),
	}
	updatedCategory, err = self.client.UpdateCategoryWithOptions(
		newCategory.ID, &categoryModify)
	self.Require().NoError(err)
	self.Equal(newCategory.ID, updatedCategory.ID, "Invalid categoryID")
	self.Equal(title, updatedCategory.Title, "Invalid title")
	self.True(updatedCategory.HideGlobally, "Invalid hide globally value")

	categoryModify = model.CategoryModificationRequest{
		HideGlobally: new(false),
	}
	updatedCategory, err = self.client.UpdateCategoryWithOptions(
		newCategory.ID, &categoryModify)
	self.Require().NoError(err)
	self.Equal(newCategory.ID, updatedCategory.ID, "Invalid categoryID")
	self.Equal(title, updatedCategory.Title, "Invalid title")
	self.False(updatedCategory.HideGlobally, "Invalid hide globally value")
}

func (self *TestSuite) TestUpdateInexistingCategory(t *testing.T) {
	_, err := self.admin.UpdateCategory(123456789, "new title")
	self.T().Log(err)
	self.Require().Error(err,
		"Updating an inexisting category should raise an error")
}

func (self *TestSuite) TestDeleteCategoryEndpoint(t *testing.T) {
	category := self.createCategory(t)
	self.Require().NoError(self.client.DeleteCategory(category.ID))
}

func (self *TestSuite) TestCannotDeleteInexistingCategory(t *testing.T) {
	err := self.admin.DeleteCategory(123456789)
	self.T().Log(err)
	self.Require().Error(err,
		"Deleting an inexisting category should raise an error")
}

func (self *TestSuite) TestCannotDeleteCategoryOfAnotherUser(t *testing.T) {
	category := self.createCategory(t)
	err := self.admin.DeleteCategory(category.ID)
	self.T().Log(err)
	self.Require().Error(err,
		"Regular users should not be able to delete categories of other users")
}

func (self *TestSuite) TestGetCategoriesEndpoint(t *testing.T) {
	category := self.createCategory(t)

	categories, err := self.client.Categories()
	self.Require().NoError(err)
	self.Len(categories, 2, "Invalid number of categories")
	self.Equal(self.user.ID, categories[0].UserID, "Invalid userID")
	self.Equal("All", categories[0].Title, "Invalid title")
	self.Nil(categories[0].FeedCount, "Expected FeedCount to be nil")
	self.Nil(categories[0].TotalUnread, "Expected TotalUnread to be nil")

	self.Equal(category.ID, categories[1].ID)
	self.Equal(self.user.ID, categories[1].UserID, "Invalid userID")
	self.Equal("My category", categories[1].Title, "Invalid title")
	self.Nil(categories[1].FeedCount, "Expected FeedCount to be nil")
	self.Nil(categories[1].TotalUnread, "Expected TotalUnread to be nil")

	categories, err = self.client.CategoriesWithCounters()
	self.Require().NoError(err)
	self.Len(categories, 2, "Invalid number of categories")
	self.Require().NotNil(categories[1].FeedCount, "Expected FeedCount to be not nil")
	self.Require().NotNil(categories[1].TotalUnread, "Expected TotalUnread to be not nil")
	self.Zero(*categories[1].FeedCount)
	self.Zero(*categories[1].TotalUnread)
}

func (self *TestSuite) TestMarkCategoryAsReadEndpoint(t *testing.T) {
	category := self.createCategory(t)
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		CategoryID: category.ID,
	})
	self.Require().NoError(self.client.MarkCategoryAsRead(category.ID))
	self.checkFeedIsRead(t, feedID)
}

func (self *TestSuite) TestRefreshCategoryEndpoint_ok(t *testing.T) {
	feedID := self.createFeed(t)

	feed, err := self.client.Feed(feedID)
	self.Require().NoError(err)
	self.Require().NotNil(feed)

	self.Require().NoError(self.client.RefreshCategory(feed.Category.ID))
}

func (self *TestSuite) TestRefreshCategoryEndpoint_notExists(t *testing.T) {
	feedID := self.createFeed(t)

	feed, err := self.client.Feed(feedID)
	self.Require().NoError(err)
	self.Require().NotNil(feed)

	self.Require().ErrorIs(self.client.RefreshCategory(0), client.ErrNotFound,
		"Refreshing an inexisting category should raise a not found error")
}

func (self *TestSuite) TestRefreshCategoryEndpoint_anotherUser(t *testing.T) {
	user, err := self.admin.CreateUser(self.cfg.RandomUsername(),
		self.cfg.RegularPassword, false)
	self.Require().NoError(err)
	self.Require().NotNil(user)
	self.T().Cleanup(func() {
		self.Require().NoError(self.admin.DeleteUser(user.ID))
	})

	otherClient := client.NewClient(self.cfg.BaseURL, user.Username,
		self.cfg.RegularPassword)
	self.Require().NotNil(otherClient)

	category := self.createCategory(t)
	self.Require().ErrorIs(self.client.RefreshCategory(category.ID),
		client.ErrNotFound,
		"Refreshing a category of another user should raise a not found error")
}

func (self *TestSuite) TestCreateFeedEndpoint(t *testing.T) {
	category := self.createCategory(t)
	self.createFeedWith(t, model.FeedCreationRequest{
		CategoryID: category.ID,
	})
}

func (self *TestSuite) TestCreateFeedEndpoint_2entries(t *testing.T) {
	feedURL := self.makeFeedURL(t, "/2entries.xml")
	self.T().Log(feedURL)
	feedID := self.createFeedWith(t,
		model.FeedCreationRequest{FeedURL: feedURL.String()})

	result, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err)
	self.Require().NotNil(result)
	self.Len(result.Entries, 2)
}

func (self *TestSuite) TestCreateFeedEndpoint_2hash(t *testing.T) {
	feedURL := self.makeFeedURL(t, "/2hash.xml")
	self.T().Log(feedURL)
	feedID := self.createFeedWith(t,
		model.FeedCreationRequest{FeedURL: feedURL.String()})

	result, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err)
	self.Require().NotNil(result)
	self.Len(result.Entries, 1)
}

func (self *TestSuite) TestCannotCreateDuplicatedFeed(t *testing.T) {
	self.createFeed(t)
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL: self.cfg.FeedURL,
	})
	self.T().Log(err)
	self.Require().Error(err, "Duplicated feeds should not be allowed")
}

func (self *TestSuite) TestFeedCreationWithoutCategory(t *testing.T) {
	self.createFeed(t)

	categories, err := self.client.Categories()
	self.Require().NoError(err)
	self.Require().NotEmpty(categories)

	for _, category := range categories {
		self.Require().NoError(self.client.DeleteCategory(category.ID))
	}

	_, err = self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL: self.cfg.FeedURL,
	})
	self.T().Log(err)
	self.Require().ErrorIs(err, client.ErrNotFound,
		"Create feeds without default category should not be allowed")

	opml := `
<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
  <body>
    <outline title="Test" text="Test" xmlUrl="` + self.cfg.FeedURL + `"></outline>
  </body>
</opml>`

	err = self.client.Import(io.NopCloser(bytes.NewReader([]byte(opml))))
	self.T().Log(err)
	self.Require().ErrorIs(err, client.ErrNotFound,
		"Import feeds without default category should not be allowed")
}

func (self *TestSuite) TestCreateFeedWithInexistingCategory(t *testing.T) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL:    self.cfg.FeedURL,
		CategoryID: 123456789,
	})
	self.T().Log(err)
	self.Require().Error(err,
		"Creating a feed with an inexisting category should raise an error")
}

func (self *TestSuite) TestCreateFeedWithEmptyFeedURL(t *testing.T) {
	_, err := self.admin.CreateFeed(&model.FeedCreationRequest{})
	self.T().Log(err)
	self.Require().Error(err,
		"Creating a feed with an empty feed URL should raise an error")
}

func (self *TestSuite) TestCreateFeedWithInvalidFeedURL(t *testing.T) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL: "invalid_feed_url",
	})
	self.T().Log(err)
	self.Require().Error(err,
		"Creating a feed with an invalid feed URL should raise an error")
}

func (self *TestSuite) TestCreateDisabledFeed(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		Disabled: true,
	})

	feed, err := self.client.Feed(feedID)
	self.Require().NoError(err)
	self.Require().NotNil(feed)
	self.True(feed.Disabled, "The feed should be disabled")
}

func (self *TestSuite) TestCreateFeedWithDisabledHTTPCache(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		IgnoreHTTPCache: true,
	})

	feed, err := self.client.Feed(feedID)
	self.Require().NoError(err)
	self.Require().NotNil(feed)
	self.True(feed.IgnoreHTTPCache, "The feed should ignore the HTTP cache")
}

func (self *TestSuite) TestCreateFeedWithScraperRule(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		ScraperRules: "article",
	})

	feed, err := self.client.Feed(feedID)
	self.Require().NoError(err)
	self.Require().NotNil(feed)
	self.Equal("article", feed.ScraperRules,
		`The feed should have the scraper rules set to "article"`)
}

func (self *TestSuite) TestUpdateFeedEndpoint(t *testing.T) {
	const url = "https://example.org/feed.xml"
	feedID := self.createFeed(t)
	feedModify := model.FeedModificationRequest{
		FeedURL: new(url),
	}

	updatedFeed, err := self.client.UpdateFeed(feedID, &feedModify)
	self.Require().NoError(err)
	self.Require().NotNil(updatedFeed)
	self.Equal(url, updatedFeed.FeedURL, "Invalid feed URL")
}

func (self *TestSuite) TestCannotHaveDuplicateFeedWhenUpdatingFeed(t *testing.T,
) {
	self.createFeed(t)

	feedURL := self.makeFeedURL(t, "/2entries.xml")
	self.T().Log(feedURL)
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		FeedURL: feedURL.String(),
	})

	feedModify := model.FeedModificationRequest{
		FeedURL: new(self.cfg.FeedURL),
	}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	self.T().Log(err)
	self.Require().Error(err, "Duplicated feeds should not be allowed")
}

func (self *TestSuite) TestUpdateFeedWithInvalidCategory(t *testing.T) {
	feedID := self.createFeed(t)

	feedModify := model.FeedModificationRequest{
		CategoryID: new(int64(123456789)),
	}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	self.T().Log(err)
	self.Require().Error(err,
		"Updating a feed with an inexisting category should raise an error")
}

func (self *TestSuite) TestCreateFeedWithInvalidRewriteRules(t *testing.T) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL:      self.cfg.FeedURL,
		RewriteRules: `replace("["|"x")`,
	})
	self.T().Log(err)
	self.Require().Error(err,
		"Creating a feed with a malformed rewrite rule should raise an error")
}

func (self *TestSuite) TestUpdateFeedWithInvalidRewriteRules(t *testing.T) {
	feedID := self.createFeed(t)
	feedModify := model.FeedModificationRequest{
		RewriteRules: new(`replace("["|"x")`),
	}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	self.T().Log(err)
	self.Require().Error(err,
		"Updating a feed with a malformed rewrite rule should raise an error")
}

func (self *TestSuite) TestCreateFeedWithInvalidURLRewriteRules(t *testing.T) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL:         self.cfg.FeedURL,
		UrlRewriteRules: "[",
	})
	self.T().Log(err)
	self.Require().Error(err,
		"Creating a feed with an invalid URL rewrite rule should raise an error")
}

func (self *TestSuite) TestCreateFeedWithInvalidRewriteRuleSelector(t *testing.T,
) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL:      self.cfg.FeedURL,
		RewriteRules: `remove("div:has(> p)")`,
	})
	self.T().Log(err)
	self.Require().Error(err,
		"Creating a feed with an invalid rewrite rule selector should raise an error")
}

func (self *TestSuite) TestUpdateFeedWithInvalidRewriteRuleSelector(t *testing.T,
) {
	feedID := self.createFeed(t)
	feedModify := model.FeedModificationRequest{
		RewriteRules: new(`remove("div:has(> p)")`),
	}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	self.T().Log(err)
	self.Require().Error(err,
		"Updating a feed with an invalid rewrite rule selector should raise an error")
}

func (self *TestSuite) TestCreateFeedWithInvalidScraperRules(t *testing.T) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL:      self.cfg.FeedURL,
		ScraperRules: `div:has(> p)`,
	})
	self.T().Log(err)
	self.Require().Error(err,
		"Creating a feed with invalid scraper rules should raise an error")
}

func (self *TestSuite) TestUpdateFeedWithInvalidScraperRules(t *testing.T) {
	feedID := self.createFeed(t)
	feedModify := model.FeedModificationRequest{
		ScraperRules: new(`div:has(> p)`),
	}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	self.T().Log(err)
	self.Require().Error(err,
		"Updating a feed with invalid scraper rules should raise an error")
}

func (self *TestSuite) TestUpdateFeedWithInvalidURLRewriteRules(t *testing.T) {
	feedID := self.createFeed(t)
	const rules = "["
	feedModify := model.FeedModificationRequest{UrlRewriteRules: new(rules)}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	self.T().Log(err)
	self.Require().Error(err,
		"Updating a feed with an invalid URL rewrite rule should raise an error")
}

func (self *TestSuite) TestUpdateFeedEndpoint_CommentsURLTemplate(t *testing.T,
) {
	tests := []struct {
		name        string
		commentsURL string
		wantErr     bool
	}{
		{
			name:        "absolute",
			commentsURL: "/comments/",
		},
		{
			name:        "templated",
			commentsURL: "{{ .URL }}/comments/",
		},
		{
			name:        "invalid",
			commentsURL: "{{ notexists }}/comments/",
			wantErr:     true,
		},
		{
			name:        "replace",
			commentsURL: `{{ replace .URL "/clanek/" "/diskuze/" }}`,
		},
	}

	feedID := self.createFeed(t)
	for _, tt := range tests {
		self.Run(tt.name, func() {
			r := model.FeedModificationRequest{
				CommentsURLTemplate: new(tt.commentsURL),
			}

			feed, err := self.client.UpdateFeed(feedID, &r)
			if tt.wantErr {
				self.T().Log(err)
				self.Require().Error(err)
				return
			}

			self.Require().NoError(err)
			self.Require().NotNil(feed)
			self.Equal(tt.commentsURL, feed.CommentsURLTemplateString())
		})
	}
}

func (self *TestSuite) TestMarkFeedAsReadEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	self.Require().NoError(self.client.MarkFeedAsRead(feedID))
	self.checkFeedIsRead(t, feedID)
}

func (self *TestSuite) TestFetchCountersEndpoint(t *testing.T) {
	feedID := self.createFeed(t)

	counters, err := self.client.FetchCounters()
	self.Require().NoError(err)
	self.Require().NotNil(counters)

	self.Zero(counters.ReadCounters[feedID], "Invalid read counter")
	self.Positive(counters.UnreadCounters[feedID], "Invalid unread counter")
}

func (self *TestSuite) TestDeleteFeedEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	err := self.client.DeleteFeed(feedID)
	self.Require().NoError(err)
}

func (self *TestSuite) TestRefreshAllFeedsEndpoint(t *testing.T) {
	self.createFeed(t)
	self.Require().NoError(self.client.RefreshAllFeeds())
}

func (self *TestSuite) TestRefreshFeedEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	self.Require().NoError(self.client.RefreshFeed(feedID))
	self.Require().NoError(self.client.ForceRefreshFeed(feedID))
}

func (self *TestSuite) TestRefreshFeedEndpoint_IgnoreHTTPCache(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		IgnoreHTTPCache: true,
	})
	self.Require().NoError(self.client.RefreshFeed(feedID))
}

func (self *TestSuite) TestRefreshFeedEndpoint_flushHistory(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		IgnoreHTTPCache: true,
	})
	self.Require().NoError(self.client.MarkFeedAsRead(feedID))
	self.Require().NoError(self.client.FlushHistory())
	self.Require().NoError(self.client.RefreshFeed(feedID))
}

func (self *TestSuite) TestRefreshFeedEndpoint_markedRead(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		IgnoreHTTPCache: true,
	})
	self.Require().NoError(self.client.MarkFeedAsRead(feedID))
	self.Require().NoError(self.client.RefreshFeed(feedID))
}

func (self *TestSuite) TestRefreshFeedEndpoint_dedup(t *testing.T) {
	self.createFeed(t)

	feedURL := self.makeFeedURL(t, "/empty.xml")
	self.T().Log(feedURL.String())
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		FeedURL:         feedURL.String(),
		IgnoreHTTPCache: true,
	})

	feedURL = self.makeFeedURL(t, "/dups.xml")
	self.T().Log(feedURL.String())
	feedModify := model.FeedModificationRequest{
		FeedURL: new(feedURL.String()),
	}
	updatedFeed, err := self.client.UpdateFeed(feedID, &feedModify)
	self.Require().NoError(err)
	self.Require().NotNil(updatedFeed)
	self.Equal(feedURL.String(), updatedFeed.FeedURL)

	self.Require().NoError(self.client.RefreshFeed(feedID))

	result, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err)
	self.Require().NotNil(result)
	self.Require().NotEmpty(result.Entries)

	entry := result.Entries[0]
	self.Require().NotNil(entry)
	self.Equal(model.EntryStatusRead, entry.Status)
}

func (self *TestSuite) TestGetFeedEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	feed, err := self.client.Feed(feedID)
	self.Require().NoError(err)
	self.Require().NotNil(feed)
	self.Equal(feedID, feed.ID, "Invalid feedID")
	self.Equal(self.cfg.FeedTitle, feed.Title, "Invalid title")

	u, err := feed.ParsedFeedURL()
	self.Require().NoError(err, "Invalid feed URL")
	self.Equal(self.cfg.FeedURL, u.String(), "Invalid feed URL")

	u, err = feed.ParsedSiteURL()
	self.Require().NoError(err, "Invalid site URL")
	self.Equal(self.cfg.WebsiteURL, u.String(), "Invalid site URL")
}

func (self *TestSuite) TestGetFeedIcon(t *testing.T) {
	feedID := self.createFeed(t)
	icon, err := self.client.FeedIcon(feedID)
	self.Require().NoError(err)
	self.Require().NotNil(icon)
	self.NotEmpty(icon.MimeType, "Invalid mime type")
	self.NotEmpty(icon.Data, "Invalid data")

	icon, err = self.client.Icon(icon.ID)
	self.Require().NoError(err)
	self.Require().NotNil(icon)
	self.NotEmpty(icon.MimeType, "Invalid mime type")
	self.NotEmpty(icon.Data, "Invalid data")
}

func (self *TestSuite) TestGetFeedIconWithInexistingFeedID(t *testing.T) {
	_, err := self.admin.FeedIcon(123456789)
	self.Require().Error(err, "Fetching the icon of an inexisting feed should raise an error")
}

func (self *TestSuite) TestGetIconWithInexistingIconID(t *testing.T) {
	_, err := self.client.Icon(123456789)
	self.Require().ErrorIs(err, client.ErrNotFound,
		"Fetching an inexisting icon should return a 'not found' error")
}

func (self *TestSuite) TestGetIconByIconIDFromAnotherUser(t *testing.T) {
	feedID := self.createFeed(t)

	icon, err := self.client.FeedIcon(feedID)
	self.Require().NoError(err)
	self.Require().NotNil(icon)

	// The owner can fetch its own icon by icon ID.
	_, err = self.client.Icon(icon.ID)
	self.Require().NoError(err, "The owner should be able to fetch its own icon")

	// Another user without access to that feed must not be able to fetch the
	// icon.
	user, err := self.admin.CreateUser(self.cfg.RandomUsername(),
		self.cfg.RegularPassword, false)
	self.Require().NoError(err)
	self.Require().NotNil(user)
	self.T().Cleanup(func() {
		self.Require().NoError(self.admin.DeleteUser(user.ID))
	})

	otherClient := client.NewClient(self.cfg.BaseURL, user.Username,
		self.cfg.RegularPassword)
	self.Require().NotNil(otherClient)

	_, err = otherClient.Icon(icon.ID)
	self.Require().ErrorIs(err, client.ErrNotFound,
		"Fetching an icon owned by another user should return a 'not found' error")
}

func (self *TestSuite) TestGetFeedsEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	feeds, err := self.client.Feeds()
	self.Require().NoError(err)
	self.Len(feeds, 1, "Invalid number of feeds")
	self.Equal(feedID, feeds[0].ID, "Invalid feedID")
	self.Equal(self.cfg.FeedURL, feeds[0].FeedURL, "Invalid feed URL")
}

func (self *TestSuite) TestGetCategoryFeedsEndpoint(t *testing.T) {
	category := self.createCategory(t)
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		CategoryID: category.ID,
	})

	feeds, err := self.client.CategoryFeeds(category.ID)
	self.Require().NoError(err)
	self.Require().Len(feeds, 1, "Invalid number of feeds")
	self.Equal(feedID, feeds[0].ID, "Invalid feedID")
	self.Equal(self.cfg.FeedURL, feeds[0].FeedURL, "Invalid feed URL")
}

func (self *TestSuite) TestExportEndpoint(t *testing.T) {
	self.createFeed(t)
	exportedData, err := self.client.Export()
	self.Require().NoError(err)
	self.NotEmpty(exportedData, "Invalid exported data")
	self.True(strings.HasPrefix(string(exportedData), "<?xml"),
		"Invalid OPML export")
}

func (self *TestSuite) TestImportEndpoint(t *testing.T) {
	data := `<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
  <body>
    <outline text="Test Category">
      <outline title="Test" text="Test" xmlUrl="` + self.cfg.FeedURL + `" htmlUrl="` + self.cfg.WebsiteURL + `"></outline>
    </outline>
  </body>
</opml>`

	bytesReader := bytes.NewReader([]byte(data))
	self.Require().NoError(self.client.Import(io.NopCloser(bytesReader)))
}

func (self *TestSuite) TestDiscoverSubscriptionsEndpoint(t *testing.T) {
	subscriptions, err := self.admin.Discover(self.cfg.WebsiteURL)
	self.Require().NoError(err)
	self.Require().NotEmpty(subscriptions, "Invalid number of subscriptions")
	self.Equal(self.cfg.SubscriptionTitle, subscriptions[0].Title,
		"Invalid title")
	self.Equal(self.cfg.FeedURL, subscriptions[0].URL, "Invalid URL")
}

func (self *TestSuite) TestDiscoverSubscriptionsWithInvalidURL(t *testing.T) {
	_, err := self.admin.Discover("invalid_url")
	self.T().Log(err)
	self.Require().Error(err,
		"Discovering subscriptions with an invalid URL should raise an error")
}

func (self *TestSuite) TestDiscoverSubscriptionsWithNoSubscription(t *testing.T,
) {
	_, err := self.admin.Discover(self.cfg.BaseURL)
	self.T().Log(err)
	self.Require().ErrorIs(err, client.ErrNotFound,
		"Discovering subscriptions with no subscription should raise a 404 error")
}

func (self *TestSuite) TestGetAllFeedEntriesEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	results, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err)
	self.Require().NotNil(results)
	self.T().Log("Got entries:", len(results.Entries))
	self.Require().NotEmpty(results.Entries, "Invalid number of entries")
	self.NotZero(results.Total, "Invalid total")
	self.Equal(feedID, results.Entries[0].Feed.ID, "Invalid feedID")
	self.Equal(self.cfg.FeedURL, results.Entries[0].Feed.FeedURL,
		"Invalid feed URL")
	self.NotEmpty(results.Entries[0].Title, "Invalid title")
}

func (self *TestSuite) TestGetAllCategoryEntriesEndpoint(t *testing.T) {
	category := self.createCategory(t)
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		CategoryID: category.ID,
	})

	results, err := self.client.CategoryEntries(category.ID, nil)
	self.Require().NoError(err)
	self.Require().NotNil(results)
	self.T().Log("Got entries:", len(results.Entries))
	self.Require().NotEmpty(results.Entries, "Invalid number of entries")
	self.NotZero(results.Total, "Invalid total")
	self.Equal(feedID, results.Entries[0].Feed.ID, "Invalid feedID")
	self.Equal(self.cfg.FeedURL, results.Entries[0].Feed.FeedURL,
		"Invalid feed URL")
	self.NotEmpty(results.Entries[0].Title, "Invalid title")
}

func (self *TestSuite) TestGetAllEntriesEndpointWithFilter(t *testing.T) {
	feedID := self.createFeed(t)

	result, err := self.client.Entries(&client.Filter{FeedID: feedID})
	self.Require().NoError(err)
	self.Require().NotNil(result)
	self.T().Log("Got entries:", len(result.Entries))
	self.Require().NotEmpty(result.Entries, "Invalid number of entries")
	self.NotZero(result.Total, "Invalid total")
	self.Equal(feedID, result.Entries[0].Feed.ID, "Invalid feedID")
	self.Equal(self.cfg.FeedURL, result.Entries[0].Feed.FeedURL,
		"Invalid feed URL")
	self.NotEmpty(result.Entries[0].Title, "Invalid title")

	emptyPage, err := self.client.Entries(&client.Filter{
		FeedID: feedID,
		Limit:  1,
		Offset: result.Total,
	})
	self.Require().NoError(err)
	self.Require().NotNil(emptyPage)

	self.Empty(emptyPage.Entries, "Expected no entries beyond the final page")
	self.Equal(result.Total, emptyPage.Total,
		"unexpected total beyond the final page")

	recent, err := self.client.Entries(&client.Filter{
		Order:     "published_at",
		Direction: "desc",
	})
	self.Require().NoError(err)
	self.Require().NotNil(recent)
	self.T().Log("Got entries:", len(recent.Entries))
	self.Require().NotEmpty(recent.Entries, "Invalid number of entries")
	self.NotZero(recent.Total, "Invalid total")
	self.NotEqual(result.Entries[0].Title, recent.Entries[0].Title,
		"Invalid order, got the same title")

	searched, err := self.client.Entries(&client.Filter{Search: "2.2.2"})
	self.Require().NoError(err)
	self.Require().NotNil(searched)
	self.Equal(1, searched.Total, "Invalid total")

	_, err = self.client.Entries(&client.Filter{Status: "invalid"})
	self.T().Log(err)
	self.Require().Error(err, "Using invalid status should raise an error")

	_, err = self.client.Entries(&client.Filter{Direction: "invalid"})
	self.T().Log(err)
	self.Require().Error(err, "Using invalid direction should raise an error")

	_, err = self.client.Entries(&client.Filter{Order: "invalid"})
	self.T().Log(err)
	self.Require().Error(err, "Using invalid order should raise an error")
}

func (self *TestSuite) TestGetGlobalEntriesEndpoint(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		HideGlobally: true,
	})

	feedIDEntry, err := self.client.Feed(feedID)
	self.Require().NoError(err)
	self.Require().NotNil(feedIDEntry)
	self.True(feedIDEntry.HideGlobally,
		"Expected feed to have globally_hidden set to true")

	/* Not filtering on GloballyVisible should return all entries */
	feedEntries, err := self.client.Entries(&client.Filter{FeedID: feedID})
	self.Require().NoError(err)
	self.Require().NotNil(feedEntries)
	self.NotEmpty(feedEntries.Entries,
		"Expected entries but response contained none")

	/* Feed is hidden globally, so this should be empty */
	globallyVisibleEntries, err := self.client.Entries(
		&client.Filter{GloballyVisible: true})
	self.Require().NoError(err)
	self.Require().NotNil(globallyVisibleEntries)
	self.Empty(globallyVisibleEntries.Entries, "Expected no entries")
}

func (self *TestSuite) TestCannotGetRemovedEntries(t *testing.T) {
	feedID := self.createFeed(t)
	feedEntries, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(feedEntries)
	self.Require().NotZero(feedEntries.Total)

	self.Require().NoError(self.client.UpdateEntries(
		[]int64{feedEntries.Entries[0].ID}, model.EntryStatusRemoved))

	_, err = self.client.Entry(feedEntries.Entries[0].ID)
	self.Require().ErrorIs(err, client.ErrNotFound)

	_, err = self.client.FeedEntry(feedID, feedEntries.Entries[0].ID)
	self.Require().ErrorIs(err, client.ErrNotFound)

	_, err = self.client.CategoryEntry(feedEntries.Entries[0].Feed.Category.ID,
		feedEntries.Entries[0].ID)
	self.Require().ErrorIs(err, client.ErrNotFound)

	updatedFeedEntries, err := self.client.Entries(&client.Filter{FeedID: feedID})
	self.Require().NoError(err)
	self.Equal(feedEntries.Total-1, updatedFeedEntries.Total)
}

func (self *TestSuite) TestUpdateEnclosureEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	result, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(result)

	var entry *model.Entry
	var enclosure *model.Enclosure
	at := 1
	for _, entry = range result.Entries {
		if len(entry.Enclosures()) > at {
			enclosure = &entry.Enclosures()[at]
			break
		}
	}
	self.Require().NotNil(entry, "missing enclosure in feed")

	enclosure.MediaProgression = 20
	update := model.EnclosureUpdateRequest{
		MediaProgression: enclosure.MediaProgression,
	}
	err = self.client.UpdateEnclosure(entry.ID, int64(at), &update)
	self.Require().NoError(err)

	entry2, err := self.client.Entry(entry.ID)
	self.Require().NoError(err)
	self.Require().NotNil(entry2)
	self.Equal(entry.Enclosures(), entry2.Enclosures(),
		"Failed to update media_progression")

	err = self.client.UpdateEnclosure(entry.ID, int64(len(entry.Enclosures())),
		&update)
	self.T().Log(err)
	self.Require().Error(err)
}

func (self *TestSuite) TestGetEnclosureEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	result, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(result)

	var entry *model.Entry
	var expectedEnclosure *model.Enclosure
	for _, entry = range result.Entries {
		if len(entry.Enclosures()) != 0 {
			expectedEnclosure = &entry.Enclosures()[0]
			break
		}
	}
	self.Require().NotNil(entry, "missing enclosure in feed")

	entry2, err := self.client.Entry(entry.ID)
	self.Require().NoError(err)
	self.Require().NotNil(entry2)
	self.Require().NotEmpty(entry2.Enclosures())
	self.Equal(expectedEnclosure, &entry2.Enclosures()[0])
}

func (self *TestSuite) TestGetEntryEndpoints(t *testing.T) {
	feedID := self.createFeed(t)
	result, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(result)
	self.Require().NotEmpty(result.Entries)

	entry, err := self.client.FeedEntry(feedID, result.Entries[0].ID)
	self.Require().NoError(err)
	self.Require().NotNil(entry)
	self.Equal(result.Entries[0].ID, entry.ID, "Invalid entryID")
	self.Equal(feedID, entry.FeedID, "Invalid feedID")
	self.Equal(self.cfg.FeedURL, entry.Feed.FeedURL, "Invalid feed URL")

	entry, err = self.client.Entry(result.Entries[0].ID)
	self.Require().NoError(err)
	self.Require().NotNil(entry)
	self.Equal(result.Entries[0].ID, entry.ID, "Invalid entryID")

	entry, err = self.client.CategoryEntry(
		result.Entries[0].Feed.Category.ID, result.Entries[0].ID)
	self.Require().NoError(err)
	self.Require().NotNil(entry)
	self.Equal(result.Entries[0].ID, entry.ID, "Invalid entryID")
}

func (self *TestSuite) TestGetEntryIDsEndpoint(t *testing.T) {
	// A new user should have no entries at all.
	result, err := self.client.EntryIDs(nil)
	self.Require().NoError(err)
	self.Require().NotNil(result)

	self.Empty(result.EntryIDs, "Expected no entry IDs for a new user")
	self.Zero(result.Total, "Expected total to be 0 for a new user")

	// Subscribe to a feed so there are entries.
	feedID := self.createFeed(t)
	allEntries, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err)
	self.Require().NotNil(allEntries)
	self.NotEmpty(allEntries.Entries, "Expected feed to have entries")

	// Without filters, all entries should be returned.
	result, err = self.client.EntryIDs(nil)
	self.Require().NoError(err)
	self.Require().NotNil(result)
	self.Len(result.EntryIDs, len(allEntries.Entries))
	self.Equal(allEntries.Total, result.Total)

	// Filter by status=unread: all entries should be unread initially.
	unreadResult, err := self.client.EntryIDs(&client.EntryIDsFilter{
		Status: model.EntryStatusUnread,
	})
	self.Require().NoError(err)
	self.Require().NotNil(unreadResult)
	self.Len(unreadResult.EntryIDs, len(allEntries.Entries))

	// Mark one entry as read and verify status filter results update.
	firstEntryID := allEntries.Entries[0].ID
	self.Require().NoError(
		self.client.UpdateEntries([]int64{firstEntryID}, model.EntryStatusRead))

	unreadResult, err = self.client.EntryIDs(&client.EntryIDsFilter{
		Status: model.EntryStatusUnread,
	})
	self.Require().NoError(err)
	self.Require().NotNil(unreadResult)
	self.Len(unreadResult.EntryIDs, len(allEntries.Entries)-1)
	self.Equal(allEntries.Total-1, unreadResult.Total)
	self.Equal(int(-1), slices.Index(unreadResult.EntryIDs, firstEntryID),
		"Entry ID %d should not appear in unread IDs after being marked as read",
		firstEntryID)

	readResult, err := self.client.EntryIDs(&client.EntryIDsFilter{
		Status: model.EntryStatusRead,
	})
	self.Require().NoError(err)
	self.Require().NotNil(readResult)
	self.Len(readResult.EntryIDs, 1)
	self.Equal(firstEntryID, readResult.EntryIDs[0],
		"Expected only entry %d in read results", firstEntryID)

	if allEntries.Total > 2 {
		pagedResult, err := self.client.EntryIDs(&client.EntryIDsFilter{
			Status: model.EntryStatusUnread,
			Limit:  1,
		})

		self.Require().NoError(err)
		self.Require().NotNil(pagedResult)
		self.Len(pagedResult.EntryIDs, 1, "Expected 1 entry ID with limit=1")
		self.Equal(allEntries.Total-1, pagedResult.Total)

		// offset=1 should skip the first entry.
		offsetResult, err := self.client.EntryIDs(&client.EntryIDsFilter{
			Status: model.EntryStatusUnread,
			Limit:  1,
			Offset: 1,
		})

		self.Require().NoError(err)
		self.Require().NotNil(offsetResult)
		self.Len(offsetResult.EntryIDs, 1,
			"Expected 1 entry ID with limit=1 offset=1")
		self.NotEqual(pagedResult.EntryIDs[0], offsetResult.EntryIDs[0],
			"Entry at offset=1 should differ from offset=0")
	}

	// Filter by starred=true: initially no starred entries.
	starredResult, err := self.client.EntryIDs(&client.EntryIDsFilter{
		Starred: new(true),
	})

	self.Require().NoError(err)
	self.Require().NotNil(starredResult)
	self.Empty(starredResult.EntryIDs,
		"Expected no starred entry IDs for a new user")

	// Star the first entry and verify it appears in starred results.
	self.Require().NoError(self.client.ToggleBookmark(firstEntryID))

	starredResult, err = self.client.EntryIDs(&client.EntryIDsFilter{
		Starred: new(true),
	})

	self.Require().NoError(err)
	self.Require().NotNil(starredResult)
	self.Len(starredResult.EntryIDs, 1, "Expected 1 starred entry ID")
	self.Equal(1, starredResult.Total)
	self.Equal(firstEntryID, starredResult.EntryIDs[0],
		"Expected starred entry ID %d", firstEntryID)

	// The read starred entry should appear when filtering by starred=true (read
	// status does not affect it).
	starredResult, err = self.client.EntryIDs(&client.EntryIDsFilter{
		Starred: new(true),
	})

	self.Require().NoError(err)
	self.Require().NotNil(starredResult)
	self.Len(starredResult.EntryIDs, 1,
		"Expected starred entry ID to persist after marking as read")

	// starred=false should exclude the starred entry.
	notStarredResult, err := self.client.EntryIDs(&client.EntryIDsFilter{
		Starred: new(false),
	})

	self.Require().NoError(err)
	self.Require().NotNil(notStarredResult)
	self.Equal(-1, slices.Index(notStarredResult.EntryIDs, firstEntryID),
		"Starred entry %d should not appear in starred=false results",
		firstEntryID)

	// Pagination with offset past the single starred result should return 0
	// entries but total 1.
	pagedStarredResult, err := self.client.EntryIDs(&client.EntryIDsFilter{
		Starred: new(true),
		Limit:   0,
		Offset:  1,
	})

	self.Require().NoError(err)
	self.Require().NotNil(pagedStarredResult)
	self.Empty(pagedStarredResult.EntryIDs,
		"Expected 0 entry IDs with offset=1 past the only result")
	self.Equal(1, pagedStarredResult.Total,
		"Expected total 1 with offset past results")

	// Unstarring the entry should remove it from starred=true results.
	self.Require().NoError(self.client.ToggleBookmark(firstEntryID))

	starredResult, err = self.client.EntryIDs(&client.EntryIDsFilter{
		Starred: new(true),
	})

	self.Require().NoError(err)
	self.Require().NotNil(starredResult)
	self.Empty(starredResult.EntryIDs,
		"Expected no starred entry IDs after unstarring")
	self.Zero(starredResult.Total, "Expected total 0 after unstarring")

	_, err = self.client.EntryIDs(&client.EntryIDsFilter{Status: "maybe"})
	self.T().Log(err)
	self.Require().Error(err, "Expected error for invalid status parameter")
}

func (self *TestSuite) TestUpdateEntryStatusEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	result, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(result)
	self.Require().NotEmpty(result.Entries)

	err = self.client.UpdateEntries([]int64{result.Entries[0].ID},
		model.EntryStatusRead)
	self.Require().NoError(err)

	entry, err := self.client.Entry(result.Entries[0].ID)
	self.Require().NoError(err)
	self.Require().NotNil(entry)
	self.Equal(model.EntryStatusRead, entry.Status, "Invalid status")
}

func (self *TestSuite) TestUpdateEntriesStarredEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	result, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(result)
	self.Require().NotEmpty(result.Entries)

	entryID := result.Entries[0].ID
	// Star the entry without changing its status.
	self.Require().NoError(
		self.client.UpdateEntriesStarred([]int64{entryID}, true))

	entry, err := self.client.Entry(entryID)
	self.Require().NoError(err)
	self.True(entry.Starred, "Expected entry to be starred")
	self.Equal(model.EntryStatusUnread, entry.Status,
		"Expected status to remain unread")

	// Unstar the entry.
	self.Require().NoError(
		self.client.UpdateEntriesStarred([]int64{entryID}, false))

	entry, err = self.client.Entry(entryID)
	self.Require().NoError(err)
	self.False(entry.Starred, "Expected entry to no longer be starred")
}

func (self *TestSuite) TestUpdateEntryEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	result, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(result)
	self.Require().NotEmpty(result.Entries)

	entryUpdate := model.EntryUpdateRequest{
		Title:   new("New title"),
		Content: new("New content"),
	}

	updatedEntry, err := self.client.UpdateEntry(
		result.Entries[0].ID, &entryUpdate)
	self.Require().NoError(err)
	self.Require().NotNil(updatedEntry)
	self.Equal("New title", updatedEntry.Title, "Invalid title")
	self.Equal("New content", updatedEntry.Content, "Invalid content")

	entry, err := self.client.Entry(result.Entries[0].ID)
	self.Require().NoError(err)
	self.Require().NotNil(entry)
	self.Equal("New title", entry.Title, "Invalid title")
	self.Equal("New content", entry.Content, "Invalid content")
}

func (self *TestSuite) TestToggleBookmarkEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	result, err := self.client.FeedEntries(feedID, &client.Filter{Limit: 1})
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(result)
	self.Require().NotEmpty(result.Entries)

	self.Require().NoError(self.client.ToggleBookmark(result.Entries[0].ID))

	entry, err := self.client.Entry(result.Entries[0].ID)
	self.Require().NoError(err)
	self.Require().NotNil(entry)
	self.True(entry.Starred, "The entry should be bookmarked")
}

func (self *TestSuite) TestSaveEntryEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	result, err := self.client.FeedEntries(feedID, &client.Filter{Limit: 1})
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(result)
	self.Require().NotEmpty(result.Entries)

	self.Require().ErrorIs(
		self.client.SaveEntry(result.Entries[0].ID), client.ErrBadRequest,
		"Saving an entry should raise a bad request error because no integration is configured")
}

func (self *TestSuite) TestFetchIntegrationsStatusEndpoint(t *testing.T) {
	hasIntegrations, err := self.client.IntegrationsStatus()
	self.Require().NoError(err, "Failed to fetch integrations status")
	self.False(hasIntegrations,
		"New user should not have integrations configured")
}

func (self *TestSuite) TestFetchContentEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	result, err := self.client.FeedEntries(feedID, &client.Filter{Limit: 1})
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(result)
	self.Require().NotEmpty(result.Entries)

	content, err := self.client.FetchEntryOriginalContent(result.Entries[0].ID)
	self.Require().NoError(err)
	self.NotEmpty(content, "Invalid content")
}

func (self *TestSuite) TestFlushHistoryEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	result, err := self.client.FeedEntries(feedID, &client.Filter{Limit: 3})
	self.Require().NoError(err, "Failed to get entries")
	self.Require().NotNil(result)
	self.Require().NotEmpty(result.Entries)

	err = self.client.UpdateEntries(
		[]int64{result.Entries[0].ID, result.Entries[1].ID},
		model.EntryStatusRead)
	self.Require().NoError(err)

	self.Require().NoError(self.client.FlushHistory())

	readEntries, err := self.client.Entries(
		&client.Filter{Status: model.EntryStatusRead})
	self.Require().NoError(err)
	self.Require().NotNil(readEntries)
	self.Zero(readEntries.Total, "Invalid total")
}

func (self *TestSuite) TestImportEntries(t *testing.T) {
	feedURL := self.makeFeedURL(t, "/empty.xml")
	self.createFeedWith(t, model.FeedCreationRequest{
		FeedURL: feedURL.String(),
	})

	entry := model.ExternalEntry{
		URL:     "https://example.org/imported-entry",
		Title:   "Imported Entry",
		Content: "Hello world",
		Status:  model.EntryStatusUnread,
	}

	importReq := model.ImportEntries{
		FeedURL: feedURL.String(),
		Entries: []*model.ExternalEntry{&entry},
	}

	res, err := self.client.ImportEntries(self.T().Context(), &importReq)
	self.Require().NoError(err)
	self.Require().NotNil(res)
	self.Equal(1, res.Total)
	self.Len(res.Entries, 1)

	firstID := res.Entries[0].ID
	self.NotZero(firstID)
	self.Equal(model.EntryStatusUnread, res.Entries[0].Status)
	self.False(res.Entries[0].Starred)

	entry.Status = model.EntryStatusRead
	res, err = self.client.ImportEntries(self.T().Context(), &importReq)
	self.Require().NoError(err)
	self.Require().NotNil(res)
	self.Equal(1, res.Total)
	self.Len(res.Entries, 1)
	self.Equal(firstID, res.Entries[0].ID)
	self.Equal(model.EntryStatusRead, res.Entries[0].Status)
	self.False(res.Entries[0].Starred)

	entry.Starred = true
	res, err = self.client.ImportEntries(self.T().Context(), &importReq)
	self.Require().NoError(err)
	self.Require().NotNil(res)
	self.Equal(1, res.Total)
	self.Len(res.Entries, 1)
	self.Equal(firstID, res.Entries[0].ID)
	self.Equal(model.EntryStatusRead, res.Entries[0].Status)
	self.True(res.Entries[0].Starred)
}

func (self *TestSuite) TestRefreshRemovedEntry(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		IgnoreHTTPCache: true,
	})
	entries, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err)
	self.Require().NotNil(entries)
	self.Require().NotEmpty(entries.Entries)

	entry := entries.Entries[0]
	self.T().Log(entry.Title)
	self.T().Log(entry.Hash)
	self.Require().NoError(self.client.UpdateEntries(
		[]int64{entry.ID}, model.EntryStatusRemoved))

	_, err = self.client.Entry(entry.ID)
	self.T().Log(err)
	self.Require().ErrorIs(err, client.ErrNotFound)

	feedURL := self.makeFeedURL(t, "/updated_entry.xml")
	self.T().Log(feedURL)
	_, err = self.client.UpdateFeed(feedID, &model.FeedModificationRequest{
		FeedURL: new(feedURL.String()),
	})
	self.Require().NoError(err)

	self.Require().NoError(self.client.RefreshFeed(feedID))
	entry2, err := self.client.Entry(entry.ID)
	self.Require().NoError(err)
	self.T().Log(entry2.Title)
	self.Equal(entry.Hash, entry2.Hash)
	self.Equal(model.EntryStatusUnread, entry2.Status)
}

func (self *TestSuite) TestUpdateFeed_blockAuthors(t *testing.T) {
	feedID := self.createFeed(t)
	feedModify := model.FeedModificationRequest{
		BlockAuthors: model.OptionalSlice(
			[]string{"Team AA", "Promoted", "Team AA"}),
	}
	expected := []string{"Promoted", "Team AA"}

	updatedFeed, err := self.client.UpdateFeed(feedID, &feedModify)
	self.Require().NoError(err)
	self.Require().NotNil(updatedFeed)
	self.Equal(expected, updatedFeed.BlockAuthors())

	feedModify.BlockAuthors = nil
	updatedFeed, err = self.client.UpdateFeed(feedID, &feedModify)
	self.Require().NoError(err)
	self.Require().NotNil(updatedFeed)
	self.Equal(expected, updatedFeed.BlockAuthors())

	feedModify.BlockAuthors = model.OptionalSlice([]string{})
	updatedFeed, err = self.client.UpdateFeed(feedID, &feedModify)
	self.Require().NoError(err)
	self.Require().NotNil(updatedFeed)
	self.Nil(updatedFeed.BlockAuthors())
}

func (self *TestSuite) TestBlockAuthors(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		BlockAuthors: []string{"Frédéric Guillot"},
	})
	entries, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err)
	self.Require().NotNil(entries)
	self.Require().Empty(entries.Entries)
}

func (self *TestSuite) TestMarkReadBlockedAuthors(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		BlockAuthors:  []string{"Frédéric Guillot"},
		BlockMarkRead: true,
	})

	entries, err := self.client.FeedEntries(feedID, nil)
	self.Require().NoError(err)
	self.Require().NotNil(entries)

	self.NotEmpty(entries.Entries)
	self.False(slices.ContainsFunc(entries.Entries,
		func(e *model.Entry) bool { return e.Status != model.EntryStatusRead }))
}
