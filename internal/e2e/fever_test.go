//go:build e2e

package e2e

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"miniflux.app/v2/internal/client"
	"miniflux.app/v2/internal/fever"
	"miniflux.app/v2/internal/model"
)

func (self *TestSuite) fever(t *testing.T) *feverClient {
	t.Helper()

	user, fc := self.feverUser(t, self.user, self.client)
	self.user = user
	return fc
}

func (self *TestSuite) feverUser(t *testing.T, u *model.User,
	client *client.Client,
) (*model.User, *feverClient) {
	t.Helper()

	m := model.UserModificationRequest{FeverToken: &self.cfg.FeverToken}
	user, err := client.UpdateUser(u.ID, &m)
	require.NoError(t, err)
	require.NotNil(t, user)

	fc := &feverClient{
		BaseURL: self.cfg.BaseURL,
		Token:   user.FeverAPIKey(self.cfg.FeverToken),
	}
	return user, fc
}

func (self *TestSuite) TestFever_authentication_ok(t *testing.T) {
	fv := self.fever(t)

	t.Run("API key in the query string", func(t *testing.T) {
		before := time.Now().Unix()
		var result fever.BaseResponse
		fv.GetJSON(t, nil, &result)
		after := time.Now().Unix()
		// Miniflux reports the time of the response, not the time of the last feed
		// refresh.
		assert.GreaterOrEqual(t, result.LastRefresh, before,
			"Expected last_refreshed_on_time is greater before")
		assert.LessOrEqual(t, result.LastRefresh, after,
			"Expected last_refreshed_on_time is less after")
	})

	t.Run("API key in the form body", func(t *testing.T) {
		var result fever.BaseResponse
		fv.PostJSON(t, nil, &result)
	})

	t.Run("API key in uppercase", func(t *testing.T) {
		client := &feverClient{
			BaseURL: self.cfg.BaseURL,
			Token:   strings.ToUpper(fv.Token),
		}
		var result fever.BaseResponse
		client.GetJSON(t, nil, &result)
	})

	t.Run("selector without a value", func(t *testing.T) {
		status, body := fv.getRawQuery(t, "groups&api_key="+fv.Token)

		var result map[string]jsontext.Value
		fv.decodeAuthenticatedJSON(t, status, body, &result)
		assert.Contains(t, result, "groups", "Expected the groups member")
	})
}

func (self *TestSuite) TestFever_authentication_invalid(t *testing.T) {
	fv := feverClient{BaseURL: self.cfg.BaseURL}

	scenarios := []struct {
		name   string
		params url.Values
	}{
		{"no API key", nil},
		{"an empty API key", url.Values{"api_key": {""}}},
		{
			"the key of a wrong password",
			url.Values{"api_key": {"wrong password"}},
		},
	}

	for _, scenario := range scenarios {
		t.Run("GET with "+scenario.name, func(t *testing.T) {
			status, body := fv.Get(t, scenario.params)
			fv.RequireAuthFailure(t, status, body)
		})
		t.Run("POST with "+scenario.name, func(t *testing.T) {
			status, body := fv.Post(t, scenario.params)
			fv.RequireAuthFailure(t, status, body)
		})
	}
}

func (self *TestSuite) TestFever_unauthenticated(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	stringIDs := entries.StringIDs()

	assertEntryStatus := func(entryID int64, expected string) {
		t.Helper()

		entry, err := self.client.Entry(entryID)
		require.NoError(t, err)
		require.NotNil(t, entry)
		assert.Equal(t, expected, entry.Status)
	}

	intruder := feverClient{
		BaseURL: self.cfg.BaseURL,
		Token:   self.cfg.FeverToken,
	}
	markAsRead := url.Values{
		"mark": {"item"},
		"as":   {"read"},
		"id":   {stringIDs[0]},
	}
	status, body := intruder.Post(t, markAsRead)
	intruder.RequireAuthFailure(t, status, body)
	assertEntryStatus(entries[0].ID, model.EntryStatusUnread)

	// The same request with the right API key changes the entry, so the rejection
	// above is what kept it unread.
	var result fever.BaseResponse
	fv := self.fever(t)
	fv.PostJSON(t, markAsRead, &result)
	assertEntryStatus(entries[0].ID, model.EntryStatusRead)
}

