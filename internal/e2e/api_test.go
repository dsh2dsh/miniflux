//go:build e2e

package e2e

import (
	"bytes"
	"io"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"miniflux.app/v2/internal/api"
	"miniflux.app/v2/internal/client"
	"miniflux.app/v2/internal/model"
)

func (self *TestSuite) TestVersionEndpoint(t *testing.T) {
	version := R(t).NoError2(self.admin.Version())
	require.NotEmpty(t, version.Version, "Version should not be empty")
	require.NotEmpty(t, version.Commit, "Commit should not be empty")
	require.NotEmpty(t, version.OS, "OS should not be empty")
}

func (self *TestSuite) TestInvalidCredentials(t *testing.T) {
	api := client.NewClient(self.cfg.BaseURL, "invalid")
	require.NotNil(t, api)

	_, err := api.Users()
	require.ErrorIs(t, err, client.ErrNotAuthorized,
		`A "Not Authorized" error should be raised`)
}

func (self *TestSuite) TestGetMeEndpoint(t *testing.T) {
	user := R(t).NoError2(self.admin.Me())
	assert.Equal(t, self.cfg.AdminUsername, user.Username)
}

func (self *TestSuite) TestGetUsersEndpointAsAdmin(t *testing.T) {
	users := R(t).NoError2(self.admin.Users())

	require.NotEmpty(t, users, "Users should not be empty")
	i := slices.IndexFunc(users, func(u *model.User) bool {
		return u.Username == self.cfg.AdminUsername
	})
	require.NotEqual(t, -1, i, "The admin user is missing from the list of users")
	admin := users[i]

	assert.NotEmpty(t, admin.ID, "Invalid userID")
	assert.Empty(t, admin.Password, "Invalid password")
	assert.Equal(t, "en_US", admin.Language, "Invalid language")
	assert.Equal(t, "system_sans_serif", admin.Theme, "Invalid theme")
	assert.Equal(t, "UTC", admin.Timezone, "Invalid timezone")
	assert.True(t, admin.IsAdmin, "Invalid role")
	assert.Equal(t, 100, admin.EntriesPerPage, "Invalid entries per page")
	assert.Equal(t, "standalone", admin.DisplayMode, "Invalid web app display mode")
	assert.Equal(t, "tap", admin.GestureNav, "Invalid gesture navigation")
	assert.Equal(t, 265, admin.DefaultReadingSpeed, "Invalid default reading speed")
	assert.Equal(t, 500, admin.CJKReadingSpeed, "Invalid cjk reading speed")
}

func (self *TestSuite) TestGetUsersEndpointAsRegularUser(t *testing.T) {
	_, err := self.client.Users()
	require.Error(t, err,
		"Regular users should not have access to the users endpoint")
}

func (self *TestSuite) TestCreateUserEndpointAsAdmin(t *testing.T) {
	assert.Empty(t, self.user.Password, "Invalid password")
	assert.Equal(t, "en_US", self.user.Language, "Invalid language")
	assert.Equal(t, "system_sans_serif", self.user.Theme, "Invalid theme")
	assert.Equal(t, "UTC", self.user.Timezone, "Invalid timezone")
	assert.False(t, self.user.IsAdmin, "Invalid role")
	assert.Equal(t, 100, self.user.EntriesPerPage, "Invalid entries per page")
	assert.Equal(t, "standalone", self.user.DisplayMode,
		"Invalid web app display mode")
	assert.Equal(t, "tap", self.user.GestureNav, "Invalid gesture navigation")
	assert.Equal(t, 265, self.user.DefaultReadingSpeed,
		"Invalid default reading speed")
	assert.Equal(t, 500, self.user.CJKReadingSpeed, "Invalid cjk reading speed")
}

func (self *TestSuite) TestCreateUserEndpointAsRegularUser(t *testing.T) {
	_, err := self.client.CreateUser(self.cfg.RandomUsername(),
		self.cfg.RegularPassword, false)
	require.Error(t, err,
		"Regular users should not have access to the create user endpoint")
}

func (self *TestSuite) TestCreateUserAPIKey_regularUser(t *testing.T) {
	_, err := self.client.CreateUserAPIKey(self.withTimeout(t),
		int64(math.MaxInt64), "")
	t.Log(err)
	require.Error(t, err,
		"Regular users should not be able to create another users api key")
}

func (self *TestSuite) TestCannotCreateDuplicateUser(t *testing.T) {
	_, err := self.admin.CreateUser(self.cfg.AdminUsername,
		self.cfg.AdminPassword, true)
	require.Error(t, err, "Duplicated users should not be allowed")
}

func (self *TestSuite) TestRemoveUserEndpointAsAdmin(t *testing.T) {
	user := R(t).NoError2(self.admin.CreateUser(
		self.cfg.RandomUsername(),
		self.cfg.RegularPassword, false))
	require.NoError(t, self.admin.DeleteUser(user.ID))

	_, err := self.admin.UserByID(user.ID)
	require.ErrorIs(t, err, client.ErrNotFound)
}

func (self *TestSuite) TestRemoveUserEndpointAsRegularUser(t *testing.T) {
	err := self.client.DeleteUser(self.user.ID)
	require.Error(t, err,
		"Regular users should not have access to the remove user endpoint")
}

func (self *TestSuite) TestGetUserByIDEndpointAsAdmin(t *testing.T) {
	user := R(t).NoError2(self.admin.Me())
	userByID := R(t).NoError2(self.admin.UserByID(user.ID))

	assert.Equal(t, user.ID, userByID.ID, "Invalid userID")
	assert.Equal(t, user.Username, userByID.Username, "Invalid username")
	assert.Empty(t, userByID.Password, "The password field must be empty")
	assert.Equal(t, user.Language, userByID.Language, "Invalid language")
	assert.Equal(t, user.Theme, userByID.Theme, "Invalid theme")
	assert.Equal(t, user.Timezone, userByID.Timezone, "Invalid timezone")
	assert.Equal(t, user.IsAdmin, userByID.IsAdmin, "Invalid role")
	assert.Equal(t, user.EntriesPerPage, userByID.EntriesPerPage,
		"Invalid entries per page")
	assert.Equal(t, user.DisplayMode, userByID.DisplayMode,
		"Invalid web app display mode")
	assert.Equal(t, user.GestureNav, userByID.GestureNav,
		"Invalid gesture navigation")
	assert.Equal(t, user.DefaultReadingSpeed, userByID.DefaultReadingSpeed,
		"Invalid default reading speed")
	assert.Equal(t, user.CJKReadingSpeed, userByID.CJKReadingSpeed,
		"Invalid cjk reading speed")
	assert.Equal(t, user.EntryDirection, userByID.EntryDirection,
		"Invalid entry direction")
	assert.Equal(t, user.EntryOrder, userByID.EntryOrder, "Invalid entry order")
}

func (self *TestSuite) TestGetUserByIDEndpointAsRegularUser(t *testing.T) {
	_, err := self.client.UserByID(self.user.ID)
	require.Error(t, err,
		"Regular users should not have access to the user by ID endpoint")
}

func (self *TestSuite) TestGetUserByUsernameEndpointAsAdmin(t *testing.T) {
	user := R(t).NoError2(self.admin.Me())
	userByUsername := R(t).NoError2(self.admin.UserByUsername(user.Username))

	assert.Equal(t, user.ID, userByUsername.ID, "Invalid userID")
	assert.Equal(t, user.Username, userByUsername.Username, "Invalid username")
	assert.Empty(t, userByUsername.Password, "The password field must be empty")
	assert.Equal(t, user.Language, userByUsername.Language, "Invalid language")
	assert.Equal(t, user.Theme, userByUsername.Theme, "Invalid theme")
	assert.Equal(t, user.Timezone, userByUsername.Timezone, "Invalid timezone")
	assert.Equal(t, user.IsAdmin, userByUsername.IsAdmin, "Invalid role")
	assert.Equal(t, user.EntriesPerPage, userByUsername.EntriesPerPage,
		"Invalid entries per page")
	assert.Equal(t, user.DisplayMode, userByUsername.DisplayMode, "Invalid web app display mode")
	assert.Equal(t, user.GestureNav, userByUsername.GestureNav,
		"Invalid gesture navigation")
	assert.Equal(t, user.DefaultReadingSpeed, userByUsername.DefaultReadingSpeed,
		"Invalid default reading speed")
	assert.Equal(t, user.CJKReadingSpeed, userByUsername.CJKReadingSpeed,
		"Invalid cjk reading speed")
	assert.Equal(t, user.EntryDirection, userByUsername.EntryDirection,
		"Invalid entry direction")
}

