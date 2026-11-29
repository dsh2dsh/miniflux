// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package model

import (
	"bytes"
	"fmt"
	"iter"
	"net/url"
	"path"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/dsh2dsh/gofeed/v2/atom"

	"miniflux.app/v2/internal/crypto"
)

// Entry statuses and default sorting order.
const (
	EntryStatusUnread       = "unread"
	EntryStatusRead         = "read"
	EntryStatusRemoved      = "removed"
	DefaultSortingOrder     = "published_at"
	DefaultSortingDirection = "asc"
)

// Entry represents a feed item in the system.
type Entry struct {
	ID          int64      `json:"id" db:"id"`
	UserID      int64      `json:"user_id" db:"user_id"`
	FeedID      int64      `json:"feed_id" db:"feed_id"`
	Status      string     `json:"status" db:"status"`
	Hash        string     `json:"hash" db:"hash"`
	Title       string     `json:"title" db:"title"`
	URL         string     `json:"url" db:"url"`
	CommentsURL string     `json:"comments_url" db:"comments_url"`
	Date        time.Time  `json:"published_at" db:"published_at"`
	CreatedAt   time.Time  `json:"created_at" db:"created_at"`
	ChangedAt   time.Time  `json:"changed_at" db:"changed_at"`
	Content     string     `json:"content" db:"content"`
	Author      string     `json:"author" db:"author"`
	Starred     bool       `json:"starred" db:"starred"`
	ReadingTime int        `json:"reading_time" db:"reading_time"`
	Feed        *Feed      `json:"feed,omitempty" db:"feed"`
	Tags        []string   `json:"tags" db:"tags"`
	Extra       EntryExtra `json:"extra,omitzero" db:"extra"`

	parsedURL *url.URL
	atom      *atom.Entry
	imported  bool
	stored    bool
}

type EntryExtra struct {
	Language   string        `json:"language,omitempty"`
	AutoTitle  string        `json:"autoTitle,omitempty"`
	Enclosures EnclosureList `json:"enclosures,omitempty"`
	SiteData   *anyObject    `json:"siteData,omitempty"`
}

func (self *Entry) WithURL(u *url.URL) *Entry {
	if u != nil {
		self.parsedURL, self.URL = u, u.String()
	} else {
		self.WithURLString("")
	}
	return self
}

func (self *Entry) WithURLString(urlStr string) *Entry {
	if self.URL != urlStr {
		self.parsedURL, self.URL = nil, urlStr
	}
	return self
}

func (self *Entry) ParsedURL() (*url.URL, error) {
	if self.parsedURL != nil {
		return self.parsedURL, nil
	}

	u, err := url.Parse(self.URL)
	if err != nil {
		return nil, fmt.Errorf("parse entry URL: %w", err)
	}
	self.parsedURL = u
	return u, nil
}

func (self *Entry) Hostname() string {
	u, err := self.ParsedURL()
	if err != nil {
		return self.URL
	}
	return u.Hostname()
}

func (self *Entry) WithAtom(atom *atom.Entry) *Entry {
	self.atom = atom
	return self
}

func (self *Entry) Atom() *atom.Entry { return self.atom }

// ShouldMarkAsReadOnView Return whether the entry should be marked as viewed
// considering all user settings and entry state.
func (self *Entry) ShouldMarkAsReadOnView(user *User) bool {
	// Already read, no need to mark as read again. Removed entries are not marked
	// as read
	if self.Status != EntryStatusUnread {
		return false
	}

	// There is an enclosure, markAsRead will happen at enclosure completion time,
	// no need to mark as read on view
	if user.MarkReadOnMediaPlayerCompletion && self.Enclosures().ContainsAudioOrVideo() {
		return false
	}

	// The user wants to mark as read on view
	return user.MarkReadOnView
}

func (self *Entry) SetCommentsURL(rawURL string) (err error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		self.CommentsURL = rawURL
		return nil
	}

	var u *url.URL
	switch {
	case path.IsAbs(rawURL):
		u, err = self.ParsedURL()
		if err != nil {
			return fmt.Errorf("model: %w", err)
		}
		u = u.JoinPath(rawURL)
	default:
		u, err = url.Parse(rawURL)
		if err != nil {
			return fmt.Errorf("model: parse new comments url %q: %w", rawURL, err)
		}
		u.Path = path.Clean(u.Path)
	}

	if strings.HasSuffix(rawURL, "/") && !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	self.CommentsURL = u.String()
	return nil
}

func (self *Entry) MarkStored()  { self.stored = true }
func (self *Entry) Stored() bool { return self.stored }

func (self *Entry) Enclosures() EnclosureList { return self.Extra.Enclosures }

func (self *Entry) AppendEnclosures(encList EnclosureList) {
	if len(encList) == 0 {
		return
	}
	if self.Extra.Enclosures == nil {
		self.Extra.Enclosures = encList
		return
	}
	self.Extra.Enclosures = append(self.Extra.Enclosures, encList...)
}

func (self *Entry) HashFrom(s string) { self.Hash = crypto.HashFromString(s) }

func (self *Entry) Imported() bool { return self.imported }

func (self *Entry) KeepImportedStatus(value string) {
	if !self.imported {
		self.Status = value
	}
}

func (self *Entry) Unread() bool { return self.Status == EntryStatusUnread }

func (self *Entry) WithSiteData(data any) *Entry {
	self.Extra.SiteData = newAnyObject(data)
	return self
}