func (self *TestSuite) TestFever_groups_ok(t *testing.T) {
	feedID := self.createFeed(t)
	feed := R(t).NoError2(self.client.Feed(feedID))

	group := self.createCategoryName(t, "Fever Group")
	var groupFeedIDs []int64
	for _, s := range [...]string{"/releases.atom", "/2entries.xml"} {
		feedID, _ := self.createFeedURL(t, s,
			func(r *model.FeedCreationRequest) {
				r.CategoryID = group.ID
			})
		groupFeedIDs = append(groupFeedIDs, feedID)
	}

	emptyGroup := self.createCategoryName(t, "Empty Fever Group")

	var result fever.GroupsResponse
	fv := self.fever(t)
	fv.GetJSON(t, url.Values{"groups": {""}}, &result)

	assert.ElementsMatch(t, result.Groups, []fever.Group{
		{ID: feed.Category.ID, Title: feed.Category.Title},
		{ID: group.ID, Title: group.Title},
		{ID: emptyGroup.ID, Title: emptyGroup.Title},
	}, "Unexpected groups")

	i := slices.IndexFunc(result.FeedsGroups, func(fg fever.FeedsGroups) bool {
		return fg.GroupID == group.ID
	})
	require.NotEqual(t, -1, i, "group %q not found in feed_groups", group.Title)
	fg := result.FeedsGroups[i]

	// A group without feeds is not in feeds_groups.
	assert.ElementsMatch(t, result.FeedsGroups, []fever.FeedsGroups{
		{
			GroupID: feed.Category.ID,
			FeedIDs: strconv.FormatInt(feedID, 10),
		},
		{
			GroupID: group.ID,
			FeedIDs: joinFeverIDsLike(fg.FeedIDs, groupFeedIDs),
		},
	}, "Unexpected feed_groups")
}

func (self *TestSuite) TestFever_groups_withoutFeeds(t *testing.T) {
	var result fever.GroupsResponse
	fv := self.fever(t)
	fv.GetJSON(t, url.Values{"groups": {""}}, &result)

	assert.Len(t, result.Groups, 1, "Expected the default category only")
	assert.Empty(t, result.FeedsGroups, "Expected an empty feeds_groups array")
}

func (self *TestSuite) TestFever_groups_withoutCategories(t *testing.T) {
	categories := R(t).NoError2(self.client.Categories())
	for _, category := range categories {
		require.NoError(t, self.client.DeleteCategory(category.ID))
	}

	var result fever.GroupsResponse
	fv := self.fever(t)
	fv.GetJSON(t, url.Values{"groups": {""}}, &result)

	assert.Empty(t, result.Groups, "Expected an empty groups array")
	assert.NotNil(t, result.Groups, "Expected not null groups")
}

func (self *TestSuite) TestFever_feeds_ok(t *testing.T) {
	feedID := self.createFeed(t)
	feed := R(t).NoError2(self.client.Feed(feedID))
	icon := R(t).NoError2(self.client.FeedIcon(feedID))

	var result fever.FeedsResponse
	fv := self.fever(t)
	fv.GetJSON(t, url.Values{"feeds": {""}}, &result)

	// Miniflux has no sparks: every feed is in the "Kindling" super group.
	assert.Equal(t, []fever.Feed{{
		ID:          feedID,
		FaviconID:   icon.ID,
		Title:       self.cfg.FeedTitle,
		URL:         self.cfg.FeedURL,
		SiteURL:     self.cfg.WebsiteURL,
		IsSpark:     0,
		LastUpdated: feed.CheckedAt.Unix(),
	}}, result.Feeds, "Unexpected feeds")

	assert.Equal(t, []fever.FeedsGroups{{
		GroupID: feed.Category.ID,
		FeedIDs: strconv.FormatInt(feedID, 10),
	}}, result.FeedsGroups, "Unexpected feed_groups")
}