func (self *TestSuite) TestGetUserByUsernameEndpointAsRegularUser(t *testing.T) {
	_, err := self.client.UserByUsername(self.user.Username)
	require.Error(t, err,
		"Regular users should not have access to the user by username endpoint")
}

func (self *TestSuite) TestUpdateUserEndpoint(t *testing.T) {
	const js = `alert('Hello, World!');`

	tests := []struct {
		name    string
		req     model.UserModificationRequest
		wantErr bool
		assert  func(t *testing.T, user *model.User)
	}{
		{
			name: "default theme",
			req: model.UserModificationRequest{
				Theme: new("dark_serif"),
			},
			assert: func(t *testing.T, user *model.User) {
				assert.Equal(t, "dark_serif", user.Theme, "Invalid theme")
			},
		},
		{
			name: "external fonts",
			req: model.UserModificationRequest{
				ExternalFontHosts: new("  fonts.example.org  "),
			},
			assert: func(t *testing.T, user *model.User) {
				assert.Equal(t, "fonts.example.org", user.ExternalFontHosts,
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
			assert: func(t *testing.T, user *model.User) {
				assert.Equal(t, js, user.CustomJS, "Invalid custom JS")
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
			assert: func(t *testing.T, user *model.User) {
				assert.True(t, user.Extra.AlwaysOpenExternalLinks)
			},
		},
		{
			name: "disable google reader",
			req: model.UserModificationRequest{
				GoogleReaderPassword: new(""),
			},
			assert: func(t *testing.T, user *model.User) {
				i := user.Integration()
				assert.False(t, i.GoogleReaderEnabled, "google reader is enabled")
				assert.Empty(t, i.GoogleReaderPassword,
					"google reader password isn't empty")
			},
		},
		{
			name: "enable google reader",
			req: model.UserModificationRequest{
				GoogleReaderPassword: new("google reader password"),
			},
			assert: func(t *testing.T, user *model.User) {
				i := user.Integration()
				assert.True(t, i.GoogleReaderEnabled, "google reader not enabled")
				assert.NotEmpty(t, i.GoogleReaderPassword,
					"google reader password is empty")
			},
		},
		{
			name: "invalid date filter",
			req: model.UserModificationRequest{
				KeepFilterEntryRules: new("EntryDate=max-age:30days"),
			},
			wantErr: true,
		},
		{
			name: "valid date filter",
			req: model.UserModificationRequest{
				KeepFilterEntryRules: new("EntryDate=max-age:30d"),
			},
			assert: func(t *testing.T, user *model.User) {
				assert.Equal(t, "EntryDate=max-age:30d", user.KeepFilterEntryRules)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			updatedUser, err := self.client.UpdateUser(self.user.ID, &tt.req)
			if tt.wantErr {
				t.Log(err)
				require.Error(t, err)
				return
			}
			tt.assert(t, updatedUser)
		})
	}
}

func (self *TestSuite) TestUpdateUser_isAdmin(t *testing.T) {
	user := R(t).NoError2(self.admin.UpdateUser(self.user.ID,
		&model.UserModificationRequest{IsAdmin: new(true)}))
	assert.True(t, user.IsAdmin, "Expected IsAdmin true")

	user = R(t).NoError2(self.admin.UserByID(self.user.ID))
	assert.True(t, user.IsAdmin, "Expected db is_admin true")
}

func (self *TestSuite) TestRegularUsersCannotUpdateOtherUsers(t *testing.T) {
	adminUser := R(t).NoError2(self.admin.Me())
	userUpdateRequest := model.UserModificationRequest{
		Theme: new("dark_serif"),
	}

	_, err := self.client.UpdateUser(adminUser.ID, &userUpdateRequest)
	require.Error(t, err,
		"Regular users should not be able to update other users")
}

func (self *TestSuite) TestAPIKeysEndpoint(t *testing.T) {
	apiKeys := R(t).NoError2(self.client.APIKeys())
	require.Len(t, apiKeys, 1, "Expected 1 API key")

	// Create an API key for the user.
	apiKey := R(t).NoError2(self.client.CreateAPIKey("Test API Key"))
	assert.NotZero(t, apiKey.ID, "Invalid API key ID")
	assert.Equal(t, self.user.ID, apiKey.UserID, "Invalid user ID for API key")
	assert.NotEmpty(t, apiKey.Token, "Invalid API key token")
	assert.Equal(t, "Test API Key", apiKey.Description, "Invalid API key description")

	// Create a duplicate API key with the same description.
	_, err := self.client.CreateAPIKey("Test API Key")
	t.Log(err)
	require.Error(t, err,
		"Creating a duplicate API key with the same description should raise an error")

	// Fetch the API keys again.
	apiKeys2 := R(t).NoError2(self.client.APIKeys())
	expected := *apiKey
	expected.Token = ""
	assert.ElementsMatch(t, apiKeys2,
		slices.Concat(apiKeys, []model.APIKey{expected}))

	// Create a new client using the API key.
	apiKeyClient := client.NewClient(self.cfg.BaseURL, apiKey.Token)
	require.NotNil(t, apiKeyClient)

	// Fetch the user using the API key client.
	user := R(t).NoError2(apiKeyClient.Me())

	// Verify the user matches the regular test user.
	assert.Equal(t, self.user.ID, user.ID)

	// Delete the API key.
	err = self.client.DeleteAPIKey(apiKey.ID)
	require.NoError(t, err)

	// Verify the API key is deleted.
	apiKeys2 = R(t).NoError2(self.client.APIKeys())
	assert.Equal(t, apiKeys, apiKeys2,
		"Expected original API keys after deletion")

	// Try to delete the API key again, it should return an error.
	err = self.client.DeleteAPIKey(apiKey.ID)
	t.Log(err)
	require.ErrorIs(t, err, client.ErrNotFound,
		"Deleting a non-existent API key should raise 'not found' error")

	// Try to create an API key with an empty description.
	_, err = self.client.CreateAPIKey("")
	t.Log(err)
	require.Error(t, err,
		"Creating an API key with an empty description should raise an error")
}

func (self *TestSuite) TestMarkUserAsReadEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	require.NoError(t, self.client.MarkAllAsRead(self.user.ID))
	self.checkFeedIsRead(t, feedID)
}

func (self *TestSuite) TestCannotMarkUserAsReadAsOtherUser(t *testing.T) {
	adminUser := R(t).NoError2(self.admin.Me())

	err := self.client.MarkAllAsRead(adminUser.ID)
	require.Error(t, err,
		"Non-admin users should not be able to mark another user as read")
}

func (self *TestSuite) TestCreateCategoryEndpoint(t *testing.T) {
	category := self.createCategory(t)
	assert.NotEmpty(t, category.ID, "Invalid categoryID")
	assert.Positive(t, category.UserID, "Invalid userID")
	assert.Equal(t, "My category", category.Title, "Invalid title")
	assert.False(t, category.HideGlobally, "Invalid hide globally value")
}

func (self *TestSuite) TestCreateCategoryWithEmptyTitle(t *testing.T) {
	_, err := self.client.CreateCategory("")
	t.Log(err)
	require.Error(t, err,
		"Creating a category with an empty title should raise an error")
}

func (self *TestSuite) TestCannotCreateDuplicatedCategory(t *testing.T) {
	category := self.createCategory(t)
	_, err := self.client.CreateCategory(category.Title)
	t.Log(err)
	require.Error(t, err, "Duplicated categories should not be allowed")
}

func (self *TestSuite) TestCreateCategoryWithOptions(t *testing.T) {
	categoryCreate := model.CategoryCreationRequest{
		Title:        "My category",
		HideGlobally: true,
	}
	newCategory, err := self.client.CreateCategoryWithOptions(&categoryCreate)
	require.NoError(t, err,
		"Creating a category with options should not raise an error")

	categories, err := self.client.Categories()
	require.NoError(t, err)

	i := slices.IndexFunc(categories, func(c *model.Category) bool {
		return c.ID == newCategory.ID
	})
	require.GreaterOrEqual(t, i, 0)

	category := categories[i]
	assert.Equal(t, newCategory.Title, category.Title, "Invalid title")
	assert.True(t, category.HideGlobally, "Invalid hide globally value")
}

func (self *TestSuite) TestUpdateCategoryEndpoint(t *testing.T) {
	category := self.createCategory(t)

	const title = "new title"
	updatedCategory := R(t).NoError2(
		self.client.UpdateCategory(category.ID, title))
	assert.Equal(t, category.ID, updatedCategory.ID, "Invalid categoryID")
	assert.Equal(t, self.user.ID, updatedCategory.UserID, "Invalid userID")
	assert.Equal(t, title, updatedCategory.Title, "Invalid title")
	assert.False(t, updatedCategory.HideGlobally, "Invalid hide globally value")
}

func (self *TestSuite) TestUpdateCategoryWithOptions(t *testing.T) {
	categoryCreate := model.CategoryCreationRequest{Title: "My category"}
	newCategory, err := self.client.CreateCategoryWithOptions(&categoryCreate)
	require.NoError(t, err,
		"Creating a category with options should not raise an error")

	const title = "new title"
	categoryModify := model.CategoryModificationRequest{
		Title: new(title),
	}
	updatedCategory := R(t).NoError2(
		self.client.UpdateCategoryWithOptions(newCategory.ID, &categoryModify))
	assert.Equal(t, newCategory.ID, updatedCategory.ID, "Invalid categoryID")
	assert.Equal(t, title, updatedCategory.Title, "Invalid title")
	assert.False(t, updatedCategory.HideGlobally, "Invalid hide globally value")

	categoryModify = model.CategoryModificationRequest{
		HideGlobally: new(true),
	}
	updatedCategory = R(t).NoError2(
		self.client.UpdateCategoryWithOptions(newCategory.ID, &categoryModify))
	assert.Equal(t, newCategory.ID, updatedCategory.ID, "Invalid categoryID")
	assert.Equal(t, title, updatedCategory.Title, "Invalid title")
	assert.True(t, updatedCategory.HideGlobally, "Invalid hide globally value")

	categoryModify = model.CategoryModificationRequest{
		HideGlobally: new(false),
	}
	updatedCategory = R(t).NoError2(
		self.client.UpdateCategoryWithOptions(newCategory.ID, &categoryModify))
	assert.Equal(t, newCategory.ID, updatedCategory.ID, "Invalid categoryID")
	assert.Equal(t, title, updatedCategory.Title, "Invalid title")
	assert.False(t, updatedCategory.HideGlobally, "Invalid hide globally value")
}

func (self *TestSuite) TestUpdateInexistingCategory(t *testing.T) {
	_, err := self.admin.UpdateCategory(123456789, "new title")
	t.Log(err)
	require.Error(t, err,
		"Updating an inexisting category should raise an error")
}

func (self *TestSuite) TestDeleteCategoryEndpoint(t *testing.T) {
	category := self.createCategory(t)
	require.NoError(t, self.client.DeleteCategory(category.ID))

	categories := R(t).NoError2(self.client.Categories())
	assert.False(t, slices.ContainsFunc(categories,
		func(c *model.Category) bool { return c.ID == category.ID }),
		"The category %d should be deleted", category.ID)
}

func (self *TestSuite) TestCannotDeleteInexistingCategory(t *testing.T) {
	err := self.admin.DeleteCategory(123456789)
	t.Log(err)
	require.Error(t, err,
		"Deleting an inexisting category should raise an error")
}

func (self *TestSuite) TestCannotDeleteCategoryOfAnotherUser(t *testing.T) {
	category := self.createCategory(t)
	err := self.admin.DeleteCategory(category.ID)
	t.Log(err)
	require.Error(t, err,
		"Admin should not be able to delete categories of other users")
}

func (self *TestSuite) TestGetCategoriesEndpoint(t *testing.T) {
	category := self.createCategory(t)

	categories := R(t).NoError2(self.client.Categories())
	assert.Len(t, categories, 2, "Invalid number of categories")
	assert.Equal(t, self.user.ID, categories[0].UserID, "Invalid userID")
	assert.Equal(t, "All", categories[0].Title, "Invalid title")
	assert.Nil(t, categories[0].FeedCount, "Expected FeedCount to be nil")
	assert.Nil(t, categories[0].TotalUnread, "Expected TotalUnread to be nil")

	assert.Equal(t, category.ID, categories[1].ID)
	assert.Equal(t, self.user.ID, categories[1].UserID, "Invalid userID")
	assert.Equal(t, "My category", categories[1].Title, "Invalid title")
	assert.Nil(t, categories[1].FeedCount, "Expected FeedCount to be nil")
	assert.Nil(t, categories[1].TotalUnread, "Expected TotalUnread to be nil")

	categories = R(t).NoError2(self.client.CategoriesWithCounters())
	assert.Len(t, categories, 2, "Invalid number of categories")
	require.NotNil(t, categories[1].FeedCount, "Expected FeedCount to be not nil")
	require.NotNil(t, categories[1].TotalUnread, "Expected TotalUnread to be not nil")
	assert.Zero(t, *categories[1].FeedCount)
	assert.Zero(t, *categories[1].TotalUnread)
}

func (self *TestSuite) TestMarkCategoryAsReadEndpoint(t *testing.T) {
	category := self.createCategory(t)
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		CategoryID: category.ID,
	})
	require.NoError(t, self.client.MarkCategoryAsRead(category.ID))
	self.checkFeedIsRead(t, feedID)
}

