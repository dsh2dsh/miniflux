//go:build e2e

package e2e

import (
	"cmp"
	"encoding/json/v2"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"miniflux.app/v2/internal/fever"
)

// feverAPIVersion is the API version that every Fever response reports.
const feverAPIVersion = 3

// feverClient calls the Fever API. It sends no API key when apiKey is empty.
//
// Like Fever clients, it always calls the endpoint with the api parameter,
// which has no value.
type feverClient struct {
	BaseURL string
	Token   string
}

// Get sends a GET request with the API key and the parameters in the query string.
func (self *feverClient) Get(t *testing.T, query url.Values) (int, []byte) {
	t.Helper()

	return self.getRawQuery(t, self.withAPIKey(query).Encode())
}

// getRawQuery sends a GET request with the given query string, without adding
// the API key. It sends selectors without a value, such as "groups" rather than
// "groups=", as Fever clients do.
func (self *feverClient) getRawQuery(t *testing.T, rawQuery string) (int,
	[]byte,
) {
	t.Helper()

	request, err := http.NewRequest(http.MethodGet, self.endpoint(rawQuery), nil)
	require.NoError(t, err)
	return self.send(t, request)
}

func (self *feverClient) endpoint(rawQuery string) string {
	if rawQuery == "" {
		return self.BaseURL + "/fever/?api"
	}
	return self.BaseURL + "/fever/?api&" + rawQuery
}

func (self *feverClient) send(t *testing.T, request *http.Request) (int,
	[]byte,
) {
	t.Helper()

	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, body
}

// withAPIKey returns a copy of the parameters with the API key of the client,
// when it has one.
func (self *feverClient) withAPIKey(params url.Values) url.Values {
	values := url.Values{}
	maps.Copy(values, params)

	if self.Token != "" {
		values.Set("api_key", self.Token)
	}
	return values
}

// Post sends a form with the API key and the parameters in the request body.
func (self *feverClient) Post(t *testing.T, form url.Values) (int, []byte) {
	t.Helper()

	return self.PostWithQuery(t, nil, form)
}

// PostWithQuery sends a form with the API key in the request body and the query
// parameters in the URL. Fever clients send read requests this way: the
// selector in the URL, the API key as POST data.
func (self *feverClient) PostWithQuery(t *testing.T, query, form url.Values,
) (int, []byte) {
	t.Helper()

	body := strings.NewReader(self.withAPIKey(form).Encode())
	request, err := http.NewRequest(http.MethodPost,
		self.endpoint(query.Encode()), body)
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return self.send(t, request)
}

// GetJSON sends a GET request and decodes the authenticated response into result.
func (self *feverClient) GetJSON(t *testing.T, query url.Values, result any) {
	t.Helper()

	status, body := self.Get(t, query)
	self.decodeAuthenticatedJSON(t, status, body, result)
}

// decodeAuthenticatedJSON decodes a successful response into result, and fails
// the test unless the response reports the Fever API version and a successful
// authentication.
func (self *feverClient) decodeAuthenticatedJSON(t *testing.T, status int,
	body []byte, result any,
) {
	t.Helper()

	var base fever.BaseResponse
	self.decodeJSON(t, status, body, &base)
	require.Equal(t, feverAPIVersion, base.Version,
		"Expected an response for API version %d", feverAPIVersion)
	require.Equal(t, 1, base.Authenticated, "Expected an authenticated response")
	self.decodeJSON(t, status, body, result)
}

func (self *feverClient) decodeJSON(t *testing.T, status int, body []byte,
	result any,
) {
	t.Helper()

	require.Equal(t, http.StatusOK, status, "Expected status 200")
	require.NoError(t, json.Unmarshal(body, result), "Unable to decode %s", body)
}

// PostJSON sends a form and decodes the authenticated response into result.
func (self *feverClient) PostJSON(t *testing.T, form url.Values, result any) {
	t.Helper()

	status, body := self.Post(t, form)
	self.decodeAuthenticatedJSON(t, status, body, result)
}

// RequireAuthFailure fails the test unless the response is the Fever authentication failure:
// HTTP 200, because Fever clients only look at the auth member, with auth set to 0.
func (self *feverClient) RequireAuthFailure(t *testing.T, status int,
	body []byte,
) {
	t.Helper()

	var result fever.BaseResponse
	self.decodeJSON(t, status, body, &result)
	require.Equal(t, feverAPIVersion, result.Version,
		"Expected an failure for API version %d", feverAPIVersion)
	require.Zero(t, result.Authenticated, "Expected an authenticated failure")
}

// MarkItem sends a mark=item request with the given sender and requires the
// authenticated response. An empty as is left out of the request.
func (self *feverClient) MarkItem(t *testing.T, entryID int64, as string) {
	t.Helper()

	params := url.Values{
		"mark": {"item"},
		"id":   {strconv.FormatInt(entryID, 10)},
	}
	if as != "" {
		params.Set("as", as)
	}

	var result fever.BaseResponse
	self.GetJSON(t, params, &result)
}

// MarkRead sends a mark=feed or mark=group request as POST data and requires
// the authenticated response. A zero before is left out of the request.
func (self *feverClient) MarkRead(t *testing.T, mark string, id,
	before int64,
) {
	t.Helper()

	params := url.Values{
		"mark": {mark},
		"as":   {"read"},
		"id":   {strconv.FormatInt(id, 10)},
	}

	if before != 0 {
		params.Set("before", strconv.FormatInt(before, 10))
	}

	var result fever.BaseResponse
	self.PostJSON(t, params, &result)
}

func joinFeverIDsLike(stringIDs string, ids []int64) string {
	order := make(map[int64]int)
	for i, id := range fever.ParseItemIDs(stringIDs) {
		order[id] = i
	}

	ids = slices.Clone(ids)
	slices.SortFunc(ids, func(a, b int64) int {
		orderA, okA := order[a]
		orderB, okB := order[b]

		switch {
		case !okA && !okB:
			return cmp.Compare(a, b)
		case !okA:
			return 1
		case !okB:
			return -1
		}
		return cmp.Compare(orderA, orderB)
	})
	return fever.JointItemIDs(ids)
}