func (self *TestSuite) TestFever_feeds_withoutFeeds(t *testing.T) {
	var result fever.FeedsResponse
	fv := self.fever(t)
	fv.GetJSON(t, url.Values{"feeds": {""}}, &result)

	assert.Empty(t, result.Feeds, "Expected an empty feeds array")
	assert.NotNil(t, result.Feeds, "Expected not null feeds")

	assert.Empty(t, result.FeedsGroups, "Expected an empty feeds_groups array")
	assert.NotNil(t, result.FeedsGroups, "Expected not null feeds_groups")
}

func (self *TestSuite) TestFever_favicons_ok(t *testing.T) {
	feedID := self.createFeed(t)
	icon := R(t).NoError2(self.client.FeedIcon(feedID))

	var result fever.FaviconsResponse
	fv := self.fever(t)
	fv.GetJSON(t, url.Values{"favicons": {""}}, &result)

	assert.Equal(t, []fever.Favicon{{ID: icon.ID, Data: icon.Data}},
		result.Favicons, "Unexpected favicons")

	prefix, _, _ := strings.Cut(result.Favicons[0].Data, ",")
	assert.Equal(t, "image/x-icon;base64", prefix,
		"Expected PNG data with a MIME type prefix")
}

func (self *TestSuite) TestFever_favicons_withoutIcons(t *testing.T) {
	var result fever.FaviconsResponse
	fv := self.fever(t)
	fv.GetJSON(t, url.Values{"favicons": {""}}, &result)

	assert.Empty(t, result.Favicons, "Expected an empty favicons array")
	assert.NotNil(t, result.Favicons, "Expected not null favicons")
}

func (self *TestSuite) TestFever_itemIDs(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	require.GreaterOrEqual(t, len(entries), 3, "expected more feed entries")
	ids := entries.IDs()

	fv := self.fever(t)

	var unread fever.UnreadResponse
	fv.GetJSON(t, url.Values{"unread_item_ids": {""}}, &unread)
	assert.Equal(t, joinFeverIDsLike(unread.ItemIDs, ids),
		unread.ItemIDs, "Unexpected unread items")

	var saved fever.SavedResponse
	fv.GetJSON(t, url.Values{"saved_item_ids": {""}}, &saved)
	assert.Empty(t, saved.ItemIDs, "Unexpected saved items")

	t.Logf("Mark entries %v as read", ids[0:1])
	require.NoError(t, self.client.UpdateEntries(ids[0:1], model.EntryStatusRead))
	t.Logf("Mark entries %v as starred", ids[1:3])
	require.NoError(t, self.client.UpdateEntriesStarred(ids[1:3], true))

	unread = fever.UnreadResponse{}
	fv.GetJSON(t, url.Values{"unread_item_ids": {""}}, &unread)
	assert.Equal(t, joinFeverIDsLike(unread.ItemIDs, ids[1:]),
		unread.ItemIDs, "Unexpected unread items")

	saved = fever.SavedResponse{}
	fv.GetJSON(t, url.Values{"saved_item_ids": {""}}, &saved)
	assert.Equal(t, joinFeverIDsLike(saved.ItemIDs, ids[1:3]), saved.ItemIDs,
		"Unexpected saved items")
}

func (self *TestSuite) TestFever_postSelectors(t *testing.T) {
	names := [...]string{
		"groups",
		"feeds",
		"favicons",
		"unread_item_ids",
		"saved_item_ids",
		"items",
	}

	// Fever clients send the selector in the URL and the API key as POST data.
	fv := self.fever(t)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			status, body := fv.PostWithQuery(t, url.Values{name: {""}}, nil)
			var result map[string]jsontext.Value
			fv.decodeAuthenticatedJSON(t, status, body, &result)
			assert.Contains(t, result, name, "Expected the %s member", name)
		})
	}
}

