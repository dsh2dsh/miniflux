// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package googlereader

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStreamTypeString(t *testing.T) {
	scenarios := map[StreamType]string{
		NoStream:       "NoStream",
		FeedStream:     "FeedStream",
		LikeStream:     "LikeStream",
		StreamType(42): "StreamType(42)",
		StreamType(-1): "StreamType(-1)",
	}

	for streamType, expected := range scenarios {
		if result := streamType.String(); result != expected {
			t.Errorf(`Unexpected result for stream type %d, got %q instead of %q`, int(streamType), result, expected)
		}
	}
}

func TestGetStream(t *testing.T) {
	const userID = int64(42)
	scenarios := []struct {
		streamID string
		expected Stream
	}{
		{"", Stream{NoStream, ""}},
		{"feed/123", Stream{FeedStream, "123"}},
		{"feed/https://example.org/feed.xml", Stream{FeedStream, "https://example.org/feed.xml"}},
		{"user/-/state/com.google/read", Stream{ReadStream, ""}},
		{"user/-/state/com.google/starred", Stream{StarredStream, ""}},
		{"user/-/state/com.google/reading-list", Stream{ReadingListStream, ""}},
		{"user/-/state/com.google/kept-unread", Stream{KeptUnreadStream, ""}},
		{"user/-/state/com.google/broadcast", Stream{BroadcastStream, ""}},
		{"user/-/state/com.google/broadcast-friends", Stream{BroadcastFriendsStream, ""}},
		{"user/-/state/com.google/like", Stream{LikeStream, ""}},
		{"user/42/state/com.google/read", Stream{ReadStream, ""}},
		{"user/42/state/com.google/reading-list", Stream{ReadingListStream, ""}},
		{"user/-/label/Tech", Stream{LabelStream, "Tech"}},
		{"user/42/label/Tech News", Stream{LabelStream, "Tech News"}},
		{"user/-/label/", Stream{LabelStream, ""}},
	}
	for _, scenario := range scenarios {
		result, err := getStream(scenario.streamID, userID)
		require.NoError(t, err, "Unexpected error for stream %q",
			scenario.streamID)
		assert.Equal(t, scenario.expected, result, "Unexpected stream for %q",
			scenario.streamID)
	}
}

func TestGetStreamRejectsInvalidStreams(t *testing.T) {
	const userID = int64(42)
	for _, streamID := range []string{
		"invalid",
		"user/-/state/com.google/unknown",
		"user/42/state/com.google/unknown",
		// Another user's ID is not interchangeable with "-".
		"user/7/state/com.google/read",
		"user/7/label/Tech",
	} {
		result, err := getStream(streamID, userID)
		require.Error(t, err, "Expected an error for stream %q, got %v",
			streamID, result)
	}
}

func TestGetStreams(t *testing.T) {
	result, err := getStreams([]string{"feed/1", "user/-/label/Tech", "user/-/state/com.google/starred"}, 42)
	require.NoError(t, err)

	expected := []Stream{{FeedStream, "1"}, {LabelStream, "Tech"}, {StarredStream, ""}}
	assert.Equal(t, expected, result, "Unexpected streams")

	result, err = getStreams(nil, 42)
	require.NoError(t, err)
	assert.Equal(t, []Stream{}, result, "Expected an empty non-nil slice")

	result, err = getStreams([]string{"feed/1", "invalid"}, 42)
	require.Error(t, err, "Expected an error when one of the streams is invalid")
	assert.Empty(t, result, "Expected no streams on error")
}

func TestGetFeedID(t *testing.T) {
	scenarios := []struct {
		name        string
		stream      Stream
		expected    int64
		expectError bool
	}{
		{"valid feed ID", Stream{Type: FeedStream, ID: "123"}, 123, false},
		{"zero feed ID", Stream{Type: FeedStream, ID: "0"}, 0, true},
		{"negative feed ID", Stream{Type: FeedStream, ID: "-1"}, 0, true},
		{"non-numeric feed ID", Stream{Type: FeedStream, ID: "abc"}, 0, true},
		{"empty feed ID", Stream{Type: FeedStream, ID: ""}, 0, true},
		{"label stream with a numeric ID", Stream{Type: LabelStream, ID: "123"}, 0, true},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			feedID, err := getFeedID(scenario.stream)

			if scenario.expectError {
				require.Error(t, err, "Expected an error")
				return
			}

			require.NoError(t, err, "Unexpected error")
			assert.Equal(t, scenario.expected, feedID, "Unexpected feed ID")
		})
	}
}
