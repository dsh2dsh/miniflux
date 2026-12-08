// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package matrixbot

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/model"
)

// PushEntries pushes entries to matrix chat using integration settings provided
func PushEntries(ctx context.Context, feed *model.Feed, entries model.Entries,
	matrixBaseURL, matrixUsername, matrixPassword, matrixRoomID string,
) error {
	client := NewClient(matrixBaseURL)
	discovery, err := client.DiscoverEndpoints(ctx)
	if err != nil {
		return err
	}

	loginResponse, err := client.Login(ctx,
		discovery.HomeServerInformation.BaseURL, matrixUsername, matrixPassword)
	if err != nil {
		return err
	}

	// Each login creates a new device on the homeserver, so log out to remove it.
	defer func() {
		err := client.Logout(ctx, discovery.HomeServerInformation.BaseURL, loginResponse.AccessToken)
		if err != nil {
			logging.FromContext(ctx).Warn("Unable to log out from Matrix",
				slog.Any("error", err))
		}
	}()

	textMessages := make([]string, len(entries))
	formattedTextMessages := make([]string, len(entries))
	for i, entry := range entries {
		textMessages[i] = fmt.Sprintf(`[%s] %s - %s`,
			feed.Title, entry.Title, entry.URL)
		formattedTextMessages[i] = fmt.Sprintf(
			`<li><strong>%s</strong>: <a href=%q>%s</a></li>`,
			feed.Title, entry.URL, entry.Title)
	}

	_, err = client.SendFormattedTextMessage(
		ctx,
		discovery.HomeServerInformation.BaseURL,
		loginResponse.AccessToken,
		matrixRoomID,
		strings.Join(textMessages, "\n"),
		"<ul>"+strings.Join(formattedTextMessages, "\n")+"</ul>",
	)
	return err
}