func (self *TestSuite) TestFever_items_ok(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	require.GreaterOrEqual(t, len(entries), 2, "expected more feed entries")
	ids := entries.IDs()

	require.NoError(t, self.client.UpdateEntries(ids[0:1], model.EntryStatusRead))
	require.NoError(t, self.client.UpdateEntriesStarred(ids[1:2], true))

	var result fever.ItemsResponse
	fv := self.fever(t)
	fv.GetJSON(t, url.Values{"items": {""}}, &result)

	require.Equal(t, len(entries), result.Total, "Unexpected total_items")
	require.Len(t, result.Items, min(50, len(entries)),
		"Unexpected count of items")

	entries = entries[:50]
	expected := make(fever.Items, len(entries))
	for i, entry := range entries {
		expected[i] = fever.Item{
			ID:        entry.ID,
			FeedID:    feedID,
			Title:     entry.Title,
			Author:    entry.Author,
			HTML:      entry.Content,
			URL:       entry.URL,
			CreatedAt: entry.Date.Unix(),
		}
	}

	expected[0].IsRead = 1
	expected[1].IsSaved = 1
	slices.SortFunc(expected, func(a, b fever.Item) int {
		return cmp.Compare(a.ID, b.ID)
	})

	for i := range expected {
		require.Equal(t, expected[i], result.Items[i], "Unexpected item %d", i)
	}
}

func (self *TestSuite) TestFever_items_params(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID, func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "asc"
	})
	require.GreaterOrEqual(t, len(entries), 2, "expected more feed entries")

	oldest := entries.IDs()
	newest := entries.IDs()
	slices.Reverse(newest)

	scenarios := []struct {
		name     string
		params   url.Values
		expected []int64
	}{
		{"no argument returns the oldest items first", nil, oldest[:50]},
		{
			"since_id returns the newer items, oldest first",
			url.Values{"since_id": {strconv.FormatInt(oldest[0], 10)}},
			oldest[1:51],
		},
		{
			"since_id=0 returns the oldest items first",
			url.Values{"since_id": {"0"}},
			oldest[:50],
		},
		{
			"since_id of the newest item returns nothing",
			url.Values{"since_id": {strconv.FormatInt(newest[0], 10)}},
			nil,
		},
		{
			"max_id returns the older items, newest first",
			url.Values{"max_id": {strconv.FormatInt(newest[0], 10)}},
			newest[1:51],
		},
		{
			"max_id=0 returns the newest items first",
			url.Values{"max_id": {"0"}},
			newest[:50],
		},
		{
			"max_id of the oldest item returns nothing",
			url.Values{"max_id": {strconv.FormatInt(oldest[0], 10)}},
			nil,
		},
		{
			"with_ids returns the items, oldest first",
			url.Values{
				"with_ids": {fever.JointItemIDs([]int64{newest[0], oldest[0]})},
			},
			[]int64{oldest[0], newest[0]},
		},
		{
			"with_ids ignores spaces",
			url.Values{"with_ids": {fmt.Sprintf("%d, %d", newest[0], oldest[0])}},
			[]int64{oldest[0], newest[0]},
		},
		{
			"with_ids ignores invalid IDs",
			url.Values{
				"with_ids": {strconv.FormatInt(oldest[0], 10) + ",invalid"},
			},
			[]int64{oldest[0]},
		},
		{
			"with_ids without IDs returns nothing",
			url.Values{"with_ids": {""}},
			nil,
		},
		{
			"with_ids without valid IDs returns nothing",
			url.Values{"with_ids": {"invalid,0,-1"}},
			nil,
		},
		{
			"since_id takes precedence over max_id",
			url.Values{
				"since_id": {strconv.FormatInt(oldest[0], 10)},
				"max_id":   {strconv.FormatInt(oldest[0], 10)},
			},
			oldest[1:51],
		},
		{
			"max_id takes precedence over with_ids",
			url.Values{
				"max_id":   {strconv.FormatInt(newest[0], 10)},
				"with_ids": {strconv.FormatInt(newest[0], 10)},
			},
			newest[1:51],
		},
	}

	fv := self.fever(t)

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			query := url.Values{"items": {""}}
			maps.Copy(query, scenario.params)

			var result fever.ItemsResponse
			fv.GetJSON(t, query, &result)

			require.Equal(t, len(entries), result.Total, "Unexpected total_items")
			require.NotNil(t, result.Items, "Unexpected items")
			require.Len(t, result.Items, min(50, len(scenario.expected)),
				"Unexpected count of items")
			assert.Equal(t, scenario.expected, result.Items.IDs(),
				"Unexpected item IDs")
		})
	}
}

