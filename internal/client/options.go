// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package client

import "net/http"

type Option func(*request)

// WithAPIKey sets the API key for the client.
func WithAPIKey(apiKey string) Option {
	return func(r *request) {
		r.apiKey = apiKey
	}
}

// WithHTTPClient sets the HTTP client for the client.
func WithHTTPClient(client *http.Client) Option {
	return func(r *request) {
		r.client = client
	}
}
