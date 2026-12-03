// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package model

import (
	"crypto/md5"
	"fmt"
	"html/template"
	"strings"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/crypto"
	"miniflux.app/v2/internal/timezone"
)

// User represents a user in the system.
type User struct {
	ID                              int64      `json:"id" db:"id"`
	Username                        string     `json:"username" db:"username"`
	Password                        string     `json:"-" db:"password"`
	IsAdmin                         bool       `json:"is_admin" db:"is_admin"`
	Theme                           string     `json:"theme" db:"theme"`
	Language                        string     `json:"language" db:"language"`
	Timezone                        string     `json:"timezone" db:"timezone"`
	EntryDirection                  string     `json:"entry_sorting_direction" db:"entry_direction"`
	EntryOrder                      string     `json:"entry_sorting_order" db:"entry_order"`
	Stylesheet                      string     `json:"stylesheet" db:"stylesheet"`
	CustomJS                        string     `json:"custom_js" db:"custom_js"`
	ExternalFontHosts               string     `json:"external_font_hosts" db:"external_font_hosts"`
	GoogleID                        string     `json:"google_id" db:"google_id"`
	OpenIDConnectID                 string     `json:"openid_connect_id" db:"openid_connect_id"`
	EntriesPerPage                  int        `json:"entries_per_page" db:"entries_per_page"`
	KeyboardShortcuts               bool       `json:"keyboard_shortcuts" db:"keyboard_shortcuts"`
	ShowReadingTime                 bool       `json:"show_reading_time" db:"show_reading_time"`
	EntrySwipe                      bool       `json:"entry_swipe" db:"entry_swipe"`
	GestureNav                      string     `json:"gesture_nav" db:"gesture_nav"`
	LastLoginAt                     *time.Time `json:"last_login_at" db:"last_login_at"`
	DisplayMode                     string     `json:"display_mode" db:"display_mode"`
	DefaultReadingSpeed             int        `json:"default_reading_speed" db:"default_reading_speed"`
	CJKReadingSpeed                 int        `json:"cjk_reading_speed" db:"cjk_reading_speed"`
	DefaultHomePage                 string     `json:"default_home_page" db:"default_home_page"`
	CategoriesSortingOrder          string     `json:"categories_sorting_order" db:"categories_sorting_order"`
	MarkReadOnView                  bool       `json:"mark_read_on_view" db:"mark_read_on_view"`
	MarkReadOnMediaPlayerCompletion bool       `json:"mark_read_on_media_player_completion"`
	MediaPlaybackRate               float64    `json:"media_playback_rate" db:"media_playback_rate"`
	BlockFilterEntryRules           string     `json:"block_filter_entry_rules" db:"block_filter_entry_rules"`
	KeepFilterEntryRules            string     `json:"keep_filter_entry_rules" db:"keep_filter_entry_rules"`
	Extra                           UserExtra  `json:"extra,omitzero" db:"extra"`
}

type UserExtra struct {
	AlwaysOpenExternalLinks bool        `json:"always_open_external_links,omitempty"`
	Integration             Integration `json:"integration,omitzero"`
	OpenExternalLinkSameTab bool        `json:"open_external_link_same_tab,omitempty"`
}

// UserCreationRequest represents the request to create a user.
type UserCreationRequest struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	IsAdmin         bool   `json:"is_admin"`
	GoogleID        string `json:"google_id"`
	OpenIDConnectID string `json:"openid_connect_id"`
}

