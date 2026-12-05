// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package model

// Integration represents user integration settings.
type Integration struct {
	AppriseEnabled                   bool   `json:"apprise_enabled,omitzero"`
	AppriseServicesURL               string `json:"apprise_services_url,omitempty"`
	AppriseURL                       string `json:"apprise_url,omitempty"`
	ArchiveorgEnabled                bool   `json:"archiveorg_enabled,omitzero"`
	BetulaEnabled                    bool   `json:"betula_enabled,omitzero"`
	BetulaToken                      string `json:"betula_token,omitempty"`
	BetulaURL                        string `json:"betula_url,omitempty"`
	CuboxAPILink                     string `json:"cubox_api_link,omitempty"`
	CuboxEnabled                     bool   `json:"cubox_enabled,omitzero"`
	DiscordEnabled                   bool   `json:"discord_enabled,omitzero"`
	DiscordWebhookLink               string `json:"discord_webhook_link,omitempty"`
	EspialAPIKey                     string `json:"espial_api_key,omitempty"`
	EspialEnabled                    bool   `json:"espial_enabled,omitzero"`
	EspialTags                       string `json:"espial_tags,omitempty"`
	EspialURL                        string `json:"espial_url,omitempty"`
	FeverEnabled                     bool   `json:"fever_enabled,omitzero"`
	FeverToken                       string `json:"fever_token,omitempty"`
	GoogleReaderEnabled              bool   `json:"googlereader_enabled,omitzero"`
	GoogleReaderPassword             string `json:"googlereader_password,omitempty"`
	GotifyEnabled                    bool   `json:"gotify_enabled,omitzero"`
	GotifyPriority                   int    `json:"gotify_priority,omitzero"`
	GotifyToken                      string `json:"gotify_token,omitempty"`
	GotifyURL                        string `json:"gotify_url,omitempty"`
	InstapaperEnabled                bool   `json:"instapaper_enabled,omitzero"`
	InstapaperPassword               string `json:"instapaper_password,omitempty"`
	InstapaperUsername               string `json:"instapaper_username,omitempty"`
	KarakeepAPIKey                   string `json:"karakeep_api_key,omitempty"`
	KarakeepEnabled                  bool   `json:"karakeep_enabled,omitzero"`
	KarakeepURL                      string `json:"karakeep_url,omitempty"`
	KarakeepTags                     string `json:"karakeep_tags,omitempty"`
	LinkAceAPIKey                    string `json:"linkace_api_key,omitempty"`
	LinkAceCheckDisabled             bool   `json:"linkace_check_disabled,omitzero"`
	LinkAceEnabled                   bool   `json:"linkace_enabled,omitzero"`
	LinkAcePrivate                   bool   `json:"linkace_is_private,omitzero"`
	LinkAceTags                      string `json:"linkace_tags,omitempty"`
	LinkAceURL                       string `json:"linkace_url,omitempty"`
	LinkdingAPIKey                   string `json:"linkding_api_key,omitempty"`
	LinkdingEnabled                  bool   `json:"linkding_enabled,omitzero"`
	LinkdingMarkAsUnread             bool   `json:"linkding_mark_as_unread,omitzero"`
	LinkdingTags                     string `json:"linkding_tags,omitempty"`
	LinkdingURL                      string `json:"linkding_url,omitempty"`
	LinktacoEnabled                  bool   `json:"linktaco_enabled,omitzero"`
	LinktacoAPIToken                 string `json:"linktaco_api_token,omitempty"`
	LinktacoOrgSlug                  string `json:"linktaco_org_slug,omitempty"`
	LinktacoTags                     string `json:"linktaco_tags,omitempty"`
	LinktacoVisibility               string `json:"linktaco_visibility,omitempty"`
	LinkwardenAPIKey                 string `json:"linkwarden_api_key,omitempty"`
	LinkwardenCollectionID           *int64 `json:"linkwarden_collection_id,omitzero"`
	LinkwardenEnabled                bool   `json:"linkwarden_enabled,omitzero"`
	LinkwardenURL                    string `json:"linkwarden_url,omitempty"`
	MatrixBotChatID                  string `json:"matrix_bot_chat_id,omitempty"`
	MatrixBotEnabled                 bool   `json:"matrix_bot_enabled,omitzero"`
	MatrixBotPassword                string `json:"matrix_bot_password,omitempty"`
	MatrixBotURL                     string `json:"matrix_bot_url,omitempty"`
	MatrixBotUser                    string `json:"matrix_bot_user,omitempty"`
	NotionEnabled                    bool   `json:"notion_enabled,omitzero"`
	NotionPageID                     string `json:"notion_page_id,omitempty"`
	NotionToken                      string `json:"notion_token,omitempty"`
	NtfyAPIToken                     string `json:"ntfy_api_token,omitempty"`
	NtfyEnabled                      bool   `json:"ntfy_enabled,omitzero"`
	NtfyIconURL                      string `json:"ntfy_icon_url,omitempty"`
	NtfyInternalLinks                bool   `json:"ntfy_internal_links,omitzero"`
	NtfyPassword                     string `json:"ntfy_password,omitempty"`
	NtfyTopic                        string `json:"ntfy_topic,omitempty"`
	NtfyURL                          string `json:"ntfy_url,omitempty"`
	NtfyUsername                     string `json:"ntfy_username,omitempty"`
	NunuxKeeperAPIKey                string `json:"nunux_keeper_api_key,omitempty"`
	NunuxKeeperEnabled               bool   `json:"nunux_keeper_enabled,omitzero"`
	NunuxKeeperURL                   string `json:"nunux_keeper_url,omitempty"`
	OmnivoreAPIKey                   string `json:"omnivore_api_key,omitempty"`
	OmnivoreEnabled                  bool   `json:"omnivore_enabled,omitzero"`
	OmnivoreURL                      string `json:"omnivore_url,omitempty"`
	PinboardEnabled                  bool   `json:"pinboard_enabled,omitzero"`
	PinboardMarkAsUnread             bool   `json:"pinboard_mark_as_unread,omitzero"`
	PinboardTags                     string `json:"pinboard_tags,omitempty"`
	PinboardToken                    string `json:"pinboard_token,omitempty"`
	PushoverDevice                   string `json:"pushover_device,omitempty"`
	PushoverEnabled                  bool   `json:"pushover_enabled,omitzero"`
	PushoverPrefix                   string `json:"pushover_prefix,omitempty"`
	PushoverToken                    string `json:"pushover_token,omitempty"`
	PushoverUser                     string `json:"pushover_user,omitempty"`
	RSSBridgeEnabled                 bool   `json:"rssbridge_enabled,omitzero"`
	RSSBridgeToken                   string `json:"rssbridge_token,omitempty"`
	RSSBridgeURL                     string `json:"rssbridge_url,omitempty"`
	RaindropCollectionID             string `json:"raindrop_collection_id,omitempty"`
	RaindropEnabled                  bool   `json:"raindrop_enabled,omitzero"`
	RaindropTags                     string `json:"raindrop_tags,omitempty"`
	RaindropToken                    string `json:"raindrop_token,omitempty"`
	ReadeckAPIKey                    string `json:"readeck_api_key,omitempty"`
	ReadeckEnabled                   bool   `json:"readeck_enabled,omitzero"`
	ReadeckLabels                    string `json:"readeck_labels,omitempty"`
	ReadeckOnlyURL                   bool   `json:"readeck_only_url,omitzero"`
	ReadeckPushEnabled               bool   `json:"readeck_push_enabled,omitzero"`
	ReadeckURL                       string `json:"readeck_url,omitempty"`
	ReadwiseAPIKey                   string `json:"readwise_api_key,omitempty"`
	ReadwiseEnabled                  bool   `json:"readwise_enabled,omitzero"`
	ShaarliAPISecret                 string `json:"shaarli_api_secret,omitempty"`
	ShaarliEnabled                   bool   `json:"shaarli_enabled,omitzero"`
	ShaarliURL                       string `json:"shaarli_url,omitempty"`
	ShioriEnabled                    bool   `json:"shiori_enabled,omitzero"`
	ShioriPassword                   string `json:"shiori_password,omitempty"`
	ShioriURL                        string `json:"shiori_url,omitempty"`
	ShioriUsername                   string `json:"shiori_username,omitempty"`
	SlackEnabled                     bool   `json:"slack_enabled,omitzero"`
	SlackWebhookLink                 string `json:"slack_webhook_link,omitempty"`
	TelegramBotChatID                string `json:"telegram_bot_chat_id,omitempty"`
	TelegramBotDisableButtons        bool   `json:"telegram_bot_disable_buttons,omitzero"`
	TelegramBotDisableNotification   bool   `json:"telegram_bot_disable_notification,omitzero"`
	TelegramBotDisableWebPagePreview bool   `json:"telegram_bot_disable_web_page_preview,omitzero"`
	TelegramBotEnabled               bool   `json:"telegram_bot_enabled,omitzero"`
	TelegramBotToken                 string `json:"telegram_bot_token,omitempty"`
	TelegramBotTopicID               *int64 `json:"telegram_bot_topic_id,omitzero"`
	WallabagClientID                 string `json:"wallabag_client_id,omitempty"`
	WallabagClientSecret             string `json:"wallabag_client_secret,omitempty"`
	WallabagEnabled                  bool   `json:"wallabag_enabled,omitzero"`
	WallabagOnlyURL                  bool   `json:"wallabag_only_url,omitzero"`
	WallabagPassword                 string `json:"wallabag_password,omitempty"`
	WallabagTags                     string `json:"wallabag_tags,omitempty"`
	WallabagURL                      string `json:"wallabag_url,omitempty"`
	WallabagUsername                 string `json:"wallabag_username,omitempty"`
	WebhookEnabled                   bool   `json:"webhook_enabled,omitzero"`
	WebhookSecret                    string `json:"webhook_secret,omitempty"`
	WebhookURL                       string `json:"webhook_url,omitempty"`
}

func (self *Integration) RSSBridgeURLIfEnabled() string {
	if self.RSSBridgeEnabled {
		return self.RSSBridgeURL
	}
	return ""
}

func (self *Integration) RSSBridgeTokenIfEnabled() string {
	if self.RSSBridgeEnabled {
		return self.RSSBridgeToken
	}
	return ""
}