func (self *TestSuite) TestRefreshCategoryEndpoint_ok(t *testing.T) {
	feedID := self.createFeed(t)
	feed := R(t).NoError2(self.client.Feed(feedID))
	require.NoError(t, self.client.RefreshCategory(feed.Category.ID))
}

func (self *TestSuite) TestRefreshCategoryEndpoint_notExists(t *testing.T) {
	feedID := self.createFeed(t)
	R(t).NoError2(self.client.Feed(feedID))
	require.ErrorIs(t, self.client.RefreshCategory(0), client.ErrNotFound,
		"Refreshing an inexisting category should raise a not found error")
}

func (self *TestSuite) TestRefreshCategoryEndpoint_anotherUser(t *testing.T) {
	category := self.createCategory(t)
	_, userClient := self.makeRandomUser(t)
	require.ErrorIs(t, userClient.RefreshCategory(category.ID),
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
	feedID, feedURL := self.createFeedURL(t, "/2entries.xml")
	t.Log(feedURL)

	entries := self.feedEntries(t, feedID)
	assert.Len(t, entries, 2)
}

func (self *TestSuite) TestCreateFeedEndpoint_2hash(t *testing.T) {
	feedID, feedURL := self.createFeedURL(t, "/2hash.xml")
	t.Log(feedURL)

	entries := self.feedEntries(t, feedID)
	assert.Len(t, entries, 1)
}

func (self *TestSuite) TestCannotCreateDuplicatedFeed(t *testing.T) {
	self.createFeed(t)
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL: self.cfg.FeedURL,
	})
	t.Log(err)
	require.Error(t, err, "Duplicated feeds should not be allowed")
}