// UserModificationRequest represents the request to update a user.
type UserModificationRequest struct {
	Username                        *string  `json:"username"`
	Password                        *string  `json:"password"`
	Theme                           *string  `json:"theme"`
	Language                        *string  `json:"language"`
	Timezone                        *string  `json:"timezone"`
	EntryDirection                  *string  `json:"entry_sorting_direction"`
	EntryOrder                      *string  `json:"entry_sorting_order"`
	Stylesheet                      *string  `json:"stylesheet"`
	CustomJS                        *string  `json:"custom_js"`
	ExternalFontHosts               *string  `json:"external_font_hosts"`
	EntriesPerPage                  *int     `json:"entries_per_page"`
	IsAdmin                         *bool    `json:"is_admin"`
	KeyboardShortcuts               *bool    `json:"keyboard_shortcuts"`
	ShowReadingTime                 *bool    `json:"show_reading_time"`
	EntrySwipe                      *bool    `json:"entry_swipe"`
	GestureNav                      *string  `json:"gesture_nav"`
	DisplayMode                     *string  `json:"display_mode"`
	DefaultReadingSpeed             *int     `json:"default_reading_speed"`
	CJKReadingSpeed                 *int     `json:"cjk_reading_speed"`
	DefaultHomePage                 *string  `json:"default_home_page"`
	CategoriesSortingOrder          *string  `json:"categories_sorting_order"`
	MarkReadOnView                  *bool    `json:"mark_read_on_view"`
	MarkReadOnMediaPlayerCompletion *bool    `json:"mark_read_on_media_player_completion"`
	MediaPlaybackRate               *float64 `json:"media_playback_rate"`
	BlockFilterEntryRules           *string  `json:"block_filter_entry_rules"`
	KeepFilterEntryRules            *string  `json:"keep_filter_entry_rules"`
	AlwaysOpenExternalLinks         *bool    `json:"always_open_external_links,omitempty"`
	OpenExternalLinkSameTab         *bool    `json:"open_external_link_same_tab,omitempty"`
	GoogleReaderPassword            *string  `json:"googlereader_password,omitempty"`
	FeverToken                      *string  `json:"fever_token,omitempty"`
}

func (self *UserModificationRequest) Empty() bool {
	return *self == UserModificationRequest{}
}

// Patch updates the User object with the modification request.
func (self *UserModificationRequest) Patch(user *User) error {
	if self.Username != nil {
		user.Username = *self.Username
	}

	if self.Password != nil {
		user.Password = *self.Password
	}

	if self.IsAdmin != nil {
		user.IsAdmin = *self.IsAdmin
	}

	if self.Theme != nil {
		user.Theme = *self.Theme
	}

	if self.Language != nil {
		user.Language = *self.Language
	}

	if self.Timezone != nil {
		user.Timezone = *self.Timezone
	}

	if self.EntryDirection != nil {
		user.EntryDirection = *self.EntryDirection
	}

	if self.EntryOrder != nil {
		user.EntryOrder = *self.EntryOrder
	}

	if self.Stylesheet != nil {
		user.Stylesheet = *self.Stylesheet
	}

	if self.CustomJS != nil {
		user.CustomJS = *self.CustomJS
	}

	if self.ExternalFontHosts != nil {
		user.ExternalFontHosts = *self.ExternalFontHosts
	}

	if self.EntriesPerPage != nil {
		user.EntriesPerPage = *self.EntriesPerPage
	}

	if self.KeyboardShortcuts != nil {
		user.KeyboardShortcuts = *self.KeyboardShortcuts
	}

	if self.ShowReadingTime != nil {
		user.ShowReadingTime = *self.ShowReadingTime
	}

	if self.EntrySwipe != nil {
		user.EntrySwipe = *self.EntrySwipe
	}

	if self.GestureNav != nil {
		user.GestureNav = *self.GestureNav
	}

	if self.DisplayMode != nil {
		user.DisplayMode = *self.DisplayMode
	}

	if self.DefaultReadingSpeed != nil {
		user.DefaultReadingSpeed = *self.DefaultReadingSpeed
	}

	if self.CJKReadingSpeed != nil {
		user.CJKReadingSpeed = *self.CJKReadingSpeed
	}

	if self.DefaultHomePage != nil {
		user.DefaultHomePage = *self.DefaultHomePage
	}

	if self.CategoriesSortingOrder != nil {
		user.CategoriesSortingOrder = *self.CategoriesSortingOrder
	}

	if self.MarkReadOnView != nil {
		user.MarkReadOnView = *self.MarkReadOnView
	}

	if self.MarkReadOnMediaPlayerCompletion != nil {
		user.MarkReadOnMediaPlayerCompletion = *self.MarkReadOnMediaPlayerCompletion
	}

	if self.MediaPlaybackRate != nil {
		user.MediaPlaybackRate = *self.MediaPlaybackRate
	}

	if self.BlockFilterEntryRules != nil {
		user.BlockFilterEntryRules = *self.BlockFilterEntryRules
	}

	if self.KeepFilterEntryRules != nil {
		user.KeepFilterEntryRules = *self.KeepFilterEntryRules
	}

	if self.AlwaysOpenExternalLinks != nil {
		user.Extra.AlwaysOpenExternalLinks = *self.AlwaysOpenExternalLinks
	}

	if self.OpenExternalLinkSameTab != nil {
		user.Extra.OpenExternalLinkSameTab = *self.OpenExternalLinkSameTab
	}

	if self.GoogleReaderPassword != nil {
		i := user.Integration()
		pw := *self.GoogleReaderPassword
		if pw != "" {
			hash, err := crypto.HashPassword(pw)
			if err != nil {
				return fmt.Errorf("model: hash google reader password: %w", err)
			}
			pw = hash
		}
		i.GoogleReaderEnabled = pw != ""
		i.GoogleReaderPassword = pw
	}

	if self.FeverToken != nil {
		user.EnableFever(*self.FeverToken)
	}
	return nil
}

