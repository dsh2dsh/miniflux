// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package opml

import (
	"context"
	"fmt"
	"io"

	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/urllib"
	"miniflux.app/v2/internal/validator"
)

// Handler handles the logic for OPML import/export.
type Handler struct {
	store *storage.Storage
}

// NewHandler creates a new handler for OPML files.
func NewHandler(store *storage.Storage) *Handler {
	return &Handler{store: store}
}

// Export exports user feeds to OPML.
func (h *Handler) Export(ctx context.Context, userID int64) (string, error) {
	feeds, err := h.store.Feeds(ctx, userID)
	if err != nil {
		return "", err
	}

	subscriptions := make([]subcription, 0, len(feeds))
	for _, feed := range feeds {
		subscriptions = append(subscriptions, subcription{
			Title:        feed.Title,
			FeedURL:      feed.FeedURL,
			SiteURL:      feed.SiteURL,
			Description:  feed.Description,
			CategoryName: feed.Category.Title,

			ScraperRules:                feed.ScraperRules,
			RewriteRules:                feed.RewriteRules,
			UrlRewriteRules:             feed.UrlRewriteRules,
			BlockFilterEntryRules:       feed.BlockFilterEntryRules(),
			KeepFilterEntryRules:        feed.KeepFilterEntryRules(),
			UserAgent:                   feed.UserAgent,
			Crawler:                     feed.Crawler,
			IgnoreHTTPCache:             feed.IgnoreHTTPCache,
			FetchViaProxy:               feed.FetchViaProxy,
			Disabled:                    feed.Disabled,
			NoMediaPlayer:               feed.NoMediaPlayer,
			HideGlobally:                feed.HideGlobally,
			AllowSelfSignedCertificates: feed.AllowSelfSignedCertificates,
			DisableHTTP2:                feed.DisableHTTP2,
		})
	}

	return serialize(subscriptions), nil
}

// ImportResult summarizes an OPML import.
type ImportResult struct {
	Created  int
	Existing int
	Skipped  []SkippedFeed
}

// SkippedFeed is a feed of the OPML document that was not imported because it is invalid.
type SkippedFeed struct {
	FeedURL string
	Reason  locale.Error
}

// Import creates the feeds of an OPML document, skipping the invalid ones.
func (h *Handler) Import(ctx context.Context, userID int64, data io.Reader,
) (*ImportResult, error) {
	subscriptions, err := parse(data)
	if err != nil {
		return nil, err
	}

	result := &ImportResult{}
	for _, subscription := range subscriptions {
		if h.store.FeedURLExists(ctx, userID, subscription.FeedURL) {
			result.Existing++
			continue
		}

		// Validate before resolving the category, so that a skipped feed does not
		// leave an empty category behind.
		if err := validateSubscription(ctx, subscription); err != nil {
			result.Skipped = append(result.Skipped, SkippedFeed{
				FeedURL: subscription.FeedURL,
				Reason:  err,
			})
			continue
		}

		category, err := h.resolveCategory(ctx, userID, subscription.CategoryName)
		if err != nil {
			return nil, err
		} else if category == nil {
			return nil, response.ErrNotFound
		}

		feed := &model.Feed{
			UserID:      userID,
			Title:       subscription.Title,
			FeedURL:     subscription.FeedURL,
			SiteURL:     subscription.SiteURL,
			Description: subscription.Description,
			Category:    category,
		}
		applySubscriptionSettings(feed, subscription)

		if err := h.store.CreateFeed(ctx, feed); err != nil {
			return nil, fmt.Errorf(`opml: unable to create this feed: %q`, subscription.FeedURL)
		}
		result.Created++
	}
	return result, nil
}

func (h *Handler) resolveCategory(ctx context.Context, userID int64,
	categoryName string,
) (*model.Category, error) {
	if categoryName == "" {
		category, err := h.store.FirstCategory(ctx, userID)
		if err != nil {
			return nil, fmt.Errorf("opml: unable to find first category: %w", err)
		}
		return category, nil
	}

	category, err := h.store.CategoryByTitle(ctx, userID, categoryName)
	if err != nil {
		return nil, fmt.Errorf("opml: unable to search category by title: %w", err)
	}

	if category == nil {
		category, err = h.store.CreateCategory(ctx, userID,
			&model.CategoryCreationRequest{Title: categoryName})
		if err != nil {
			return nil, fmt.Errorf(`opml: unable to create this category: %q`,
				categoryName)
		}
	}
	return category, nil
}

func applySubscriptionSettings(feed *model.Feed, s subcription) {
	feed.ScraperRules = s.ScraperRules
	feed.RewriteRules = s.RewriteRules
	feed.UrlRewriteRules = s.UrlRewriteRules
	feed.Extra.BlockFilterEntryRules = s.BlockFilterEntryRules
	feed.Extra.KeepFilterEntryRules = s.KeepFilterEntryRules
	feed.UserAgent = s.UserAgent
	feed.Crawler = s.Crawler
	feed.IgnoreHTTPCache = s.IgnoreHTTPCache
	feed.FetchViaProxy = s.FetchViaProxy
	feed.Disabled = s.Disabled
	feed.NoMediaPlayer = s.NoMediaPlayer
	feed.HideGlobally = s.HideGlobally
	feed.AllowSelfSignedCertificates = s.AllowSelfSignedCertificates
	feed.DisableHTTP2 = s.DisableHTTP2
}

func validateSubscription(ctx context.Context, s subcription) locale.Error {
	if !urllib.IsAbsoluteURL(s.FeedURL) {
		return locale.NewLocalizedError("error.invalid_feed_url")
	}

	feedCreationRequest := &model.FeedCreationRequest{
		FeedURL:                     s.FeedURL,
		UserAgent:                   s.UserAgent,
		Crawler:                     s.Crawler,
		IgnoreEntryUpdates:          s.IgnoreEntryUpdates,
		Disabled:                    s.Disabled,
		NoMediaPlayer:               s.NoMediaPlayer,
		IgnoreHTTPCache:             s.IgnoreHTTPCache,
		AllowSelfSignedCertificates: s.AllowSelfSignedCertificates,
		FetchViaProxy:               s.FetchViaProxy,
		HideGlobally:                s.HideGlobally,
		DisableHTTP2:                s.DisableHTTP2,
		ScraperRules:                s.ScraperRules,
		RewriteRules:                s.RewriteRules,
		BlockFilterEntryRules:       s.BlockFilterEntryRules,
		KeepFilterEntryRules:        s.KeepFilterEntryRules,
		UrlRewriteRules:             s.UrlRewriteRules,
	}
	return validator.ValidateFeedSettings(ctx, feedCreationRequest)
}
