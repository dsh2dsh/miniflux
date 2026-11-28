//go:build e2e

package e2e

import (
	"encoding/json/v2"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// googleReader calls the Google Reader API. It sends no credentials when token
// is empty.
type googleReader struct {
	BaseURL string
	Token   string
}

// Get sends a GET request with the token in the Authorization header.
func (self *googleReader) Get(t *testing.T, path string, query url.Values) (int,
	[]byte,
) {
	t.Helper()

	request, err := http.NewRequest(http.MethodGet,
		self.BaseURL+path+"?"+query.Encode(), nil)
	require.NoError(t, err)

	if self.Token != "" {
		request.Header.Set("Authorization", "GoogleLogin auth="+self.Token)
	}
	return self.Send(t, request)
}

// Post sends a form with the token in the T field.
func (self *googleReader) Post(t *testing.T, path string, form url.Values) (int,
	[]byte,
) {
	t.Helper()

	values := url.Values{}
	maps.Copy(values, form)
	if self.Token != "" {
		values.Set("T", self.Token)
	}

	request, err := http.NewRequest(http.MethodPost, self.BaseURL+path,
		strings.NewReader(values.Encode()))
	require.NoError(t, err)

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if self.Token != "" {
		request.Header.Set("Authorization", "GoogleLogin auth="+self.Token)
	}
	return self.Send(t, request)
}

// GetJSON sends a GET request with output=json and decodes the successful
// response into result.
func (self *googleReader) GetJSON(t *testing.T, path string, query url.Values,
	result any,
) {
	t.Helper()

	values := url.Values{"output": {"json"}}
	maps.Copy(values, query)
	status, body := self.Get(t, path, values)
	self.decodeJSON(t, status, body, result)
}

// PostJSON sends a form with output=json and decodes the successful response
// into result.
func (self *googleReader) PostJSON(t *testing.T, path string, form url.Values,
	result any,
) {
	t.Helper()

	values := url.Values{"output": {"json"}}
	maps.Copy(values, form)
	status, body := self.Post(t, path, values)
	self.decodeJSON(t, status, body, result)
}

func (self *googleReader) Send(t *testing.T, request *http.Request) (int,
	[]byte,
) {
	t.Helper()

	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	require.NotNil(t, response)
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, body
}

func (self *googleReader) decodeJSON(t *testing.T, status int, body []byte,
	result any,
) {
	t.Helper()

	require.Equal(t, http.StatusOK, status, "Expected status 200")
	require.NoError(t, json.Unmarshal(body, result),
		"Unable to decode %s", body)
}

func (self *googleReader) PostOK(t *testing.T, path string, form url.Values) {
	t.Helper()

	status, body := self.Post(t, path, form)
	require.Equal(t, http.StatusOK, status,
		"POST %s %v: expected status 200", path, form)
	require.Equal(t, "OK", string(body),
		`POST %s %v: expected body "OK"`, path, form)
}
