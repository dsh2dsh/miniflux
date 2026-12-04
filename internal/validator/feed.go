// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validator

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/andybalholm/cascadia"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/reader/filter"
	"miniflux.app/v2/internal/reader/rewrite"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/urllib"
)

// ValidateFeedCreation validates feed creation.
func ValidateFeedCreation(ctx context.Context, store *storage.Storage,
	userID int64, r *model.FeedCreationRequest,
) locale.Error {
	if r.FeedURL == "" || r.CategoryID <= 0 {
		return locale.NewLocalizedError("error.feed_mandatory_fields")
	}

	if !urllib.IsAbsoluteURL(r.FeedURL) {
		return locale.NewLocalizedError("error.invalid_feed_url")
	}

	if store.FeedURLExists(ctx, userID, r.FeedURL) {
		return locale.NewLocalizedError("error.feed_already_exists")
	}

	exists, err := store.CategoryIDExists(ctx, userID, r.CategoryID)
	if err != nil {
		// *locale.LocalizedError (unlike *locale.LocalizedErrorWrapper elsewhere in
		// this codebase) has no way to carry an underlying error, so a genuine
		// backend failure here can't be distinguished from "category not found" in
		// the value returned to the caller. Log it so the failure is at least
		// observable, and fall back to the existing user-facing message rather than
		// changing this function's public return type as part of this PR.
		logging.FromContext(ctx).Error(
			"validator: unable to check if feed category exists",
			slog.Int64("user_id", userID),
			slog.Int64("category_id", r.CategoryID),
			slog.Any("error", err))
		return locale.NewLocalizedError("error.feed_category_not_found")
	} else if !exists {
		return locale.NewLocalizedError("error.feed_category_not_found")
	}
	return ValidateFeedSettings(ctx, r)
}

// ValidateFeedSettings validates the feed creation settings that do not depend
// on stored data.
func ValidateFeedSettings(ctx context.Context, r *model.FeedCreationRequest,
) locale.Error {
	if r.ProxyURL != "" && config.FindProxy(r.ProxyURL) == nil {
		return locale.NewLocalizedError("error.invalid_feed_proxy_url")
	}

	if r.BlockFilterEntryRules != "" {
		if _, err := filter.New(r.BlockFilterEntryRules); err != nil {
			return locale.NewLocalizedError(
				"The block list rule is invalid: " + err.Error())
		}
	}

	if r.KeepFilterEntryRules != "" {
		if _, err := filter.New(r.KeepFilterEntryRules); err != nil {
			return locale.NewLocalizedError(
				"The keep list rule is invalid: " + err.Error())
		}
	}

	if r.UrlRewriteRules != "" {
		if err := ValidateUrlRewriteRules(ctx, r.UrlRewriteRules); err != nil {
			return err
		}
	}

	if r.RewriteRules != "" {
		if err := ValidateContentRewriteRules(ctx, r.RewriteRules); err != nil {
			return err
		}
	}

	if r.ScraperRules != "" {
		if err := ValidateScraperRules(ctx, r.ScraperRules); err != nil {
			return err
		}
	}

	if r.Cookie != "" {
		if err := ValidateCookie(r.Cookie); err != nil {
			return err
		}
	}
	return nil
}

func ValidateCookie(s string) locale.Error {
	_, err := http.ParseCookie(s)
	if err != nil {
		return locale.NewLocalizedError("Invalid cookie: " + err.Error())
	}
	return nil
}

func ValidateUrlRewriteRules(ctx context.Context, rules string,
) locale.Error {
	feed := model.Feed{UrlRewriteRules: rules}
	var entry model.Entry
	if err := rewrite.RewriteEntryURL(ctx, &feed, &entry); err != nil {
		return locale.NewLocalizedError("error.feed_invalid_urlrewrite_rule")
	}
	return nil
}

func ValidateContentRewriteRules(ctx context.Context, rules string,
) locale.Error {
	contentRewrite, err := rewrite.NewContentRewrite(rules, nil, nil)
	if err != nil {
		return locale.NewLocalizedError("error.feed_invalid_rewrite_rule")
	}

	var entry model.Entry
	err = contentRewrite.WithValidate().Apply(ctx, &entry)
	if err != nil {
		return locale.NewLocalizedError("error.feed_invalid_rewrite_rule")
	}
	return nil
}

