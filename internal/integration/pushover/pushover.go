// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package pushover

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/reader/fetcher"
)

const defaultPushoverURL = "https://api.pushover.net"

type Client struct {
	prefix string

	token  string
	user   string
	device string

	priority int
}

type message struct {
	Token string `json:"token"`
	User  string `json:"user"`

	Title    string `json:"title"`
	Message  string `json:"message"`
	Priority int    `json:"priority"`

	URL      string `json:"url"`
	URLTitle string `json:"url_title"`
	Device   string `json:"device,omitempty"`
}

type errorResponse struct {
	User    string   `json:"user"`
	Errors  []string `json:"errors"`
	Status  int      `json:"status"`
	Request string   `json:"request"`
}

func NewClient(user, token string, priority int, device, urlPrefix string) *Client {
	if urlPrefix == "" {
		urlPrefix = defaultPushoverURL
	}
	if priority < -2 {
		priority = -2
	}
	if priority > 2 {
		priority = 2
	}

	return &Client{
		user:     user,
		token:    token,
		device:   device,
		prefix:   urlPrefix,
		priority: priority,
	}
}

func (c *Client) SendMessages(ctx context.Context, feed *model.Feed,
	entries model.Entries,
) error {
	if c.token == "" || c.user == "" {
		return errors.New("pushover token and user are required")
	}
	for _, entry := range entries {
		msg := &message{
			User:   c.user,
			Token:  c.token,
			Device: c.device,

			Message:  entry.Title,
			Title:    feed.Title,
			Priority: c.priority,
			URL:      entry.URL,
		}

		slog.Debug("Sending Pushover message",
			slog.Int("priority", msg.Priority),
			slog.String("message", msg.Message),
			slog.String("entry_url", msg.URL),
		)

		if err := c.makeRequest(ctx, msg); err != nil {
			return fmt.Errorf("pushover: unable to send message: %w", err)
		}
	}

	return nil
}

func (c *Client) makeRequest(ctx context.Context, payload *message) error {
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("pushover: unable to encode request body: %w", err)
	}

	url := c.prefix + "/1/messages.json"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url,
		bytes.NewBuffer(jsonData))
	if err != nil {
		return fmt.Errorf("pushover: unable to create request: %w", err)
	}

	req.Header.Add("Content-Type", "application/json")
	resp, err := fetcher.Do(req, fetcher.WithIntegrationDefaults())
	if err != nil {
		return fmt.Errorf("pushover: unable to send request: %w", err)
	}
	defer resp.Close()

	if resp.StatusCode() >= http.StatusBadRequest {
		errorMessage := resp.Status()

		var errResp errorResponse
		dec := jsontext.NewDecoder(resp.Body())
		if err := json.UnmarshalDecode(dec, &errResp); err == nil {
			if len(errResp.Errors) > 0 {
				errorMessage = strings.Join(errResp.Errors, ",")
			}
		}
		return fmt.Errorf("pushover: API error: status=%d %s",
			resp.StatusCode(), errorMessage)
	}
	return nil
}
