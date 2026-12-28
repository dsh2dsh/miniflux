// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package subscription

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/reader/fetcher"
)

func TestFindYoutubeFeed(t *testing.T) {
	type testResult struct {
		websiteURL     string
		feedURLs       []string
		discoveryError bool
	}

	scenarios := []testResult{
		// Video URL
		{
			websiteURL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
			feedURLs:   []string{},
		},
		// Video URL with position argument
		{
			websiteURL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=1",
			feedURLs:   []string{},
		},
		// Video URL with position argument
		{
			websiteURL: "https://www.youtube.com/watch?t=1&v=dQw4w9WgXcQ",
			feedURLs:   []string{},
		},
		// Channel URL
		{
			websiteURL: "https://www.youtube.com/channel/UC-Qj80avWItNRjkZ41rzHyw",
			feedURLs: []string{
				"https://www.youtube.com/feeds/videos.xml?channel_id=UC-Qj80avWItNRjkZ41rzHyw",
				"https://www.youtube.com/feeds/videos.xml?playlist_id=UULF-Qj80avWItNRjkZ41rzHyw",
				"https://www.youtube.com/feeds/videos.xml?playlist_id=UUSH-Qj80avWItNRjkZ41rzHyw",
				"https://www.youtube.com/feeds/videos.xml?playlist_id=UULV-Qj80avWItNRjkZ41rzHyw",
			},
		},
		// Channel URL with name
		{
			websiteURL: "https://www.youtube.com/@ABCDEFG",
			feedURLs:   []string{},
		},
		// Playlist URL
		{
			websiteURL: "https://www.youtube.com/playlist?list=PLOOwEPgFWm_NHcQd9aCi5JXWASHO_n5uR",
			feedURLs:   []string{"https://www.youtube.com/feeds/videos.xml?playlist_id=PLOOwEPgFWm_NHcQd9aCi5JXWASHO_n5uR"},
		},
		// Playlist URL with video ID
		{
			websiteURL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ&list=PLOOwEPgFWm_N42HlCLhqyJ0ZBWr5K1QDM",
			feedURLs:   []string{"https://www.youtube.com/feeds/videos.xml?playlist_id=PLOOwEPgFWm_N42HlCLhqyJ0ZBWr5K1QDM"},
		},
		// Playlist URL with video ID and index argument
		{
			websiteURL: "https://www.youtube.com/watch?v=6IutBmRJNLk&list=PLOOwEPgFWm_NHcQd9aCi5JXWASHO_n5uR&index=4",
			feedURLs:   []string{"https://www.youtube.com/feeds/videos.xml?playlist_id=PLOOwEPgFWm_NHcQd9aCi5JXWASHO_n5uR"},
		},
		// Empty playlist ID parameter
		{
			websiteURL: "https://www.youtube.com/playlist?list=",
			feedURLs:   []string{},
		},
		// Non-Youtube URL
		{
			websiteURL: "https://www.example.com/channel/UC-Qj80avWItNRjkZ41rzHyw",
			feedURLs:   []string{},
		},
		// Invalid URL
		{
			websiteURL:     "https://example|org/",
			feedURLs:       []string{},
			discoveryError: true,
		},
	}

	log := logging.FromContext(t.Context())
	for _, scenario := range scenarios {
		subscriptions, localizedError := NewSubscriptionFinder().findSubscriptionsFromYouTube(log, scenario.websiteURL)
		if scenario.discoveryError {
			if localizedError == nil {
				t.Fatalf(`Parsing an invalid URL should return an error`)
			}
		}

		if len(scenario.feedURLs) == 0 {
			if len(subscriptions) > 0 {
				t.Fatalf(`Parsing an invalid URL should not return any subscription: %q -> %v`, scenario.websiteURL, subscriptions)
			}
		} else {
			if localizedError != nil {
				t.Fatalf(`Parsing a correctly formatted YouTube playlist or channel page should not return any error: %v`, localizedError)
			}

			if len(subscriptions) != len(scenario.feedURLs) {
				t.Fatalf(`Incorrect number of subscriptions returned, expected %d, got %d`, len(scenario.feedURLs), len(subscriptions))
			}

			for i := range scenario.feedURLs {
				if subscriptions[i].URL != scenario.feedURLs[i] {
					t.Errorf(`Unexpected feed, got %s, instead of %s`, subscriptions[i].URL, scenario.feedURLs[i])
				}
			}
		}
	}
}