func (self *TestSuite) TestFever_markItem(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	require.NotEmpty(t, entries, "expected more feed entries")
	entryID := entries[0].ID

	// The steps share the entry, so each one starts from the state left by the
	// previous one.
	steps := []struct {
		as      string
		status  string
		starred bool
	}{
		{"read", model.EntryStatusRead, false},
		{"unread", model.EntryStatusUnread, false},
		{"saved", model.EntryStatusUnread, true},
		{"saved", model.EntryStatusUnread, true},
		{"unsaved", model.EntryStatusUnread, false},
		{"unsaved", model.EntryStatusUnread, false},
		{"unknown", model.EntryStatusUnread, false},
		{"", model.EntryStatusUnread, false},
	}

	fv := self.fever(t)

	for i, step := range steps {
		name := fmt.Sprintf("step %d as=%q", i+1, step.as)
		require.True(t, t.Run(name, func(t *testing.T) {
			fv.MarkItem(t, entryID, step.as)
			entry := R(t).NoError2(self.client.Entry(entryID))
			require.Equal(t, step.status, entry.Status, "Unexpected entry status")
			require.Equal(t, step.starred, entry.Starred, "Unexpected entry starred")
			entries[0] = entry
		}), "test failed")
	}

	// Only the marked entry changed
	for i, entry := range self.feedEntries(t, feedID) {
		require.Equal(t, entries[i], entry, "Unexpected entry item %d", i)
	}
}

func (self *TestSuite) TestFever_markFeed(t *testing.T) {
	feedID := self.createFeed(t)
	newestFirst := func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "desc"
	}
	entries := self.feedEntries(t, feedID, newestFirst)
	require.GreaterOrEqual(t, len(entries), 3, "expected more feed entries")

	// Without before, the timestamp is 0 and no entry is older.
	fv := self.fever(t)
	fv.MarkRead(t, "feed", feedID, 0)

	for i, entry := range self.feedEntries(t, feedID, newestFirst) {
		require.Equal(t, entries[i], entry, "Unexpected entry item %d", i)
	}

	fv.MarkRead(t, "feed", feedID, entries[2].Date.Unix())

	unreadOnly := func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "desc"
		filter.Status = model.EntryStatusUnread
	}
	unread := self.feedEntries(t, feedID, newestFirst, unreadOnly)
	require.Len(t, unread, 3)

	for i, entry := range unread {
		require.Equal(t, entries[i], entry, "Unexpected entry item %d", i)
	}
}

func (self *TestSuite) TestFever_markGroup(t *testing.T) {
	category := self.createCategoryName(t, "Fever Group")
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		FeedURL:    self.cfg.FeedURL,
		CategoryID: category.ID,
	})

	newestFirst := func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "desc"
	}
	entries := self.feedEntries(t, feedID, newestFirst)
	require.GreaterOrEqual(t, len(entries), 3, "expected more feed entries")

	// Without before, the timestamp is 0 and no entry is older.
	fv := self.fever(t)
	fv.MarkRead(t, "group", category.ID, 0)

	for i, entry := range self.feedEntries(t, feedID, newestFirst) {
		require.Equal(t, entries[i], entry, "Unexpected entry item %d", i)
	}

	fv.MarkRead(t, "group", category.ID, entries[2].Date.Unix())

	unreadOnly := func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "desc"
		filter.Status = model.EntryStatusUnread
	}
	unread := self.feedEntries(t, feedID, newestFirst, unreadOnly)
	require.Len(t, unread, 3)

	for i, entry := range unread {
		require.Equal(t, entries[i], entry, "Unexpected entry item %d", i)
	}
}

