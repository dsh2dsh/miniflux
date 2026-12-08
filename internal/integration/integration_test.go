// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package integration

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/model"
)

func TestSendEntryLogsLinkwardenCollectionID(t *testing.T) {
	var buf bytes.Buffer
	handler := slog.NewJSONHandler(&buf, nil)
	logger := slog.New(handler)
	prev := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(prev)

	entry := &model.Entry{ID: 52, URL: "https://example.org/test.html", Title: "Test"}
	coll := int64(12345)
	user := model.User{
		ID: 1,
		Extra: model.UserExtra{
			Integration: model.Integration{
				LinkwardenEnabled:      true,
				LinkwardenCollectionID: &coll,
				LinkwardenURL:          "",
				LinkwardenAPIKey:       "",
			},
		},
	}

	SendEntry(t.Context(), entry, &user)

	out := buf.String()
	if !strings.Contains(out, `"collection_id":12345`) {
		t.Fatalf("expected collection_id in logs; got: %s", out)
	}
}

func TestSendEntryLogsLinkwardenWithoutCollectionID(t *testing.T) {
	var buf bytes.Buffer
	handler := slog.NewJSONHandler(&buf, nil)
	logger := slog.New(handler)
	prev := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(prev)

	entry := &model.Entry{ID: 52, URL: "https://example.org/test.html", Title: "Test"}
	user := model.User{
		ID: 1,
		Extra: model.UserExtra{
			Integration: model.Integration{
				LinkwardenEnabled: true,
				LinkwardenURL:     "",
				LinkwardenAPIKey:  "",
			},
		},
	}

	SendEntry(t.Context(), entry, &user)

	out := buf.String()
	if strings.Contains(out, "collection_id") {
		t.Fatalf("did not expect collection_id in logs; got: %s", out)
	}
}

func TestPushEntriesRoutesGotifyPerFeed(t *testing.T) {
	t.Setenv("INTEGRATION_ALLOW_PRIVATE_NETWORKS", "1")
	t.Setenv("RATE_LIMIT_PER_SERVER", "0")
	require.NoError(t, config.Load(""))

	tests := []struct {
		name         string
		enabled      bool
		feed         model.Feed
		defaultToken string
		want         string
	}{
		{
			name:         "account default",
			enabled:      true,
			feed:         model.Feed{Extra: model.FeedExtra{GotifyEnabled: true}},
			defaultToken: "default",
			want:         "default",
		},
		{
			name:    "feed override",
			enabled: true,
			feed: model.Feed{
				Extra: model.FeedExtra{
					GotifyEnabled: true,
					GotifyToken:   "feed",
				},
			},
			defaultToken: "default",
			want:         "feed",
		},
		{
			name:    "feed token without an account default",
			enabled: true,
			feed: model.Feed{
				Extra: model.FeedExtra{
					GotifyEnabled: true,
					GotifyToken:   "feed",
				},
			},
			want: "feed",
		},
		{
			name:    "no token configured",
			enabled: true,
			feed:    model.Feed{Extra: model.FeedExtra{GotifyEnabled: true}},
		},
		{
			name:         "feed off with account fallback",
			enabled:      true,
			defaultToken: "default",
		},
		{
			name:         "feed off with an override",
			enabled:      true,
			feed:         model.Feed{Extra: model.FeedExtra{GotifyToken: "feed"}},
			defaultToken: "default",
		},
		{
			name: "integration disabled",
			feed: model.Feed{
				Extra: model.FeedExtra{
					GotifyEnabled: true,
					GotifyToken:   "feed",
				},
			},
		},
	}

	tokens := make(chan string, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokens <- r.Header.Get("X-Gotify-Key")
		w.Write([]byte(`{"id":1}`))
	}))
	t.Cleanup(server.Close)

	entries := model.Entries{&model.Entry{Title: "Example", URL: "https://example.org/post"}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user := model.User{
				Extra: model.UserExtra{
					Integration: model.Integration{
						GotifyEnabled: tt.enabled,
						GotifyURL:     server.URL,
						GotifyToken:   tt.defaultToken,
					},
				},
			}

			PushEntries(t.Context(), &tt.feed, entries, &user)

			select {
			case sent := <-tokens:
				if tt.want == "" || sent != tt.want {
					t.Fatalf("unexpected Gotify request: token = %q, want %q", sent, tt.want)
				}
			default:
				if tt.want != "" {
					t.Fatalf("no Gotify request sent with token %q", tt.want)
				}
			}
			if len(tokens) != 0 {
				t.Fatal("sent more than one message")
			}
		})
	}
}
