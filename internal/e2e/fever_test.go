//go:build e2e

package e2e

import (
	"encoding/json/jsontext"
	"net/url"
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