func (self *TestSuite) TestFever_markAll(t *testing.T) {
	category := self.createCategoryName(t, "Fever Group")
	feedID := self.createFeedWith(t, model.FeedCreationRequest{
		FeedURL:    self.cfg.FeedURL,
		CategoryID: category.ID,
	})

	newestFirst := func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "desc"
	}
	entries := self.feedEntries(t, feedID, newestFirst)
	require.GreaterOrEqual(t, len(entries), 3, "expected more feed entries")

	// Group 0 is the "Kindling" super group, which contains every feed.
	fv := self.fever(t)
	fv.MarkRead(t, "group", 0, entries[2].Date.Unix())

	unreadOnly := func(filter *client.Filter) {
		filter.Order = "published_at"
		filter.Direction = "desc"
		filter.Status = model.EntryStatusUnread
	}
	unread := self.feedEntries(t, feedID, newestFirst, unreadOnly)
	require.Len(t, unread, 3)

	for i, entry := range unread {
		require.Equal(t, entries[i], entry, "Unexpected entry item %d", i)
	}

	// Without before, every entry is marked as read.
	fv.MarkRead(t, "group", 0, 0)
	unread = self.feedEntries(t, feedID, newestFirst, unreadOnly)
	require.Empty(t, unread)
}

func (self *TestSuite) TestFever_markInvalid(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	require.NotEmpty(t, entries, "expected more feed entries")
	now := strconv.FormatInt(time.Now().Unix(), 10)

	scenarios := []struct {
		name   string
		params url.Values
	}{
		{"item without ID", url.Values{"mark": {"item"}, "as": {"read"}}},
		{
			"item with ID 0",
			url.Values{"mark": {"item"}, "as": {"read"}, "id": {"0"}},
		},
		{
			"item with a negative ID",
			url.Values{"mark": {"item"}, "as": {"read"}, "id": {"-1"}},
		},
		{
			"item with an invalid ID",
			url.Values{"mark": {"item"}, "as": {"read"}, "id": {"invalid"}},
		},
		{
			"feed without ID",
			url.Values{"mark": {"feed"}, "as": {"read"}, "before": {now}},
		},
		{
			"feed with ID 0",
			url.Values{
				"mark":   {"feed"},
				"as":     {"read"},
				"id":     {"0"},
				"before": {now},
			},
		},
		{
			"feed with a negative ID",
			url.Values{
				"mark":   {"feed"},
				"as":     {"read"},
				"id":     {"-1"},
				"before": {now},
			},
		},
		{
			"feed with an invalid ID",
			url.Values{
				"mark":   {"feed"},
				"as":     {"read"},
				"id":     {"invalid"},
				"before": {now},
			},
		},
		{
			"group without ID",
			url.Values{"mark": {"group"}, "as": {"read"}, "before": {now}},
		},
		{
			"group with a negative ID",
			url.Values{
				"mark":   {"group"},
				"as":     {"read"},
				"id":     {"-1"},
				"before": {now},
			},
		},
		{
			"group with an invalid ID",
			url.Values{
				"mark":   {"group"},
				"as":     {"read"},
				"id":     {"invalid"},
				"before": {now},
			},
		},
	}

	fv := self.fever(t)

	for _, scenario := range scenarios {
		require.True(t, t.Run(scenario.name, func(t *testing.T) {
			// Fever has no error response: the request gets the authenticated
			// response and changes nothing.
			var result fever.BaseResponse
			fv.PostJSON(t, scenario.params, &result)

			for i, entry := range self.feedEntries(t, feedID) {
				require.Equal(t, entries[i], entry, "Unexpected item %d", i)
			}
		}), "%s failed", scenario.name)
	}
}

