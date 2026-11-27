//go:build e2e

package e2e

import (
	"net/http"
	"net/url"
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

func (self *TestSuite) TestGoogle_ClientLogin_ok(t *testing.T) {
	self.googleReader(t)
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
