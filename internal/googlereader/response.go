// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package googlereader

import (
	"errors"
	"fmt"
	"net/http"

	"miniflux.app/v2/internal/http/response"
)

type LoginResponse struct {
	SID  string `json:"SID,omitempty"`
	LSID string `json:"LSID,omitempty"`
	Auth string `json:"Auth,omitempty"`
}

func (l LoginResponse) String() string {
	return fmt.Sprintf("SID=%s\nLSID=%s\nAuth=%s\n", l.SID, l.LSID, l.Auth)
}

type UserInfoResponse struct {
	UserID        string `json:"userId"`
	UserName      string `json:"userName"`
	UserProfileID string `json:"userProfileId"`
	UserEmail     string `json:"userEmail"`
}

type SubscriptionResponse struct {
	ID         string                         `json:"id"`
	Title      string                         `json:"title"`
	Categories []SubscriptionCategoryResponse `json:"categories"`
	URL        string                         `json:"url"`
	HTMLURL    string                         `json:"htmlUrl"`
	IconURL    string                         `json:"iconUrl"`
}

type SubscriptionsResponse struct {
	Subscriptions []SubscriptionResponse `json:"subscriptions"`
}

type QuickAddResponse struct {
	NumResults int64  `json:"numResults"`
	Query      string `json:"query,omitempty"`
	StreamID   string `json:"streamId,omitempty"`
	StreamName string `json:"streamName,omitempty"`
}

type SubscriptionCategoryResponse struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	Type  string `json:"type,omitempty"`
}

type ItemRef struct {
	ID              string `json:"id"`
	DirectStreamIDs string `json:"directStreamIds,omitempty"`
	TimestampUsec   string `json:"timestampUsec,omitempty"`
}

type StreamIDResponse struct {
	ItemRefs     []ItemRef `json:"itemRefs"`
	Continuation int       `json:"continuation,omitempty,string"`
}

func (self *StreamIDResponse) IDs() []string {
	if len(self.ItemRefs) == 0 {
		return nil
	}

	ids := make([]string, len(self.ItemRefs))
	for i, item := range self.ItemRefs {
		ids[i] = item.ID
	}
	return ids
}

type TagsResponse struct {
	Tags []SubscriptionCategoryResponse `json:"tags"`
}

type StreamContentItemsResponse struct {
	Direction string        `json:"direction"`
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	Self      []ContentHREF `json:"self"`
	Updated   int64         `json:"updated"`
	Items     []ContentItem `json:"items"`
	Author    string        `json:"author"`
}

type ContentItem struct {
	ID            string                 `json:"id"`
	Categories    []string               `json:"categories"`
	Title         string                 `json:"title"`
	CrawlTimeMsec string                 `json:"crawlTimeMsec"`
	TimestampUsec string                 `json:"timestampUsec"`
	Published     int64                  `json:"published"`
	Updated       int64                  `json:"updated"`
	Author        string                 `json:"author"`
	Alternate     []ContentHREFType      `json:"alternate"`
	Summary       ContentItemContent     `json:"summary"`
	Content       ContentItemContent     `json:"content"`
	Origin        ContentItemOrigin      `json:"origin"`
	Enclosure     []ContentItemEnclosure `json:"enclosure"`
	Canonical     []ContentHREF          `json:"canonical"`
}

type ContentHREFType struct {
	HREF string `json:"href"`
	Type string `json:"type"`
}

type ContentHREF struct {
	HREF string `json:"href"`
}

type ContentItemEnclosure struct {
	URL  string `json:"url"`
	Type string `json:"type"`
}
type ContentItemContent struct {
	Direction string `json:"direction"`
	Content   string `json:"content"`
}

type ContentItemOrigin struct {
	StreamID string `json:"streamId"`
	Title    string `json:"title"`
	HTMLUrl  string `json:"htmlUrl"`
}

// sendErrorResponse responds with 400 when the request caused the error, and
// with 500 otherwise.
func sendErrorResponse(w http.ResponseWriter, r *http.Request, err error) {
	response.ServerErrorJSON(w, r, wrapErrorResponse(err))
}

func wrapErrorResponse(err error) error {
	switch {
	case errors.Is(err, errEmptyFeedTitle),
		errors.Is(err, errFeedNotFound),
		errors.Is(err, errCategoryNotFound),
		errors.Is(err, errInvalidFeedStream),
		errors.Is(err, errInvalidSubscription):
		return response.WrapBadRequest(err)
	}
	return err
}

func sendUnauthorizedResponse(w http.ResponseWriter, r *http.Request) {
	response.New(w, r).
		WithStatus(http.StatusUnauthorized).
		WithHeader("X-Reader-Google-Bad-Token", "true").
		WithHeader("Content-Type", "text/plain; charset=utf-8").
		WithBodyAsString("Unauthorized").
		Write()
}
