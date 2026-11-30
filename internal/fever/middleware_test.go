package fever

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMiddlewareRejectsMissingAPIKey(t *testing.T) {
	newPostRequest := func(body string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/fever/?api", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return r
	}

	scenarios := []struct {
		name    string
		request *http.Request
	}{
		{
			"GET without api_key",
			httptest.NewRequest(http.MethodGet, "/fever/?api&groups", nil),
		},
		{
			"GET with an empty api_key",
			httptest.NewRequest(http.MethodGet, "/fever/?api&groups&api_key=", nil),
		},
		{
			"POST without api_key",
			newPostRequest("mark=item&as=read&id=1"),
		},
		{
			"POST with an empty api_key",
			newPostRequest("api_key=&mark=item&as=read&id=1"),
		},
	}

	var nextCalled bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
	})

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			nextCalled = false

			recorder := httptest.NewRecorder()
			requestUser(next).ServeHTTP(recorder, scenario.request)
			require.Equal(t, http.StatusOK, recorder.Code)
			require.False(t, nextCalled, "next handler should not be called")

			var result BaseResponse
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &result),
				"Unable to decode %s", recorder.Body.Bytes())
			assert.Equal(t, 3, result.Version,
				"Expected an failure for API version 3")
			assert.Zero(t, result.Authenticated, "Expected an authenticated failure")
		})
	}
}