func (self *Entry) DecodeSiteData(v any) error {
	if self.Extra.SiteData == nil {
		return nil
	}

	if err := self.Extra.SiteData.Decode(v); err != nil {
		return fmt.Errorf("decode entry site data into %T: %w", v, err)
	}
	return nil
}

func (self *Entry) WithAutoTitle(s string) *Entry {
	self.Extra.AutoTitle = s
	return self
}

func (self *Entry) AutoTitle() string {
	switch {
	case self.Title != "":
		return self.Title
	case self.Extra.AutoTitle != "":
		return self.Extra.AutoTitle
	}
	return self.URL
}

func (self *Entry) Language() string {
	if self.Extra.Language != "" {
		return self.Extra.Language
	} else if self.Feed == nil {
		return ""
	}
	return self.Feed.Language()
}

func (self *Entry) WithLanguage(lang string) *Entry {
	self.Extra.Language = normalizeLanguage(lang)
	return self
}

func NewEntryFrom(ext *ExternalEntry) *Entry {
	entry := &Entry{
		Status:      ext.Status,
		Title:       ext.Title,
		CommentsURL: ext.CommentsURL,
		Content:     ext.Content,
		Author:      ext.Author,
		Starred:     ext.Starred,
		Tags:        ext.Tags,
		imported:    true,
	}

	if u, err := url.Parse(ext.URL); err == nil {
		entry.WithURL(u)
	}
	entry.HashFrom(ext.URL)

	if ext.PublishedAt > 0 {
		entry.Date = time.Unix(ext.PublishedAt, 0).UTC()
	} else {
		entry.Date = time.Now().UTC()
	}

	if ext.Title == "" {
		entry.Title = ext.URL
	}
	return entry
}

type ImportEntries struct {
	FeedURL string           `json:"feed_url,omitzero"`
	Entries []*ExternalEntry `json:"entries,omitzero"`
}

type ExternalEntry struct {
	Status      string   `json:"status,omitzero"`
	Title       string   `json:"title,omitzero"`
	URL         string   `json:"url,omitzero"`
	CommentsURL string   `json:"comments_url,omitzero"`
	PublishedAt int64    `json:"published_at,omitzero"`
	Content     string   `json:"content,omitzero"`
	Author      string   `json:"author,omitzero"`
	Starred     bool     `json:"starred,omitzero"`
	Tags        []string `json:"tags,omitzero"`
}

// Entries represents a list of entries.
type Entries []*Entry

func (self Entries) Enclosures() []Enclosure {
	size := 0
	for _, e := range self {
		size += len(e.Enclosures())
	}

	encList := make([]Enclosure, 0, size)
	for _, e := range self {
		if len(e.Enclosures()) > 0 {
			encList = append(encList, e.Enclosures()...)
		}
	}
	return encList
}

func (self Entries) MakeCommentURL(t *template.Template) error {
	if t == nil {
		return nil
	}

	var b bytes.Buffer
	for _, e := range self {
		b.Reset()
		if err := t.Execute(&b, e); err != nil {
			return fmt.Errorf("make comment URL from template: %w", err)
		}
		if err := e.SetCommentsURL(b.String()); err != nil {
			return fmt.Errorf("set comment URL from template: %w", err)
		}
	}
	return nil
}

func (self Entries) Unread() iter.Seq2[int, *Entry] {
	return func(yield func(int, *Entry) bool) {
		for i, e := range self {
			if e.Status == EntryStatusUnread {
				if !yield(i, e) {
					return
				}
			}
		}
	}
}

func (self Entries) RefreshFeed(userID, feedID int64) []string {
	for _, e := range self {
		e.UserID, e.FeedID = userID, feedID
		if e.Status == "" {
			e.Status = EntryStatusUnread
		}
	}
	return self.Hashes()
}

func (self Entries) Hashes() []string {
	if len(self) == 0 {
		return nil
	}

	hashes := make([]string, len(self))
	for i, e := range self {
		hashes[i] = e.Hash
	}
	return hashes
}

func (self Entries) ByHash() map[string]*Entry {
	entries := make(map[string]*Entry, len(self))
	for _, e := range self {
		entries[e.Hash] = e
	}
	return entries
}

func (self Entries) IDs() []int64 {
	if len(self) == 0 {
		return nil
	}

	ids := make([]int64, len(self))
	for i, e := range self {
		ids[i] = e.ID
	}
	return ids
}

func (self Entries) StringIDs() []string {
	if len(self) == 0 {
		return nil
	}

	ids := make([]string, len(self))
	for i, e := range self {
		ids[i] = strconv.FormatInt(e.ID, 10)
	}
	return ids
}

func (self Entries) Statuses() []string {
	if len(self) == 0 {
		return nil
	}

	statuses := make([]string, len(self))
	for i, e := range self {
		statuses[i] = e.Status
	}
	return statuses
}

// EntriesStatusUpdateRequest represents a request to change entries status.
type EntriesStatusUpdateRequest struct {
	EntryIDs []int64 `json:"entry_ids"`
	Status   string  `json:"status"`
	Starred  *bool   `json:"starred"`
}

// EntryUpdateRequest represents a request to update an entry.
type EntryUpdateRequest struct {
	Title   *string `json:"title"`
	Content *string `json:"content"`
}

func (e *EntryUpdateRequest) Patch(entry *Entry) {
	if e.Title != nil && *e.Title != "" {
		entry.Title = *e.Title
	}

	if e.Content != nil && *e.Content != "" {
		entry.Content = *e.Content
	}
}