func (self *TestSuite) TestFeedCreationWithoutCategory(t *testing.T) {
	self.createFeed(t)

	categories := R(t).NoError2(self.client.Categories())
	for _, category := range categories {
		require.NoError(t, self.client.DeleteCategory(category.ID))
	}

	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL: self.cfg.FeedURL,
	})
	t.Log(err)
	require.ErrorIs(t, err, client.ErrNotFound,
		"Create feeds without default category should not be allowed")

	opml := `
<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
  <body>
    <outline title="Test" text="Test" xmlUrl="` + self.cfg.FeedURL + `"></outline>
  </body>
</opml>`

	_, err = self.client.Import(io.NopCloser(bytes.NewReader([]byte(opml))))
	t.Log(err)
	require.ErrorIs(t, err, client.ErrBadRequest,
		"Import feeds without default category should not be allowed")
}

func (self *TestSuite) TestCreateFeedWithInexistingCategory(t *testing.T) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL:    self.cfg.FeedURL,
		CategoryID: 123456789,
	})
	t.Log(err)
	require.Error(t, err,
		"Creating a feed with an inexisting category should raise an error")
}

func (self *TestSuite) TestCreateFeedWithEmptyFeedURL(t *testing.T) {
	_, err := self.admin.CreateFeed(&model.FeedCreationRequest{})
	t.Log(err)
	require.Error(t, err,
		"Creating a feed with an empty feed URL should raise an error")
}

func (self *TestSuite) TestCreateFeedWithInvalidFeedURL(t *testing.T) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL: "invalid_feed_url",
	})
	t.Log(err)
	require.Error(t, err,
		"Creating a feed with an invalid feed URL should raise an error")
}

func (self *TestSuite) TestCreateDisabledFeed(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		Disabled: true,
	})

	feed := R(t).NoError2(self.client.Feed(feedID))
	assert.True(t, feed.Disabled, "The feed should be disabled")
}

func (self *TestSuite) TestCreateFeedWithDisabledHTTPCache(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		IgnoreHTTPCache: true,
	})

	feed := R(t).NoError2(self.client.Feed(feedID))
	assert.True(t, feed.IgnoreHTTPCache, "The feed should ignore the HTTP cache")
}

func (self *TestSuite) TestCreateFeedWithScraperRule(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		ScraperRules: "article",
	})

	feed := R(t).NoError2(self.client.Feed(feedID))
	assert.Equal(t, "article", feed.ScraperRules,
		`The feed should have the scraper rules set to "article"`)
}

func (self *TestSuite) TestUpdateFeedEndpoint(t *testing.T) {
	const url = "https://example.org/feed.xml"
	feedID := self.createFeed(t)
	feedModify := model.FeedModificationRequest{
		FeedURL: new(url),
	}

	updatedFeed := R(t).NoError2(self.client.UpdateFeed(feedID, &feedModify))
	assert.Equal(t, url, updatedFeed.FeedURL, "Invalid feed URL")
}

func (self *TestSuite) TestCannotHaveDuplicateFeedWhenUpdatingFeed(t *testing.T,
) {
	self.createFeed(t)

	feedID, feedURL := self.createFeedURL(t, "/2entries.xml")
	t.Log(feedURL)

	feedModify := model.FeedModificationRequest{
		FeedURL: new(self.cfg.FeedURL),
	}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	t.Log(err)
	require.Error(t, err, "Duplicated feeds should not be allowed")
}

func (self *TestSuite) TestUpdateFeedWithInvalidCategory(t *testing.T) {
	feedID := self.createFeed(t)

	feedModify := model.FeedModificationRequest{
		CategoryID: new(int64(123456789)),
	}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	t.Log(err)
	require.Error(t, err,
		"Updating a feed with an inexisting category should raise an error")
}

func (self *TestSuite) TestCreateFeedWithInvalidRewriteRules(t *testing.T) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL:      self.cfg.FeedURL,
		RewriteRules: `replace("["|"x")`,
	})
	t.Log(err)
	require.Error(t, err,
		"Creating a feed with a malformed rewrite rule should raise an error")
}

func (self *TestSuite) TestUpdateFeedWithInvalidRewriteRules(t *testing.T) {
	feedID := self.createFeed(t)
	feedModify := model.FeedModificationRequest{
		RewriteRules: new(`replace("["|"x")`),
	}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	t.Log(err)
	require.Error(t, err,
		"Updating a feed with a malformed rewrite rule should raise an error")
}

func (self *TestSuite) TestCreateFeedWithInvalidURLRewriteRules(t *testing.T) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL:         self.cfg.FeedURL,
		UrlRewriteRules: "[",
	})
	t.Log(err)
	require.Error(t, err,
		"Creating a feed with an invalid URL rewrite rule should raise an error")
}

func (self *TestSuite) TestCreateFeedWithInvalidRewriteRuleSelector(t *testing.T,
) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL:      self.cfg.FeedURL,
		RewriteRules: `remove("div:has(> p)")`,
	})
	t.Log(err)
	require.Error(t, err,
		"Creating a feed with an invalid rewrite rule selector should raise an error")
}

func (self *TestSuite) TestUpdateFeedWithInvalidRewriteRuleSelector(t *testing.T,
) {
	feedID := self.createFeed(t)
	feedModify := model.FeedModificationRequest{
		RewriteRules: new(`remove("div:has(> p)")`),
	}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	t.Log(err)
	require.Error(t, err,
		"Updating a feed with an invalid rewrite rule selector should raise an error")
}

func (self *TestSuite) TestCreateFeedWithInvalidScraperRules(t *testing.T) {
	_, err := self.client.CreateFeed(&model.FeedCreationRequest{
		FeedURL:      self.cfg.FeedURL,
		ScraperRules: `div:has(> p)`,
	})
	t.Log(err)
	require.Error(t, err,
		"Creating a feed with invalid scraper rules should raise an error")
}

func (self *TestSuite) TestUpdateFeedWithInvalidScraperRules(t *testing.T) {
	feedID := self.createFeed(t)
	feedModify := model.FeedModificationRequest{
		ScraperRules: new(`div:has(> p)`),
	}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	t.Log(err)
	require.Error(t, err,
		"Updating a feed with invalid scraper rules should raise an error")
}

func (self *TestSuite) TestUpdateFeedWithInvalidURLRewriteRules(t *testing.T) {
	feedID := self.createFeed(t)
	const rules = "["
	feedModify := model.FeedModificationRequest{UrlRewriteRules: new(rules)}

	_, err := self.client.UpdateFeed(feedID, &feedModify)
	t.Log(err)
	require.Error(t, err,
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
		t.Run(tt.name, func(t *testing.T) {
			r := model.FeedModificationRequest{
				CommentsURLTemplate: new(tt.commentsURL),
			}

			feed, err := self.client.UpdateFeed(feedID, &r)
			if tt.wantErr {
				t.Log(err)
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, feed)
			assert.Equal(t, tt.commentsURL, feed.CommentsURLTemplateString())
		})
	}
}

func (self *TestSuite) TestMarkFeedAsReadEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	require.NoError(t, self.client.MarkFeedAsRead(feedID))
	self.checkFeedIsRead(t, feedID)
}

func (self *TestSuite) TestFetchCountersEndpoint(t *testing.T) {
	feedID := self.createFeed(t)

	counters := R(t).NoError2(self.client.FetchCounters())
	assert.Zero(t, counters.ReadCounters[feedID], "Invalid read counter")
	assert.Positive(t, counters.UnreadCounters[feedID], "Invalid unread counter")
}

func (self *TestSuite) TestDeleteFeedEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	require.NoError(t, self.client.DeleteFeed(feedID))

	_, err := self.client.Feed(feedID)
	require.ErrorIs(t, err, client.ErrNotFound,
		"Fetching a deleted feed should raise a not found error")
}

func (self *TestSuite) TestRefreshAllFeedsEndpoint(t *testing.T) {
	self.createFeed(t)
	require.NoError(t, self.client.RefreshAllFeeds())
}

func (self *TestSuite) TestRefreshFeedEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	require.NoError(t, self.client.RefreshFeed(feedID))
	require.NoError(t, self.client.ForceRefreshFeed(feedID))
}