func ValidateScraperRules(ctx context.Context, rules string,
) locale.Error {
	if rules = strings.TrimSpace(rules); rules == "" {
		return nil
	}
	if _, err := cascadia.Compile(rules); err != nil {
		return locale.NewLocalizedError("error.feed_invalid_scraper_rule",
			err.Error())
	}
	return nil
}

// ValidateFeedModification validates feed modification.
func ValidateFeedModification(ctx context.Context, store *storage.Storage,
	userID, feedID int64, r *model.FeedModificationRequest,
) locale.Error {
	if r.FeedURL != nil {
		if *r.FeedURL == "" {
			return locale.NewLocalizedError("error.feed_url_not_empty")
		}

		if !urllib.IsAbsoluteURL(*r.FeedURL) {
			return locale.NewLocalizedError("error.invalid_feed_url")
		}

		if store.AnotherFeedURLExists(ctx, userID, feedID, *r.FeedURL) {
			return locale.NewLocalizedError("error.feed_already_exists")
		}
	}

	if r.SiteURL != nil {
		if *r.SiteURL == "" {
			return locale.NewLocalizedError("error.site_url_not_empty")
		}

		if !urllib.IsAbsoluteURL(*r.SiteURL) {
			return locale.NewLocalizedError("error.invalid_site_url")
		}
	}

	if r.Title != nil {
		if *r.Title == "" {
			return locale.NewLocalizedError("error.feed_title_not_empty")
		}
	}

	if r.CategoryID != nil {
		exists, err := store.CategoryIDExists(ctx, userID, *r.CategoryID)
		if err != nil {
			// See the identical rationale in ValidateFeedCreation above.
			slog.Error("validator: unable to check if feed category exists",
				slog.Int64("user_id", userID),
				slog.Int64("category_id", *r.CategoryID),
				slog.Any("error", err))
			return locale.NewLocalizedError("error.feed_category_not_found")
		} else if !exists {
			return locale.NewLocalizedError("error.feed_category_not_found")
		}
	}

	if r.ProxyURL != nil && *r.ProxyURL != "" {
		if config.FindProxy(*r.ProxyURL) == nil {
			return locale.NewLocalizedError("error.invalid_feed_proxy_url")
		}
	}

	if s := model.OptionalValue(r.CommentsURLTemplate); s != "" {
		var f model.Feed
		_, err := f.WithCommentsURLTemplate(s).CommentsURLTemplate()
		if err != nil {
			return locale.NewLocalizedError(
				"Invalid Comments URL template: " + err.Error())
		}
	}

	if s := model.OptionalValue(r.BlockFilterEntryRules); s != "" {
		if _, err := filter.New(s); err != nil {
			return locale.NewLocalizedError(
				"The block list rule is invalid: " + err.Error())
		}
	}

	if s := model.OptionalValue(r.KeepFilterEntryRules); s != "" {
		if _, err := filter.New(s); err != nil {
			return locale.NewLocalizedError(
				"The keep list rule is invalid: " + err.Error())
		}
	}

	if id := model.OptionalValue(r.ScraperProxyId); id != "" {
		if config.FindProxy(id) == nil {
			return locale.NewLocalizedError("error.invalid_feed_proxy_url")
		}
	}

	if rules := model.OptionalValue(r.UrlRewriteRules); rules != "" {
		if err := ValidateUrlRewriteRules(ctx, rules); err != nil {
			return err
		}
	}

	if rules := model.OptionalValue(r.RewriteRules); rules != "" {
		if err := ValidateContentRewriteRules(ctx, rules); err != nil {
			return err
		}
	}

	if rules := model.OptionalValue(r.ScraperRules); rules != "" {
		if err := ValidateScraperRules(ctx, rules); err != nil {
			return err
		}
	}

	if s := model.OptionalValue(r.Cookie); s != "" {
		if err := ValidateCookie(s); err != nil {
			return err
		}
	}
	return nil
}
