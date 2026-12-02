//go:build e2e

package e2e

import (
	"encoding/json/jsontext"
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
		Token:   user.Integration().FeverToken,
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
	assert.Empty(t, result.FeedsGroups, "Expected an empty feeds_groups array")
}

func (self *TestSuite) TestFever_favicons(t *testing.T) {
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

	require.NoError(t, self.client.UpdateEntries(ids[0:1], model.EntryStatusRead))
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