func TestParseWebPageWithRssFeed(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link href="http://example.org/rss" rel="alternate" type="application/rss+xml" title="Some Title">
		</head>
		<body>
		</body>
	</html>`

	subscriptions, err := NewSubscriptionFinder().findSubscriptionsFromWebPage("http://example.org/", "text/html", []byte(htmlPage))
	if err != nil {
		t.Fatalf(`Parsing a correctly formatted HTML page should not return any error: %v`, err)
	}

	if len(subscriptions) != 1 {
		t.Fatal(`Incorrect number of subscriptions returned`)
	}

	if subscriptions[0].Title != "Some Title" {
		t.Errorf(`Incorrect subscription title: %q`, subscriptions[0].Title)
	}

	if subscriptions[0].URL != "http://example.org/rss" {
		t.Errorf(`Incorrect subscription URL: %q`, subscriptions[0].URL)
	}
}

func TestParseWebPageWithAtomFeed(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link href="http://example.org/atom.xml" rel="alternate" type="application/atom+xml" title="Some Title">
		</head>
		<body>
		</body>
	</html>`

	subscriptions, err := NewSubscriptionFinder().findSubscriptionsFromWebPage("http://example.org/", "text/html", []byte(htmlPage))
	if err != nil {
		t.Fatalf(`Parsing a correctly formatted HTML page should not return any error: %v`, err)
	}

	if len(subscriptions) != 1 {
		t.Fatal(`Incorrect number of subscriptions returned`)
	}

	if subscriptions[0].Title != "Some Title" {
		t.Errorf(`Incorrect subscription title: %q`, subscriptions[0].Title)
	}

	if subscriptions[0].URL != "http://example.org/atom.xml" {
		t.Errorf(`Incorrect subscription URL: %q`, subscriptions[0].URL)
	}
}

func TestParseWebPageWithJSONFeed(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link href="http://example.org/feed.json" rel="alternate" type="application/feed+json" title="Some Title">
		</head>
		<body>
		</body>
	</html>`

	subscriptions, err := NewSubscriptionFinder().findSubscriptionsFromWebPage("http://example.org/", "text/html", []byte(htmlPage))
	if err != nil {
		t.Fatalf(`Parsing a correctly formatted HTML page should not return any error: %v`, err)
	}

	if len(subscriptions) != 1 {
		t.Fatal(`Incorrect number of subscriptions returned`)
	}

	if subscriptions[0].Title != "Some Title" {
		t.Errorf(`Incorrect subscription title: %q`, subscriptions[0].Title)
	}

	if subscriptions[0].URL != "http://example.org/feed.json" {
		t.Errorf(`Incorrect subscription URL: %q`, subscriptions[0].URL)
	}
}

func TestParseWebPageWithOldJSONFeedMimeType(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link href="http://example.org/feed.json" rel="alternate" type="application/json" title="Some Title">
		</head>
		<body>
		</body>
	</html>`

	subscriptions, err := NewSubscriptionFinder().findSubscriptionsFromWebPage("http://example.org/", "text/html", []byte(htmlPage))
	if err != nil {
		t.Fatalf(`Parsing a correctly formatted HTML page should not return any error: %v`, err)
	}

	if len(subscriptions) != 1 {
		t.Fatal(`Incorrect number of subscriptions returned`)
	}

	if subscriptions[0].Title != "Some Title" {
		t.Errorf(`Incorrect subscription title: %q`, subscriptions[0].Title)
	}

	if subscriptions[0].URL != "http://example.org/feed.json" {
		t.Errorf(`Incorrect subscription URL: %q`, subscriptions[0].URL)
	}
}

func TestParseWebPageWithRelativeFeedURL(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link href="/feed.json" rel="alternate" type="application/feed+json" title="Some Title">
		</head>
		<body>
		</body>
	</html>`

	subscriptions, err := NewSubscriptionFinder().findSubscriptionsFromWebPage("http://example.org/", "text/html", []byte(htmlPage))
	if err != nil {
		t.Fatalf(`Parsing a correctly formatted HTML page should not return any error: %v`, err)
	}

	if len(subscriptions) != 1 {
		t.Fatal(`Incorrect number of subscriptions returned`)
	}

	if subscriptions[0].Title != "Some Title" {
		t.Errorf(`Incorrect subscription title: %q`, subscriptions[0].Title)
	}

	if subscriptions[0].URL != "http://example.org/feed.json" {
		t.Errorf(`Incorrect subscription URL: %q`, subscriptions[0].URL)
	}
}

func TestParseWebPageWithEmptyTitle(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link href="/feed.json" rel="alternate" type="application/feed+json">
		</head>
		<body>
		</body>
	</html>`

	subscriptions, err := NewSubscriptionFinder().findSubscriptionsFromWebPage("http://example.org/", "text/html", []byte(htmlPage))
	if err != nil {
		t.Fatalf(`Parsing a correctly formatted HTML page should not return any error: %v`, err)
	}

	if len(subscriptions) != 1 {
		t.Fatal(`Incorrect number of subscriptions returned`)
	}

	if subscriptions[0].Title != "http://example.org/feed.json" {
		t.Errorf(`Incorrect subscription title: %q`, subscriptions[0].Title)
	}

	if subscriptions[0].URL != "http://example.org/feed.json" {
		t.Errorf(`Incorrect subscription URL: %q`, subscriptions[0].URL)
	}
}

