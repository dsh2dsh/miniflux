//go:build e2e

package e2e

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"miniflux.app/v2/internal/client"
	"miniflux.app/v2/internal/model"
)

type wrapT struct {
	t *testing.T
}

func R(t *testing.T) wrapT {
	return wrapT{t}
}

func (self wrapT) NoError2[T any](resp T, err error) T {
	self.t.Helper()
	require.NoError(self.t, err)
	require.NotNil(self.t, resp)
	return resp
}

type TestSuite struct {
	cfg   *integrationConfig
	admin *client.Client

	user   *model.User
	client *client.Client

	configured bool
}

func TestEndpointSuite(t *testing.T) {
	cfg := newIntegrationConfig(t)
	admin := client.NewClient(cfg.BaseURL, cfg.AdminAPIKey)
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
			testSuite.SetupTest(t)
			t.Cleanup(func() { testSuite.TearDownTest(t) })
			method.Func.Call([]reflect.Value{
				reflect.ValueOf(&testSuite),
				reflect.ValueOf(t),
			})
		})
	}
}

func (self *TestSuite) SetupTest(t *testing.T) {
	t.Helper()

	if self.configured {
		return
	}

	self.user, self.client = self.makeRandomUser(t)
	self.configured = true
}

func (self *TestSuite) makeRandomUser(t *testing.T) (*model.User,
	*client.Client,
) {
	t.Helper()

	username := self.cfg.RandomUsername()
	user := R(t).NoError2(
		self.admin.CreateUser(username, self.cfg.RegularPassword, false))
	require.Equal(t, username, user.Username, "Invalid username")

	apiKey := R(t).NoError2(self.admin.CreateUserAPIKey(
		self.withTimeout(t), user.ID, "e2e test API key"))
	require.NotEmpty(t, apiKey.Token, "Expected generated API token")

	client := client.NewClient(self.cfg.BaseURL, apiKey.Token)
	require.NotNil(t, client)
	return user, client
}

func (self *TestSuite) withTimeout(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), self.cfg.ClientTimeout)
	t.Cleanup(cancel)
	return ctx
}

func (self *TestSuite) TearDownTest(t *testing.T) {
	t.Helper()
	if !self.configured {
		return
	}

	if self.user != nil {
		require.NoError(t, self.admin.DeleteUser(self.user.ID))
		self.user = nil
		self.client = nil
	}
	self.configured = false
}

func (self *TestSuite) Run(t *testing.T, name string, f func(*testing.T)) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		self.SetupTest(t)
		f(t)
		self.TearDownTest(t)
	})
}

func (self *TestSuite) createFeed(t *testing.T) int64 {
	t.Helper()
	return self.createFeedWith(t, model.FeedCreationRequest{})
}

func (self *TestSuite) createFeedURL(t *testing.T, feedURL string,
	opts ...func(*model.FeedCreationRequest),
) (int64, string) {
	t.Helper()

	if feedURL == "" {
		feedURL = self.cfg.FeedURL
	} else {
		feedURL = self.makeFeedURL(t, feedURL).String()
	}

	r := model.FeedCreationRequest{FeedURL: feedURL}
	for _, fn := range opts {
		fn(&r)
	}
	return self.createFeedWith(t, r), feedURL
}

func (self *TestSuite) makeFeedURL(t *testing.T, p string) *url.URL {
	t.Helper()

	u, err := url.Parse(self.cfg.FeedURL)
	require.NoError(t, err)

	u2, err := url.Parse(p)
	require.NoError(t, err)
	return u.ResolveReference(u2)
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

	entries := self.feedEntries(t, feedID)
	i := slices.IndexFunc(entries, func(entry *model.Entry) bool {
		return entry.Status != model.EntryStatusRead
	})

	if !assert.Equal(t, -1, i) {
		entry := entries[i]
		t.Logf("Status for entry %d was %q instead of %q",
			entry.ID, entry.Status, model.EntryStatusRead)
	}
}

func (self *TestSuite) feedEntries(t *testing.T, feedID int64,
	opts ...func(f *client.Filter),
) model.Entries {
	t.Helper()

	var filter *client.Filter
	if len(opts) != 0 {
		filter = new(client.Filter)
		for _, fn := range opts {
			fn(filter)
		}
	}

	results, err := self.client.FeedEntries(feedID, filter)
	require.NoError(t, err)
	require.NotNil(t, results)

	entries := results.Entries
	t.Log("Got entries:", len(entries))
	return entries
}

func (self *TestSuite) createCategory(t *testing.T) *model.Category {
	t.Helper()
	return self.createCategoryName(t, "My category")
}

func (self *TestSuite) createCategoryName(t *testing.T, title string,
) *model.Category {
	t.Helper()
	category, err := self.client.CreateCategory(title)
	require.NoError(t, err)
	require.NotNil(t, category)
	require.Equal(t, title, category.Title, "unexpected category title")
	return category
}
