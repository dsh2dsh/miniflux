// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"log/slog"
	"net/http"
	"strings"

	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/reader/fetcher"
	"miniflux.app/v2/internal/reader/opml"
)

func (h *handler) uploadOPML(w http.ResponseWriter, r *http.Request) {
	v := h.View(r)
	if err := v.Wait(); err != nil {
		response.ServerError(w, r, err)
		return
	}

	file, fileHeader, err := r.FormFile("file")
	if err != nil {
		slog.Error("OPML file upload error",
			slog.Int64("user_id", v.UserID()),
			slog.Any("error", err))
		h.redirect(w, r, "import")
		return
	}
	defer file.Close()

	slog.Info("OPML file uploaded",
		slog.Int64("user_id", v.UserID()),
		slog.String("file_name", fileHeader.Filename),
		slog.Int64("file_size", fileHeader.Size))

	v.Set("menu", "feeds")
	if fileHeader.Size == 0 {
		lerr := locale.NewLocalizedError("error.empty_file")
		v.Set("errorMessage", lerr.Translate(v.User().Language))
		response.HTML(w, r, v.Render("import"))
		return
	}

	result, err := opml.NewHandler(h.store).Import(r.Context(), v.UserID(), file)
	if err != nil {
		v.Set("errorMessage", err)
		response.HTML(w, r, v.Render("import"))
		return
	}

	if len(result.Skipped) != 0 {
		v.Set("skippedFeeds", translateSkippedFeeds(result.Skipped,
			v.User().Language))
		response.HTML(w, r, v.Render("import"))
		return
	}
	h.redirect(w, r, "feeds")
}

func (h *handler) fetchOPML(w http.ResponseWriter, r *http.Request) {
	v := h.View(r)
	if err := v.Wait(); err != nil {
		response.ServerError(w, r, err)
		return
	}

	opmlURL := strings.TrimSpace(r.FormValue("url"))
	if opmlURL == "" {
		h.redirect(w, r, "import")
		return
	}

	log := logging.FromContext(r.Context())
	log.Info("Fetching OPML file remotely",
		slog.Int64("user_id", v.UserID()),
		slog.String("opml_file_url", opmlURL))

	responseHandler, err := fetcher.Request(r.Context(), opmlURL)
	if err != nil {
		response.ServerError(w, r, err)
		return
	}
	defer responseHandler.Close()

	v.Set("menu", "feeds")

	if lerr := responseHandler.LocalizedError(); lerr != nil {
		log.Warn("Unable to fetch OPML file",
			slog.String("opml_file_url", opmlURL),
			slog.Any("error", lerr))
		v.Set("errorMessage", lerr.Translate(v.User().Language))
		response.HTML(w, r, v.Render("import"))
		return
	}

	result, err := opml.NewHandler(h.store).Import(r.Context(), v.UserID(),
		responseHandler.Body())
	if err != nil {
		v.Set("errorMessage", err)
		response.HTML(w, r, v.Render("import"))
		return
	}

	if len(result.Skipped) != 0 {
		v.Set("skippedFeeds", translateSkippedFeeds(result.Skipped,
			v.User().Language))
		response.HTML(w, r, v.Render("import"))
		return
	}
	h.redirect(w, r, "feeds")
}

type skippedOPMLFeed struct {
	FeedURL string
	Reason  string
}

func translateSkippedFeeds(skippedFeeds []opml.SkippedFeed, language string) []skippedOPMLFeed {
	translated := make([]skippedOPMLFeed, 0, len(skippedFeeds))
	for _, skippedFeed := range skippedFeeds {
		translated = append(translated, skippedOPMLFeed{FeedURL: skippedFeed.FeedURL, Reason: skippedFeed.Reason.Translate(language)})
	}
	return translated
}
