// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package linktaco

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"miniflux.app/v2/internal/integration/client"
)

const (
	defaultGraphQLURL    = "https://api.linktaco.com/query"
	maxTags              = 10
	maxDescriptionLength = 500
)

type Client struct {
	graphqlURL string
	apiToken   string
	orgSlug    string
	tags       string
	visibility string
}

func NewClient(apiToken, orgSlug, tags, visibility string) *Client {
	if visibility == "" {
		visibility = "PUBLIC"
	}
	return &Client{
		graphqlURL: defaultGraphQLURL,
		apiToken:   apiToken,
		orgSlug:    orgSlug,
		tags:       tags,
		visibility: visibility,
	}
}

func (c *Client) CreateBookmark(ctx context.Context, entryURL, entryTitle,
	entryContent string,
) error {
	if c.apiToken == "" || c.orgSlug == "" {
		return errors.New("linktaco: missing API token or organization slug")
	}

	description := entryContent
	if len(description) > maxDescriptionLength {
		// Cut before a character that crosses the limit rather than through it.
		end := maxDescriptionLength
		for end > 0 && !utf8.RuneStart(description[end]) {
			end--
		}
		description = description[:end]
	}

	// tags (limit to 10)
	tags := strings.FieldsFunc(c.tags, func(c rune) bool {
		return c == ',' || c == ' '
	})
	if len(tags) > maxTags {
		tags = tags[:maxTags]
	}
	// tagsStr is used in GraphQL query to pass comma separated tags
	tagsStr := strings.Join(tags, ",")

	mutation := `
		mutation AddLink($input: LinkInput!) {
			addLink(input: $input) {
				id
				url
				title
			}
		}
	`

	variables := map[string]any{
		"input": map[string]any{
			"url":         entryURL,
			"title":       entryTitle,
			"description": description,
			"orgSlug":     c.orgSlug,
			"visibility":  c.visibility,
			"unread":      true,
			"starred":     false,
			"archive":     false,
			"tags":        tagsStr,
		},
	}

	requestBody, err := json.Marshal(map[string]any{
		"query":     mutation,
		"variables": variables,
	})
	if err != nil {
		return fmt.Errorf("linktaco: unable to encode request body: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.graphqlURL,
		bytes.NewReader(requestBody))
	if err != nil {
		return fmt.Errorf("linktaco: unable to create request: %w", err)
	}

	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+c.apiToken)

	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("linktaco: unable to send request: %w", err)
	}
	defer response.Close()

	if response.StatusCode() >= 400 {
		return fmt.Errorf("linktaco: unable to create bookmark: status=%d",
			response.StatusCode())
	}

	var graphqlResponse struct {
		Data   jsontext.Value   `json:"data"`
		Errors []jsontext.Value `json:"errors"`
	}

	dec := jsontext.NewDecoder(response.Body())
	if err := json.UnmarshalDecode(dec, &graphqlResponse); err != nil {
		return fmt.Errorf("linktaco: unable to decode response: %w", err)
	}

	if len(graphqlResponse.Errors) > 0 {
		// Try to extract error message
		var errorMsg string
		for _, errJSON := range graphqlResponse.Errors {
			var errObj struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(errJSON, &errObj) == nil && errObj.Message != "" {
				errorMsg = errObj.Message
				break
			}
		}
		if errorMsg == "" {
			// Fallback. Should never be reached.
			errorMsg = "GraphQL error occurred (fallback message)"
		}
		return fmt.Errorf("linktaco: %s", errorMsg)
	}
	return nil
}