func (self *TestSuite) TestRefreshFeedEndpoint_IgnoreHTTPCache(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		IgnoreHTTPCache: true,
	})
	require.NoError(t, self.client.RefreshFeed(feedID))
}

func (self *TestSuite) TestRefreshFeedEndpoint_flushHistory(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		IgnoreHTTPCache: true,
	})
	require.NoError(t, self.client.MarkFeedAsRead(feedID))
	require.NoError(t, self.client.FlushHistory())
	require.NoError(t, self.client.RefreshFeed(feedID))
}

func (self *TestSuite) TestRefreshFeedEndpoint_markedRead(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		IgnoreHTTPCache: true,
	})
	require.NoError(t, self.client.MarkFeedAsRead(feedID))
	require.NoError(t, self.client.RefreshFeed(feedID))
}

func (self *TestSuite) TestRefreshFeedEndpoint_dedup(t *testing.T) {
	self.createFeed(t)

	feedID, feedURL := self.createFeedURL(t, "/empty.xml",
		func(r *model.FeedCreationRequest) {
			r.IgnoreHTTPCache = true
		})
	t.Log(feedURL)

	feedURL = self.makeFeedURL(t, "/dups.xml").String()
	t.Log(feedURL)
	feedModify := model.FeedModificationRequest{
		FeedURL: &feedURL,
	}
	updatedFeed := R(t).NoError2(self.client.UpdateFeed(feedID, &feedModify))
	assert.Equal(t, feedURL, updatedFeed.FeedURL)

	require.NoError(t, self.client.RefreshFeed(feedID))

	entries := self.feedEntries(t, feedID)
	require.NotEmpty(t, entries)

	entry := entries[0]
	require.NotNil(t, entry)
	assert.Equal(t, model.EntryStatusRead, entry.Status)
}

func (self *TestSuite) TestGetFeedEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	feed := R(t).NoError2(self.client.Feed(feedID))
	assert.Equal(t, feedID, feed.ID, "Invalid feedID")
	assert.Equal(t, self.cfg.FeedTitle, feed.Title, "Invalid title")

	u, err := feed.ParsedFeedURL()
	require.NoError(t, err, "Invalid feed URL")
	assert.Equal(t, self.cfg.FeedURL, u.String(), "Invalid feed URL")

	u, err = feed.ParsedSiteURL()
	require.NoError(t, err, "Invalid site URL")
	assert.Equal(t, self.cfg.WebsiteURL, u.String(), "Invalid site URL")
}

func (self *TestSuite) TestGetFeedIcon(t *testing.T) {
	feedID := self.createFeed(t)
	icon := R(t).NoError2(self.client.FeedIcon(feedID))
	assert.NotEmpty(t, icon.MimeType, "Invalid mime type")
	assert.NotEmpty(t, icon.Data, "Invalid data")

	icon = R(t).NoError2(self.client.Icon(icon.ID))
	assert.NotEmpty(t, icon.MimeType, "Invalid mime type")
	assert.NotEmpty(t, icon.Data, "Invalid data")
}

func (self *TestSuite) TestGetFeedIconWithInexistingFeedID(t *testing.T) {
	_, err := self.admin.FeedIcon(123456789)
	require.Error(t, err, "Fetching the icon of an inexisting feed should raise an error")
}

func (self *TestSuite) TestGetIconWithInexistingIconID(t *testing.T) {
	_, err := self.client.Icon(123456789)
	require.ErrorIs(t, err, client.ErrNotFound,
		"Fetching an inexisting icon should return a 'not found' error")
}

func (self *TestSuite) TestGetIconByIconIDFromAnotherUser(t *testing.T) {
	feedID := self.createFeed(t)
	icon := R(t).NoError2(self.client.FeedIcon(feedID))

	// The owner can fetch its own icon by icon ID.
	_, err := self.client.Icon(icon.ID)
	require.NoError(t, err, "The owner should be able to fetch its own icon")

	// Another user without access to that feed must not be able to fetch the
	// icon.
	_, userClient := self.makeRandomUser(t)
	_, err = userClient.Icon(icon.ID)
	require.ErrorIs(t, err, client.ErrNotFound,
		"Fetching an icon owned by another user should return a 'not found' error")
}

func (self *TestSuite) TestGetFeedsEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	feeds := R(t).NoError2(self.client.Feeds())
	assert.Len(t, feeds, 1, "Invalid number of feeds")
	assert.Equal(t, feedID, feeds[0].ID, "Invalid feedID")
	assert.Equal(t, self.cfg.FeedURL, feeds[0].FeedURL, "Invalid feed URL")
}

func (self *TestSuite) TestGetCategoryFeedsEndpoint(t *testing.T) {
	category := self.createCategory(t)
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		CategoryID: category.ID,
	})

	feeds := R(t).NoError2(self.client.CategoryFeeds(category.ID))
	require.Len(t, feeds, 1, "Invalid number of feeds")
	assert.Equal(t, feedID, feeds[0].ID, "Invalid feedID")
	assert.Equal(t, self.cfg.FeedURL, feeds[0].FeedURL, "Invalid feed URL")
}

func (self *TestSuite) TestExportEndpoint(t *testing.T) {
	self.createFeed(t)
	exportedData, err := self.client.Export()
	require.NoError(t, err)
	assert.NotEmpty(t, exportedData, "Invalid exported data")
	assert.True(t, strings.HasPrefix(string(exportedData), "<?xml"),
		"Invalid OPML export")
}

func (self *TestSuite) TestImportEndpoint_ok(t *testing.T) {
	data := `<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
  <body>
    <outline text="Test Category">
      <outline title="Test" text="Test" xmlUrl="` + self.cfg.FeedURL + `" htmlUrl="` + self.cfg.WebsiteURL + `"></outline>
    </outline>
  </body>
</opml>`

	f := io.NopCloser(strings.NewReader(data))
	R(t).NoError2(self.client.Import(f))

	feeds := R(t).NoError2(self.client.Feeds())
	require.Len(t, feeds, 1, "Invalid number of feeds")
	assert.Equal(t, self.cfg.FeedURL, feeds[0].FeedURL, "Invalid feed URL")

	require.NotNil(t, feeds[0].Category,
		`The imported feed should be in "Test Category"`)
	assert.Equal(t, "Test Category", feeds[0].Category.Title,
		`The imported feed should be in "Test Category"`)
}

func (self *TestSuite) TestImportEndpoint_invalidFeeds(t *testing.T) {
	data := `<?xml version="1.0" encoding="UTF-8"?>
	<opml version="2.0" xmlns:miniflux="https://miniflux.app/opml">
		<body>
			<outline text="Valid Category">
				<outline title="Valid" xmlUrl="https://example.org/valid.xml"></outline>
				<outline title="Duplicate" xmlUrl="https://example.org/valid.xml"></outline>
			</outline>
			<outline text="Invalid Category">
				<outline title="Unsupported scheme" xmlUrl="feed://example.org/feed.xml"></outline>
				<outline title="Invalid rule" xmlUrl="https://example.org/invalid-rule.xml" miniflux:keepFilterEntryRules="Title=["></outline>
			</outline>
		</body>
	</opml>`

	f := io.NopCloser(strings.NewReader(data))
	result := R(t).NoError2(self.client.Import(f))
	require.Len(t, result.Skipped, 2, "Unexpected number of skipped feeds")

	expected := api.ImportFeedsResponse{
		Message:  "Feeds imported successfully",
		Created:  1,
		Existing: 1,
		Skipped: []api.ImportSkippedFeed{
			{
				FeedURL: "feed://example.org/feed.xml",
				Error:   "Invalid feed URL.",
			},
			{
				FeedURL: "https://example.org/invalid-rule.xml",
				Error:   "The keep list rule is invalid: parse rule set=1 line=1: compile rule regexp \"[\": error parsing regexp: missing closing ]: `[`",
			},
		},
	}
	assert.Equal(t, &expected, result, "Unexpected import response")

	categories := R(t).NoError2(self.client.Categories())
	titles := make([]string, len(categories))
	for i, category := range categories {
		titles[i] = category.Title
	}
	slices.Sort(titles)
	assert.Equal(t, []string{"All", "Valid Category"}, titles,
		"Unexpected categories")
}

