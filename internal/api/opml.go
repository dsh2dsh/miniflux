// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"errors"
	"net/http"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/reader/opml"
)

func (h *handler) exportFeeds(w http.ResponseWriter, r *http.Request) {
	opmlHandler := opml.NewHandler(h.store)
	opmlExport, err := opmlHandler.Export(r.Context(), request.UserID(r))
	if err != nil {
		response.ServerErrorJSON(w, r, err)
		return
	}

	response.New(w, r).
		WithHeader("Content-Type", "text/xml; charset=utf-8").
		WithBodyAsString(opmlExport).
		Write()
}

func (h *handler) importFeeds(w http.ResponseWriter, r *http.Request,
) (*ImportFeedsResponse, error) {
	defer r.Body.Close()

	opmlHandler := opml.NewHandler(h.store)
	result, err := opmlHandler.Import(r.Context(), request.UserID(r), r.Body)
	if err != nil {
		switch {
		case errors.Is(err, opml.ErrInvalidDocument):
			return nil, response.WrapBadRequest(err)
		case errors.Is(err, opml.ErrNoCategory):
			return nil, response.WrapBadRequest(
				locale.NewLocalizedError("error.feed_category_not_found"))
		}
		return nil, err
	}

	skipped := make([]ImportSkippedFeed, len(result.Skipped))
	for i, feed := range result.Skipped {
		skipped[i] = ImportSkippedFeed{
			FeedURL: feed.FeedURL,
			Error:   feed.Reason.Error(),
		}
	}

	return &ImportFeedsResponse{
		Message:  "Feeds imported successfully",
		Created:  result.Created,
		Existing: result.Existing,
		Skipped:  skipped,
	}, nil
}