func (self *TestSuite) TestFever_usersCannotReadOther(t *testing.T) {
	feedID := self.createFeed(t)
	entries := self.feedEntries(t, feedID)
	require.GreaterOrEqual(t, len(entries), 3, "expected more feed entries")

	intruder, otherClient := self.makeRandomUser(t)
	t.Cleanup(func() {
		t.Helper()
		require.NoError(t, self.admin.DeleteUser(intruder.ID))
	})
	intruder, fv := self.feverUser(t, intruder, otherClient)

	itemScenarios := []struct {
		name   string
		params url.Values
	}{
		{"oldest items", nil},
		{"most recent items", url.Values{"max_id": {"0"}}},
		{
			"items with the IDs of the other user",
			url.Values{"with_ids": {fever.JointItemIDs(entries[:3].IDs())}},
		},
	}

	for _, scenario := range itemScenarios {
		t.Run(scenario.name, func(t *testing.T) {
			query := url.Values{"items": {""}}
			maps.Copy(query, scenario.params)

			var result fever.ItemsResponse
			fv.GetJSON(t, query, &result)
			assert.Zero(t, result.Total, "Expected no item")
			assert.Empty(t, result.Items, "Expected no item")
		})
	}

	t.Run("unread item IDs", func(t *testing.T) {
		var result fever.UnreadResponse
		fv.GetJSON(t, url.Values{"unread_item_ids": {""}}, &result)
		assert.Empty(t, result.ItemIDs, "Expected no unread item")
	})

	t.Run("saved item IDs", func(t *testing.T) {
		var result fever.SavedResponse
		fv.GetJSON(t, url.Values{"saved_item_ids": {""}}, &result)
		assert.Empty(t, result.ItemIDs, "Expected no saved item")
	})

	t.Run("feeds", func(t *testing.T) {
		var result fever.FeedsResponse
		fv.GetJSON(t, url.Values{"feeds": {""}}, &result)
		assert.Empty(t, result.Feeds, "Expected no feeds")
		assert.Empty(t, result.FeedsGroups, "Expected no feeds_groups")
	})

	t.Run("groups", func(t *testing.T) {
		categories := R(t).NoError2(otherClient.Categories())

		expected := make([]fever.Group, len(categories))
		for i, category := range categories {
			expected[i] = fever.Group{ID: category.ID, Title: category.Title}
		}

		var result fever.GroupsResponse
		fv.GetJSON(t, url.Values{"groups": {""}}, &result)
		assert.Equal(t, expected, result.Groups, "Unexpected groups")
		assert.Empty(t, result.FeedsGroups, "Expected no feeds_groups")
	})

	t.Run("favicons", func(t *testing.T) {
		var result fever.FaviconsResponse
		fv.GetJSON(t, url.Values{"favicons": {""}}, &result)
		assert.Empty(t, result.Favicons, "Expected no favicons")
	})
}

func (self *TestSuite) TestFever_usersCannotChangeOther(t *testing.T) {
	feedID := self.createFeed(t)
	feed := R(t).NoError2(self.client.Feed(feedID))

	entries := self.feedEntries(t, feedID)
	require.GreaterOrEqual(t, len(entries), 2, "expected more feed entries")
	now := time.Now().Unix()

	ids := entries.IDs()
	require.NoError(t, self.client.UpdateEntriesStarred(ids[1:2], true))

	entries = self.feedEntries(t, feedID)
	require.GreaterOrEqual(t, len(entries), 2, "expected more feed entries")
	ids = entries.IDs()

	intruder, otherClient := self.makeRandomUser(t)
	t.Cleanup(func() {
		t.Helper()
		require.NoError(t, self.admin.DeleteUser(intruder.ID))
	})
	intruder, fv := self.feverUser(t, intruder, otherClient)

	scenarios := []struct {
		name string
		send func(t *testing.T)
	}{
		{
			"mark an item as read",
			func(t *testing.T) { fv.MarkItem(t, ids[0], "read") },
		},
		{
			"mark an item as saved",
			func(t *testing.T) { fv.MarkItem(t, ids[0], "saved") },
		},
		{
			"mark a saved item as unsaved",
			func(t *testing.T) { fv.MarkItem(t, ids[1], "unsaved") },
		},
		{
			"mark the feed as read",
			func(t *testing.T) { fv.MarkRead(t, "feed", feedID, now) },
		},
		{
			"mark the group as read",
			func(t *testing.T) { fv.MarkRead(t, "group", feed.Category.ID, now) },
		},
		{
			"mark all items as read before now",
			func(t *testing.T) { fv.MarkRead(t, "group", 0, now) },
		},
		{
			"mark all items as read",
			func(t *testing.T) { fv.MarkRead(t, "group", 0, 0) },
		},
	}

	// The scenarios share the data of the owner, so the first change stops the
	// test.
	for _, scenario := range scenarios {
		require.True(t, t.Run(scenario.name, func(t *testing.T) {
			scenario.send(t)

			for i, entry := range self.feedEntries(t, feedID) {
				require.Equal(t, entries[i], entry, "Unexpected item %d", i)
			}
		}), "test failed")
	}
}