func (self *TestSuite) TestImportEndpoint_invalidDoc(t *testing.T) {
	inputs := [...]string{
		"",
		"not xml",
		`<rss version="2.0"><channel></channel></rss>`,
	}

	for _, data := range inputs {
		f := io.NopCloser(strings.NewReader(data))
		_, err := self.client.Import(f)
		require.ErrorIs(t, err, client.ErrBadRequest,
			"Unexpected error for document %q", data)
	}
}

func (self *TestSuite) TestDiscoverSubscriptionsEndpoint(t *testing.T) {
	subscriptions, err := self.admin.Discover(self.cfg.WebsiteURL)
	require.NoError(t, err)
	require.NotEmpty(t, subscriptions, "Invalid number of subscriptions")
	assert.Equal(t, self.cfg.SubscriptionTitle, subscriptions[0].Title,
		"Invalid title")
	assert.Equal(t, self.cfg.FeedURL, subscriptions[0].URL, "Invalid URL")
}

func (self *TestSuite) TestDiscoverSubscriptionsWithInvalidURL(t *testing.T) {
	_, err := self.admin.Discover("invalid_url")
	t.Log(err)
	require.Error(t, err,
		"Discovering subscriptions with an invalid URL should raise an error")
}

func (self *TestSuite) TestDiscoverSubscriptionsWithNoSubscription(t *testing.T,
) {
	_, err := self.admin.Discover(self.cfg.BaseURL)
	t.Log(err)
	require.ErrorIs(t, err, client.ErrNotFound,
		"Discovering subscriptions with no subscription should raise a 404 error")
}

func (self *TestSuite) TestGetAllFeedEntriesEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	results := R(t).NoError2(self.client.FeedEntries(feedID, nil))
	t.Log("Got entries:", len(results.Entries))
	require.NotEmpty(t, results.Entries, "Invalid number of entries")
	assert.NotZero(t, results.Total, "Invalid total")
	assert.Equal(t, feedID, results.Entries[0].Feed.ID, "Invalid feedID")
	assert.Equal(t, self.cfg.FeedURL, results.Entries[0].Feed.FeedURL,
		"Invalid feed URL")
	assert.NotEmpty(t, results.Entries[0].Title, "Invalid title")
}

func (self *TestSuite) TestGetAllCategoryEntriesEndpoint(t *testing.T) {
	category := self.createCategory(t)
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		CategoryID: category.ID,
	})

	results := R(t).NoError2(self.client.CategoryEntries(category.ID, nil))
	t.Log("Got entries:", len(results.Entries))
	require.NotEmpty(t, results.Entries, "Invalid number of entries")
	assert.NotZero(t, results.Total, "Invalid total")
	assert.Equal(t, feedID, results.Entries[0].Feed.ID, "Invalid feedID")
	assert.Equal(t, self.cfg.FeedURL, results.Entries[0].Feed.FeedURL,
		"Invalid feed URL")
	assert.NotEmpty(t, results.Entries[0].Title, "Invalid title")
}

func (self *TestSuite) TestGetAllEntriesEndpointWithFilter(t *testing.T) {
	feedID := self.createFeed(t)

	result := R(t).NoError2(self.client.Entries(&client.Filter{FeedID: feedID}))
	t.Log("Got entries:", len(result.Entries))
	require.NotEmpty(t, result.Entries, "Invalid number of entries")
	assert.NotZero(t, result.Total, "Invalid total")
	assert.Equal(t, feedID, result.Entries[0].Feed.ID, "Invalid feedID")
	assert.Equal(t, self.cfg.FeedURL, result.Entries[0].Feed.FeedURL,
		"Invalid feed URL")
	assert.NotEmpty(t, result.Entries[0].Title, "Invalid title")

	emptyPage := R(t).NoError2(self.client.Entries(&client.Filter{
		FeedID: feedID,
		Limit:  1,
		Offset: result.Total,
	}))

	assert.Empty(t, emptyPage.Entries, "Expected no entries beyond the final page")
	assert.Equal(t, result.Total, emptyPage.Total,
		"unexpected total beyond the final page")

	recent := R(t).NoError2(self.client.Entries(&client.Filter{
		Order:     "published_at",
		Direction: "desc",
	}))
	t.Log("Got entries:", len(recent.Entries))
	require.NotEmpty(t, recent.Entries, "Invalid number of entries")
	assert.NotZero(t, recent.Total, "Invalid total")
	assert.NotEqual(t, result.Entries[0].Title, recent.Entries[0].Title,
		"Invalid order, got the same title")

	searched := R(t).NoError2(
		self.client.Entries(&client.Filter{Search: "2.2.2"}))
	assert.Equal(t, 1, searched.Total, "Invalid total")

	_, err := self.client.Entries(&client.Filter{Status: "invalid"})
	t.Log(err)
	require.Error(t, err, "Using invalid status should raise an error")

	_, err = self.client.Entries(&client.Filter{Direction: "invalid"})
	t.Log(err)
	require.Error(t, err, "Using invalid direction should raise an error")

	_, err = self.client.Entries(&client.Filter{Order: "invalid"})
	t.Log(err)
	require.Error(t, err, "Using invalid order should raise an error")
}

func (self *TestSuite) TestGetGlobalEntriesEndpoint(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		HideGlobally: true,
	})

	feedIDEntry := R(t).NoError2(self.client.Feed(feedID))
	assert.True(t, feedIDEntry.HideGlobally,
		"Expected feed to have globally_hidden set to true")

	/* Not filtering on GloballyVisible should return all entries */
	feedEntries := R(t).NoError2(
		self.client.Entries(&client.Filter{FeedID: feedID}))
	assert.NotEmpty(t, feedEntries.Entries,
		"Expected entries but response contained none")

	/* Feed is hidden globally, so this should be empty */
	globallyVisibleEntries := R(t).NoError2(
		self.client.Entries(&client.Filter{GloballyVisible: true}))
	assert.Empty(t, globallyVisibleEntries.Entries, "Expected no entries")
}

func (self *TestSuite) TestCannotGetRemovedEntries(t *testing.T) {
	feedID := self.createFeed(t)
	feedEntries := self.feedEntries(t, feedID)
	require.NotEmpty(t, feedEntries)

	require.NoError(t, self.client.UpdateEntries(
		[]int64{feedEntries[0].ID}, model.EntryStatusRemoved))

	_, err := self.client.Entry(feedEntries[0].ID)
	require.ErrorIs(t, err, client.ErrNotFound)

	_, err = self.client.FeedEntry(feedID, feedEntries[0].ID)
	require.ErrorIs(t, err, client.ErrNotFound)

	_, err = self.client.CategoryEntry(feedEntries[0].Feed.Category.ID,
		feedEntries[0].ID)
	require.ErrorIs(t, err, client.ErrNotFound)

	updatedFeedEntries := R(t).NoError2(
		self.client.Entries(&client.Filter{FeedID: feedID}))
	assert.Equal(t, len(feedEntries)-1, updatedFeedEntries.Total)
}

func (self *TestSuite) TestUpdateEnclosureEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)

	var entry *model.Entry
	var enclosure *model.Enclosure
	at := 1
	for _, entry = range entries {
		if len(entry.Enclosures()) > at {
			enclosure = &entry.Enclosures()[at]
			break
		}
	}
	require.NotNil(t, entry, "missing enclosure in feed")

	enclosure.MediaProgression = 20
	update := model.EnclosureUpdateRequest{
		MediaProgression: enclosure.MediaProgression,
	}
	err := self.client.UpdateEnclosure(entry.ID, int64(at), &update)
	require.NoError(t, err)

	entry2 := R(t).NoError2(self.client.Entry(entry.ID))
	assert.Equal(t, entry.Enclosures(), entry2.Enclosures(),
		"Failed to update media_progression")

	err = self.client.UpdateEnclosure(entry.ID, int64(len(entry.Enclosures())),
		&update)
	t.Log(err)
	require.Error(t, err)
}

