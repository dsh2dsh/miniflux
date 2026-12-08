// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"context"
	"net/http"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/ui/form"
)

func (h *handler) showEditFeedPage(w http.ResponseWriter, r *http.Request) {
	v := h.View(r)

	feedID := request.RouteInt64Param(r, "feedID")
	var feed *model.Feed
	v.Go(func(ctx context.Context) (err error) {
		feed, err = h.store.FeedByID(ctx, v.UserID(), feedID)
		return err
	})

	var categories []model.Category
	v.Go(func(ctx context.Context) (err error) {
		categories, err = h.store.Categories(ctx, v.UserID())
		return err
	})

	if err := v.Wait(); err != nil {
		response.ServerError(w, r, err)
		return
	} else if feed == nil {
		response.NotFound(w, r)
		return
	}

	feedForm := form.FeedForm{
		SiteURL:                     feed.SiteURL,
		FeedURL:                     feed.FeedURL,
		Title:                       feed.Title,
		CommentsURLTemplate:         feed.CommentsURLTemplateString(),
		Description:                 feed.Description,
		ScraperRules:                feed.ScraperRules,
		RewriteRules:                feed.RewriteRules,
		UrlRewriteRules:             feed.UrlRewriteRules,
		BlockAuthors:                feed.BlockAuthors(),
		BlockFilterEntryRules:       feed.BlockFilterEntryRules(),
		KeepFilterEntryRules:        feed.KeepFilterEntryRules(),
		Crawler:                     feed.Crawler,
		IgnoreEntryUpdates:          feed.IgnoreEntryUpdates(),
		UserAgent:                   feed.UserAgent,
		Cookie:                      feed.Cookie,
		CategoryID:                  feed.Category.ID,
		Username:                    feed.Username,
		Password:                    feed.Password,
		IgnoreHTTPCache:             feed.IgnoreHTTPCache,
		AllowSelfSignedCertificates: feed.AllowSelfSignedCertificates,
		FetchViaProxy:               feed.FetchViaProxy,
		Disabled:                    feed.Disabled,
		NoMediaPlayer:               feed.NoMediaPlayer,
		HideGlobally:                feed.HideGlobally,
		CategoryHidden:              feed.Category.HideGlobally,
		AppriseServiceURLs:          feed.AppriseServiceURLs,
		WebhookURL:                  feed.WebhookURL,
		DisableHTTP2:                feed.DisableHTTP2,
		NtfyEnabled:                 feed.NtfyEnabled,
		NtfyPriority:                feed.NtfyPriority,
		NtfyTopic:                   feed.NtfyTopic,
		GotifyEnabled:               feed.Extra.GotifyEnabled,
		GotifyToken:                 feed.Extra.GotifyToken,
		PushoverEnabled:             feed.PushoverEnabled,
		PushoverPriority:            feed.PushoverPriority,
		ProxyURL:                    feed.ProxyURL,
		ScraperProxyId:              feed.ScraperProxyId(),
	}

	v.Set("menu", "feeds").
		Set("form", &feedForm).
		Set("categories", categories).
		Set("feed", feed).
		Set("defaultUserAgent", config.HTTPClientUserAgent()).
		Set("hasProxyConfigured", config.HasHTTPClientProxyURLConfigured()).
		Set("proxies", config.Proxies())
	response.HTML(w, r, v.Render("edit_feed"))
}
