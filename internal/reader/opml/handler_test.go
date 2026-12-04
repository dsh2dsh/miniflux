// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package opml

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateSubscription(t *testing.T) {
	tests := []struct {
		name         string
		subscription subcription
		wantErr      bool
	}{
		{
			name: "valid feed",
			subscription: subcription{
				FeedURL:       "https://example.org/feed.xml",
				KeeplistRules: "Title=(?i)golang",
			},
			wantErr: false,
		},
		{
			name:         "unsupported URL scheme",
			subscription: subcription{FeedURL: "feed://example.org/feed.xml"},
			wantErr:      true,
		},
		{
			name:         "relative URL",
			subscription: subcription{FeedURL: "/feed.xml"},
			wantErr:      true,
		},
		{
			name: "invalid keeplist rule",
			subscription: subcription{
				FeedURL:              "https://example.org/feed.xml",
				KeepFilterEntryRules: "[",
			},
			wantErr: true,
		},
		{
			name: "invalid filter rule",
			subscription: subcription{
				FeedURL:               "https://example.org/feed.xml",
				BlockFilterEntryRules: "=foo",
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateSubscription(t.Context(), tc.subscription)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}