func (self *TestSuite) TestGetEnclosureEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)

	var entry *model.Entry
	var expectedEnclosure *model.Enclosure
	for _, entry = range entries {
		if len(entry.Enclosures()) != 0 {
			expectedEnclosure = &entry.Enclosures()[0]
			break
		}
	}
	require.NotNil(t, entry, "missing enclosure in feed")

	entry2 := R(t).NoError2(self.client.Entry(entry.ID))
	require.NotEmpty(t, entry2.Enclosures())
	assert.Equal(t, expectedEnclosure, &entry2.Enclosures()[0])
}

func (self *TestSuite) TestGetEntryEndpoints(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	require.NotEmpty(t, entries)

	entry := R(t).NoError2(self.client.FeedEntry(feedID, entries[0].ID))
	assert.Equal(t, entries[0].ID, entry.ID, "Invalid entryID")
	assert.Equal(t, feedID, entry.FeedID, "Invalid feedID")
	assert.Equal(t, self.cfg.FeedURL, entry.Feed.FeedURL, "Invalid feed URL")

	entry = R(t).NoError2(self.client.Entry(entries[0].ID))
	assert.Equal(t, entries[0].ID, entry.ID, "Invalid entryID")

	entry = R(t).NoError2(
		self.client.CategoryEntry(entries[0].Feed.Category.ID, entries[0].ID))
	assert.Equal(t, entries[0].ID, entry.ID, "Invalid entryID")
}

func (self *TestSuite) TestGetEntryIDsEndpoint(t *testing.T) {
	// A new user should have no entries at all.
	result := R(t).NoError2(self.client.EntryIDs(nil))
	assert.Empty(t, result.EntryIDs, "Expected no entry IDs for a new user")
	assert.Zero(t, result.Total, "Expected total to be 0 for a new user")

	// Subscribe to a feed so there are entries.
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	assert.NotEmpty(t, entries, "Expected feed to have entries")

	// Without filters, all entries should be returned.
	result = R(t).NoError2(self.client.EntryIDs(nil))
	assert.Len(t, result.EntryIDs, len(entries))
	assert.Equal(t, len(entries), result.Total)

	// Filter by status=unread: all entries should be unread initially.
	unreadResult := R(t).NoError2(self.client.EntryIDs(&client.EntryIDsFilter{
		Status: model.EntryStatusUnread,
	}))
	assert.Len(t, unreadResult.EntryIDs, len(entries))

	// Mark one entry as read and verify status filter results update.
	firstEntryID := entries[0].ID
	require.NoError(t,
		self.client.UpdateEntries([]int64{firstEntryID}, model.EntryStatusRead))

	unreadResult = R(t).NoError2(self.client.EntryIDs(&client.EntryIDsFilter{
		Status: model.EntryStatusUnread,
	}))
	assert.Len(t, unreadResult.EntryIDs, len(entries)-1)
	assert.Equal(t, len(entries)-1, unreadResult.Total)
	assert.Equal(t, int(-1), slices.Index(unreadResult.EntryIDs, firstEntryID),
		"Entry ID %d should not appear in unread IDs after being marked as read",
		firstEntryID)

	readResult := R(t).NoError2(self.client.EntryIDs(&client.EntryIDsFilter{
		Status: model.EntryStatusRead,
	}))
	assert.Len(t, readResult.EntryIDs, 1)
	assert.Equal(t, firstEntryID, readResult.EntryIDs[0],
		"Expected only entry %d in read results", firstEntryID)

	if len(entries) > 2 {
		pagedResult := R(t).NoError2(self.client.EntryIDs(&client.EntryIDsFilter{
			Status: model.EntryStatusUnread,
			Limit:  1,
		}))
		assert.Len(t, pagedResult.EntryIDs, 1, "Expected 1 entry ID with limit=1")
		assert.Equal(t, len(entries)-1, pagedResult.Total)

		// offset=1 should skip the first entry.
		offsetResult := R(t).NoError2(self.client.EntryIDs(&client.EntryIDsFilter{
			Status: model.EntryStatusUnread,
			Limit:  1,
			Offset: 1,
		}))
		assert.Len(t, offsetResult.EntryIDs, 1,
			"Expected 1 entry ID with limit=1 offset=1")
		assert.NotEqual(t, pagedResult.EntryIDs[0], offsetResult.EntryIDs[0],
			"Entry at offset=1 should differ from offset=0")
	}

	// Filter by starred=true: initially no starred entries.
	starredResult := R(t).NoError2(self.client.EntryIDs(&client.EntryIDsFilter{
		Starred: new(true),
	}))
	assert.Empty(t, starredResult.EntryIDs,
		"Expected no starred entry IDs for a new user")

	// Star the first entry and verify it appears in starred results.
	require.NoError(t, self.client.ToggleBookmark(firstEntryID))

	starredResult = R(t).NoError2(self.client.EntryIDs(&client.EntryIDsFilter{
		Starred: new(true),
	}))
	assert.Len(t, starredResult.EntryIDs, 1, "Expected 1 starred entry ID")
	assert.Equal(t, 1, starredResult.Total)
	assert.Equal(t, firstEntryID, starredResult.EntryIDs[0],
		"Expected starred entry ID %d", firstEntryID)

	// starred=false should exclude the starred entry.
	notStarredResult := R(t).NoError2(self.client.EntryIDs(&client.EntryIDsFilter{
		Starred: new(false),
	}))
	assert.Equal(t, -1, slices.Index(notStarredResult.EntryIDs, firstEntryID),
		"Starred entry %d should not appear in starred=false results",
		firstEntryID)

	// Pagination with offset past the single starred result should return 0
	// entries but total 1.
	pagedStarredResult := R(t).NoError2(self.client.EntryIDs(
		&client.EntryIDsFilter{
			Starred: new(true),
			Offset:  1,
		}))
	assert.Empty(t, pagedStarredResult.EntryIDs,
		"Expected 0 entry IDs with offset=1 past the only result")
	assert.Equal(t, 1, pagedStarredResult.Total,
		"Expected total 1 with offset past results")

	// Unstarring the entry should remove it from starred=true results.
	require.NoError(t, self.client.ToggleBookmark(firstEntryID))

	starredResult = R(t).NoError2(self.client.EntryIDs(&client.EntryIDsFilter{
		Starred: new(true),
	}))
	assert.Empty(t, starredResult.EntryIDs,
		"Expected no starred entry IDs after unstarring")
	assert.Zero(t, starredResult.Total, "Expected total 0 after unstarring")

	_, err := self.client.EntryIDs(&client.EntryIDsFilter{Status: "maybe"})
	t.Log(err)
	require.Error(t, err,
		"Expected a bad request error for an invalid status parameter")
}

func (self *TestSuite) TestUpdateEntryStatusEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	require.NotEmpty(t, entries)

	err := self.client.UpdateEntries([]int64{entries[0].ID},
		model.EntryStatusRead)
	require.NoError(t, err)

	entry := R(t).NoError2(self.client.Entry(entries[0].ID))
	assert.Equal(t, model.EntryStatusRead, entry.Status, "Invalid status")
}

func (self *TestSuite) TestUpdateEntriesStarredEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	require.NotEmpty(t, entries)

	entryID := entries[0].ID
	// Star the entry without changing its status.
	require.NoError(t,
		self.client.UpdateEntriesStarred([]int64{entryID}, true))

	entry := R(t).NoError2(self.client.Entry(entryID))
	assert.True(t, entry.Starred, "Expected entry to be starred")
	assert.Equal(t, model.EntryStatusUnread, entry.Status,
		"Expected status to remain unread")

	// Unstar the entry.
	require.NoError(t,
		self.client.UpdateEntriesStarred([]int64{entryID}, false))

	entry = R(t).NoError2(self.client.Entry(entryID))
	assert.False(t, entry.Starred, "Expected entry to no longer be starred")
}