func TestParseWebPageWithMultipleFeeds(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link href="http://example.org/atom.xml" rel="alternate" type="application/atom+xml" title="Atom Feed">
			<link href="http://example.org/feed.json" rel="alternate" type="application/json" title="JSON Feed">
		</head>
		<body>
		</body>
	</html>`

	subscriptions, err := NewSubscriptionFinder().findSubscriptionsFromWebPage("http://example.org/", "text/html", []byte(htmlPage))
	if err != nil {
		t.Fatalf(`Parsing a correctly formatted HTML page should not return any error: %v`, err)
	}

	if len(subscriptions) != 2 {
		t.Fatal(`Incorrect number of subscriptions returned`)
	}
}

func TestParseWebPageWithDuplicatedFeeds(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link href="http://example.org/feed.xml" rel="alternate" type="application/rss+xml" title="Feed A">
			<link href="http://example.org/feed.xml" rel="alternate" type="application/rss+xml" title="Feed B">
		</head>
		<body>
		</body>
	</html>`

	subscriptions, err := NewSubscriptionFinder().findSubscriptionsFromWebPage("http://example.org/", "text/html", []byte(htmlPage))
	if err != nil {
		t.Fatalf(`Parsing a correctly formatted HTML page should not return any error: %v`, err)
	}

	if len(subscriptions) != 1 {
		t.Fatal(`Incorrect number of subscriptions returned`)
	}

	if subscriptions[0].Title != "Feed A" {
		t.Errorf(`Incorrect subscription title: %q`, subscriptions[0].Title)
	}

	if subscriptions[0].URL != "http://example.org/feed.xml" {
		t.Errorf(`Incorrect subscription URL: %q`, subscriptions[0].URL)
	}
}

func TestParseWebPageWithEmptyFeedURL(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link href rel="alternate" type="application/feed+json" title="Some Title">
		</head>
		<body>
		</body>
	</html>`

	subscriptions, err := NewSubscriptionFinder().findSubscriptionsFromWebPage("http://example.org/", "text/html", []byte(htmlPage))
	if err != nil {
		t.Fatalf(`Parsing a correctly formatted HTML page should not return any error: %v`, err)
	}

	if len(subscriptions) != 0 {
		t.Fatal(`Incorrect number of subscriptions returned`)
	}
}

func TestParseWebPageWithNoHref(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link rel="alternate" type="application/feed+json" title="Some Title">
		</head>
		<body>
		</body>
	</html>`

	subscriptions, err := NewSubscriptionFinder().findSubscriptionsFromWebPage("http://example.org/", "text/html", []byte(htmlPage))
	if err != nil {
		t.Fatalf(`Parsing a correctly formatted HTML page should not return any error: %v`, err)
	}

	if len(subscriptions) != 0 {
		t.Fatal(`Incorrect number of subscriptions returned`)
	}
}

