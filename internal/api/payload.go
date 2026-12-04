// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"miniflux.app/v2/internal/model"
)

type feedIconResponse struct {
	ID       int64  `json:"id"`
	MimeType string `json:"mime_type"`
	Data     string `json:"data"`
}

type entriesResponse struct {
	Total   int           `json:"total"`
	Entries model.Entries `json:"entries"`
}

// entryIDsResponse represents the response when fetching entry ID lists.
type entryIDsResponse struct {
	Total    int     `json:"total"`
	EntryIDs []int64 `json:"entry_ids"`
}

type integrationsStatusResponse struct {
	HasIntegrations bool `json:"has_integrations,omitzero"`
}

type entryContentResponse struct {
	Content     string `json:"content,omitzero"`
	ReadingTime int    `json:"reading_time,omitzero"`
}

type feedCreationResponse struct {
	FeedID int64 `json:"feed_id,omitzero"`
}

type ImportFeedsResponse struct {
	Message  string              `json:"message,omitempty"`
	Created  int                 `json:"created,omitempty"`
	Existing int                 `json:"existing,omitempty"`
	Skipped  []ImportSkippedFeed `json:"skipped,omitempty"`
}

type ImportSkippedFeed struct {
	FeedURL string `json:"feed_url,omitempty"`
	Error   string `json:"error,omitempty"`
}

type VersionResponse struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
	GoVersion string `json:"go_version"`
	Compiler  string `json:"compiler"`
	Arch      string `json:"arch"`
	OS        string `json:"os"`
}