func (self *TestSuite) TestUpdateEntryEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	require.NotEmpty(t, entries)

	entryUpdate := model.EntryUpdateRequest{
		Title:   new("New title"),
		Content: new("New content"),
	}

	updatedEntry := R(t).NoError2(
		self.client.UpdateEntry(entries[0].ID, &entryUpdate))
	assert.Equal(t, "New title", updatedEntry.Title, "Invalid title")
	assert.Equal(t, "New content", updatedEntry.Content, "Invalid content")

	entry := R(t).NoError2(self.client.Entry(entries[0].ID))
	assert.Equal(t, "New title", entry.Title, "Invalid title")
	assert.Equal(t, "New content", entry.Content, "Invalid content")
}

func (self *TestSuite) TestToggleBookmarkEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
		filter.Limit = 1
	})
	require.NotEmpty(t, entries)

	require.NoError(t, self.client.ToggleBookmark(entries[0].ID))

	entry := R(t).NoError2(self.client.Entry(entries[0].ID))
	assert.True(t, entry.Starred, "The entry should be bookmarked")

	require.ErrorIs(t, self.client.ToggleBookmark(int64(math.MaxInt64)),
		client.ErrNotFound,
		"Expected Not Found when toggling the starred flag of a non existent entry")
}

func (self *TestSuite) TestSaveEntryEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
		filter.Limit = 1
	})
	require.NotEmpty(t, entries)

	require.ErrorIs(t,
		self.client.SaveEntry(entries[0].ID), client.ErrBadRequest,
		"Saving an entry should raise a bad request error because no integration is configured")
}

func (self *TestSuite) TestFetchIntegrationsStatusEndpoint(t *testing.T) {
	hasIntegrations, err := self.client.IntegrationsStatus()
	require.NoError(t, err, "Failed to fetch integrations status")
	assert.False(t, hasIntegrations,
		"New user should not have integrations configured")
}

func (self *TestSuite) TestFetchContentEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
		filter.Limit = 1
	})
	require.NotEmpty(t, entries)

	content, err := self.client.FetchEntryOriginalContent(entries[0].ID)
	require.NoError(t, err)
	assert.NotEmpty(t, content, "Invalid content")
}

func (self *TestSuite) TestFlushHistoryEndpoint(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
		filter.Limit = 3
	})
	require.NotEmpty(t, entries)

	err := self.client.UpdateEntries([]int64{entries[0].ID, entries[1].ID},
		model.EntryStatusRead)
	require.NoError(t, err)

	require.NoError(t, self.client.FlushHistory())

	readEntries := R(t).NoError2(
		self.client.Entries(&client.Filter{Status: model.EntryStatusRead}))
	assert.Zero(t, readEntries.Total, "Invalid total")
}

func (self *TestSuite) TestImportEntries(t *testing.T) {
	feedID, feedURL := self.createFeedURL(t, "/empty.xml")

	entry := model.ExternalEntry{
		URL:     "https://example.org/imported-entry",
		Title:   "Imported Entry",
		Content: "Hello world",
		Status:  model.EntryStatusUnread,
	}

	importReq := model.ImportEntries{
		FeedURL: feedURL,
		Entries: []*model.ExternalEntry{&entry},
	}

	res := R(t).NoError2(
		self.client.ImportEntries(t.Context(), &importReq))
	assert.Equal(t, 1, res.Total)
	assert.Len(t, res.Entries, 1)

	firstID := res.Entries[0].ID
	assert.NotZero(t, firstID)
	assert.Equal(t, model.EntryStatusUnread, res.Entries[0].Status)
	assert.False(t, res.Entries[0].Starred)

	entry.Status = model.EntryStatusRead
	res = R(t).NoError2(
		self.client.ImportEntries(t.Context(), &importReq))
	assert.Equal(t, 1, res.Total)
	assert.Len(t, res.Entries, 1)
	assert.Equal(t, firstID, res.Entries[0].ID)
	assert.Equal(t, model.EntryStatusRead, res.Entries[0].Status)
	assert.False(t, res.Entries[0].Starred)

	entry.Starred = true
	res = R(t).NoError2(
		self.client.ImportEntries(t.Context(), &importReq))
	assert.Equal(t, 1, res.Total)
	assert.Len(t, res.Entries, 1)
	assert.Equal(t, firstID, res.Entries[0].ID)
	assert.Equal(t, model.EntryStatusRead, res.Entries[0].Status)
	assert.True(t, res.Entries[0].Starred)

	entries := self.feedEntries(t, feedID)
	require.NotEmpty(t, entries)

	i := slices.IndexFunc(entries, func(e *model.Entry) bool {
		return e.ID == firstID
	})
	require.NotEqual(t, -1, i,
		"Imported entry %d not found in feed entries", firstID)

	imported := entries[i]
	assert.Equal(t, entry.Status, imported.Status,
		"Unexpected imported entry status from the DB")
	assert.Equal(t, entry.Starred, imported.Starred,
		"Unexpected imported entry starred from the DB")
	assert.NotNil(t, imported.Tags,
		"Expected imported entry tags to be an empty array")
}

func (self *TestSuite) TestRefreshRemovedEntry(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		IgnoreHTTPCache: true,
	})
	entries := self.feedEntries(t, feedID)
	require.NotEmpty(t, entries)

	entry := entries[0]
	t.Log(entry.Title)
	t.Log(entry.Hash)
	require.NoError(t, self.client.UpdateEntries(
		[]int64{entry.ID}, model.EntryStatusRemoved))

	_, err := self.client.Entry(entry.ID)
	t.Log(err)
	require.ErrorIs(t, err, client.ErrNotFound)

	feedURL := self.makeFeedURL(t, "/updated_entry.xml").String()
	t.Log(feedURL)
	_, err = self.client.UpdateFeed(feedID, &model.FeedModificationRequest{
		FeedURL: &feedURL,
	})
	require.NoError(t, err)

	require.NoError(t, self.client.RefreshFeed(feedID))
	entry2 := R(t).NoError2(self.client.Entry(entry.ID))
	t.Log(entry2.Title)
	assert.Equal(t, entry.Hash, entry2.Hash)
	assert.Equal(t, model.EntryStatusUnread, entry2.Status)
}

func (self *TestSuite) TestUpdateFeed_blockAuthors(t *testing.T) {
	feedID := self.createFeed(t)
	feedModify := model.FeedModificationRequest{
		BlockAuthors: model.OptionalSlice(
			[]string{"Team AA", "Promoted", "Team AA"}),
	}
	expected := []string{"Promoted", "Team AA"}

	updatedFeed := R(t).NoError2(self.client.UpdateFeed(feedID, &feedModify))
	assert.Equal(t, expected, updatedFeed.BlockAuthors())

	feedModify.BlockAuthors = nil
	updatedFeed = R(t).NoError2(self.client.UpdateFeed(feedID, &feedModify))
	assert.Equal(t, expected, updatedFeed.BlockAuthors())

	feedModify.BlockAuthors = model.OptionalSlice([]string{})
	updatedFeed = R(t).NoError2(self.client.UpdateFeed(feedID, &feedModify))
	assert.Nil(t, updatedFeed.BlockAuthors())
}

func (self *TestSuite) TestBlockAuthors(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		BlockAuthors: []string{"Frédéric Guillot"},
	})
	entries := self.feedEntries(t, feedID)
	require.Empty(t, entries)
}

func (self *TestSuite) TestMarkReadBlockedAuthors(t *testing.T) {
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		BlockAuthors:  []string{"Frédéric Guillot"},
		BlockMarkRead: true,
	})

	entries := self.feedEntries(t, feedID)
	assert.NotEmpty(t, entries)
	assert.False(t, slices.ContainsFunc(entries,
		func(e *model.Entry) bool { return e.Status != model.EntryStatusRead }))
}