func (u *User) String() string {
	return fmt.Sprintf("#%d - %s (admin=%v)", u.ID, u.Username, u.IsAdmin)
}

// UseTimezone converts last login date to the given timezone.
func (u *User) UseTimezone(tz string) {
	if u.LastLoginAt != nil {
		timezone.Convert(tz, u.LastLoginAt)
	}
}

func (u *User) AlwaysOpenExternalLinks() bool {
	return u.Extra.AlwaysOpenExternalLinks
}

func (u *User) Integration() *Integration { return &u.Extra.Integration }

func (u *User) OpenExternalLinkSameTab() bool {
	return u.Extra.OpenExternalLinkSameTab
}

func (u *User) TargetBlank() template.HTMLAttr {
	if u.OpenExternalLinkSameTab() {
		return ""
	}
	return `target="_blank"`
}

func (u *User) HasSaveEntry() bool {
	i := u.Integration()
	return i.AppriseEnabled ||
		i.ArchiveorgEnabled ||
		i.BetulaEnabled ||
		i.CuboxEnabled ||
		i.DiscordEnabled ||
		i.EspialEnabled ||
		i.InstapaperEnabled ||
		i.KarakeepEnabled ||
		i.LinkAceEnabled ||
		i.LinkdingEnabled ||
		i.LinkwardenEnabled ||
		i.NotionEnabled ||
		i.NunuxKeeperEnabled ||
		i.OmnivoreEnabled ||
		i.PinboardEnabled ||
		i.RaindropEnabled ||
		i.ReadeckEnabled ||
		i.ReadwiseEnabled ||
		i.ShaarliEnabled ||
		i.ShioriEnabled ||
		i.SlackEnabled ||
		i.WallabagEnabled ||
		i.WebhookEnabled
}

func (u *User) Operator() bool {
	return u.IsAdmin || config.Operator(u.Username)
}

func (u *User) HasStylesheet() bool {
	return strings.TrimSpace(u.Stylesheet) != ""
}

func (u *User) StylesheetHash() string {
	return crypto.HashFromString(u.Stylesheet)
}

func (u *User) HasJavascript() bool {
	return strings.TrimSpace(u.CustomJS) != ""
}

func (u *User) JavascriptHash() string {
	return crypto.HashFromString(u.CustomJS)
}

func (u *User) DarkTheme() string      { return switchTheme(u.Theme, "dark") }
func (u *User) LightTheme() string     { return switchTheme(u.Theme, "light") }
func (u *User) LightDarkTheme() string { return switchTheme(u.Theme, "system") }

func (u *User) EnableFever(pw string) {
	if pw != "" {
		pw = crypto.SHA256(u.FeverAPIKey(pw))
	}

	i := u.Integration()
	i.FeverEnabled = pw != ""
	i.FeverToken = pw
}

func (u *User) FeverAPIKey(pw string) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(u.Username+":"+pw)))
}

// Users represents a list of users.
type Users []*User

// UseTimezone converts last login timestamp of all users to the given timezone.
func (u Users) UseTimezone(tz string) {
	for _, user := range u {
		user.UseTimezone(tz)
	}
}