func TestFindCanonicalURL(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
			<link rel="canonical" href="https://example.org/canonical-page">
		</head>
		<body>
		</body>
	</html>`

	canonicalURL := NewSubscriptionFinder().findCanonicalURL("https://example.org/page", "text/html", []byte(htmlPage))
	if canonicalURL != "https://example.org/canonical-page" {
		t.Errorf(`Unexpected canonical URL, got %q, expected %q`, canonicalURL, "https://example.org/canonical-page")
	}
}

func TestFindCanonicalURLNotFound(t *testing.T) {
	htmlPage := `
	<!doctype html>
	<html>
		<head>
		</head>
		<body>
		</body>
	</html>`

	canonicalURL := NewSubscriptionFinder().findCanonicalURL("https://example.org/page", "text/html", []byte(htmlPage))
	if canonicalURL != "https://example.org/page" {
		t.Errorf(`Expected effective URL when canonical not found, got %q`, canonicalURL)
	}
}

func TestFindGitHubFeed(t *testing.T) {
	tests := []struct {
		websiteURL     string
		feedURLs       []string
		discoveryError bool
	}{
		// User profile.
		{
			websiteURL: "https://github.com/jvoisin",
			feedURLs:   []string{"https://github.com/jvoisin.atom"},
		},
		// Organization profile.
		{
			websiteURL: "https://github.com/miniflux",
			feedURLs:   []string{"https://github.com/miniflux.atom"},
		},
		// User profile with a trailing slash.
		{
			websiteURL: "https://github.com/jvoisin/",
			feedURLs:   []string{"https://github.com/jvoisin.atom"},
		},
		// User profile served from the www subdomain.
		{
			websiteURL: "https://www.github.com/jvoisin",
			feedURLs:   []string{"https://github.com/jvoisin.atom"},
		},
		// Repository.
		{
			websiteURL: "https://github.com/miniflux/v2",
			feedURLs: []string{
				"https://github.com/miniflux/v2/commits.atom",
				"https://github.com/miniflux/v2/releases.atom",
				"https://github.com/miniflux/v2/tags.atom",
			},
		},
		// Repository with a trailing slash.
		{
			websiteURL: "https://github.com/miniflux/v2/",
			feedURLs: []string{
				"https://github.com/miniflux/v2/commits.atom",
				"https://github.com/miniflux/v2/releases.atom",
				"https://github.com/miniflux/v2/tags.atom",
			},
		},
		// Deeper repository URL (e.g. a specific file or subpage) has no
		// dedicated feed.
		{
			websiteURL: "https://github.com/miniflux/v2/blob/main/README.md",
			feedURLs:   []string{},
		},
		// Arbitrary deep path that does not map to a repository has no feed.
		{
			websiteURL: "https://github.com/jvoisin/mat2/test/something/wrong/lol",
			feedURLs:   []string{},
		},
		// GitHub root page has no feed.
		{
			websiteURL: "https://github.com/",
			feedURLs:   []string{},
		},
		{
			websiteURL: "https://github.com",
			feedURLs:   []string{},
		},
		// Non-GitHub URL.
		{
			websiteURL: "https://example.org/jvoisin",
			feedURLs:   []string{},
		},
		// A domain that merely ends with github.com must not be treated as GitHub.
		{
			websiteURL: "https://notgithub.com/jvoisin",
			feedURLs:   []string{},
		},
		// Invalid URL.
		{
			websiteURL:     "https://github|com/",
			feedURLs:       []string{},
			discoveryError: true,
		},
	}

	log := logging.FromContext(t.Context())
	for i, tt := range tests {
		name := "test-" + strconv.Itoa(i+1)
		t.Run(name, func(t *testing.T) {
			subscriptions, lerr := NewSubscriptionFinder().
				findSubscriptionsFromGitHub(log, tt.websiteURL)
			if tt.discoveryError {
				require.NotNil(t, lerr,
					"Parsing an invalid URL should return an error: %s", tt.websiteURL)
				return
			}

			require.Nil(t, lerr,
				"Parsing a GitHub URL should not return any error: %s", tt.websiteURL)
			require.Len(t, subscriptions, len(tt.feedURLs),
				"Incorrect number of subscriptions returned for %s", tt.websiteURL)

			urls := make([]string, len(tt.feedURLs))
			for i := range subscriptions {
				urls[i] = subscriptions[i].URL
			}
			assert.Equal(t, tt.feedURLs, urls, "Unexpected feed for %s",
				tt.websiteURL)
		})
	}
}

func TestFindSubscriptionsWithRelativeFeedURLAfterRedirect(t *testing.T) {
	if testing.Verbose() {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}

	t.Setenv("CONNECTIONS_PER_SERVER", "0")
	t.Setenv("FETCHER_ALLOW_PRIVATE_NETWORKS", "1")
	t.Setenv("RATE_LIMIT_PER_SERVER", "0")
	require.NoError(t, config.Load(""))

	mux := http.NewServeMux()
	mux.Handle("/blog",
		http.RedirectHandler("/blog/", http.StatusMovedPermanently))
	mux.HandleFunc("/blog/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><link href="feed.xml" rel="alternate" type="application/rss+xml"></head></html>`))
	})
	mux.HandleFunc("/blog/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0">
  <channel>
	  <title>Example</title>
	  <link>https://example.org/</link>
  </channel>
</rss>`))
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	found, err := NewSubscriptionFinder().FindSubscriptions(t.Context(),
		fetcher.NewRequestBuilder(), server.URL+"/blog", "", "")
	require.NoError(t, err)
	require.Len(t, found, 1, "Incorrect number of subscriptions returned")
	assert.Equal(t, server.URL+"/blog/feed.xml", found[0].URL,
		"Incorrect subscription URL")
}
