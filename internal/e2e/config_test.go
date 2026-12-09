//go:build e2e

package e2e

import (
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/caarlos0/env/v11"
	dotenv "github.com/dsh2dsh/expx-dotenv"
	"github.com/stretchr/testify/require"
)

type integrationConfig struct {
	BaseURL              string        `env:"TEST_MINIFLUX_BASE_URL,required"`
	AdminUsername        string        `env:"ADMIN_USERNAME,required"`
	AdminPassword        string        `env:"ADMIN_PASSWORD,required"`
	AdminAPIKey          string        `env:"ADMIN_API_KEY,required"`
	RegularUsername      string        `env:"TEST_MINIFLUX_REGULAR_USERNAME_PREFIX"`
	RegularPassword      string        `env:"TEST_MINIFLUX_REGULAR_PASSWORD"`
	GoogleReaderPassword string        `env:"TEST_MINIFLUX_GOOGLE_READER_PASSWORD"`
	FeverToken           string        `env:"TEST_MINIFLUX_FEVER_TOKEN"`
	FeedURL              string        `env:"TEST_MINIFLUX_FEED_URL"`
	FeedTitle            string        `env:"TEST_MINIFLUX_FEED_TITLE"`
	SubscriptionTitle    string        `env:"TEST_MINIFLUX_SUBSCRIPTION_TITLE"`
	WebsiteURL           string        `env:"TEST_MINIFLUX_WEBSITE_URL"`
	TestListenAddr       string        `env:"TEST_LISTEN_ADDR"`
	ClientTimeout        time.Duration `env:"TEST_CLIENT_TIMEOUT"`

	seq atomic.Int64
}

func newIntegrationConfig(t *testing.T) *integrationConfig {
	t.Helper()

	c := &integrationConfig{
		RegularUsername:      "regular_test_user",
		RegularPassword:      "regular_test_user_password",
		GoogleReaderPassword: "google_reader_test_password",
		FeverToken:           "fever_test_token",
		FeedURL:              "http://127.0.0.1:8000/feed.xml",
		FeedTitle:            "Miniflux",
		SubscriptionTitle:    "Miniflux",
		WebsiteURL:           "http://127.0.0.1:8000",
		TestListenAddr:       "127.0.0.1:8000",
		ClientTimeout:        10 * time.Second,
	}

	err := dotenv.New().Load(func() error { return env.Parse(c) })
	require.NoError(t, err)
	return c
}

func (self *integrationConfig) RandomUsername() string {
	return self.RegularUsername + "_" + strconv.FormatInt(self.seq.Add(1), 16)
}
