// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"
	"testing"

	"github.com/dsh2dsh/feedparsers"
	"github.com/stretchr/testify/assert"
)

func TestDetectRDF(t *testing.T) {
	data := `<?xml version="1.0"?><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns="http://my.netscape.com/rdf/simple/0.9/"></rdf:RDF>`
	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeRSS, format)
}

func TestDetectRSS(t *testing.T) {
	data := `<?xml version="1.0"?><rss version="2.0"><channel></channel></rss>`
	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeRSS, format)
}

func TestDetectAtom10(t *testing.T) {
	data := `<?xml version="1.0" encoding="utf-8"?><feed xmlns="http://www.w3.org/2005/Atom"></feed>`
	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeAtom, format)
}

func TestDetectAtom03(t *testing.T) {
	data := `<?xml version="1.0" encoding="utf-8"?><feed version="0.3" xmlns="http://purl.org/atom/ns#" xmlns:dc="http://purl.org/dc/elements/1.1/" xml:lang="en"></feed>`
	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeAtom, format)
}

func TestDetectAtomWithISOCharset(t *testing.T) {
	data := `<?xml version="1.0" encoding="ISO-8859-15"?><feed xmlns="http://www.w3.org/2005/Atom"></feed>`
	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeAtom, format)
}

func TestDetectJSON(t *testing.T) {
	data := `
	{
		"version" : "https://jsonfeed.org/version/1",
		"title" : "Example"
	}
	`
	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeJSON, format)
}

func TestDetectUnknown(t *testing.T) {
	data := `
	<!DOCTYPE html> <html> </html>
	`
	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeUnknown, format)
}

func TestDetectJSONWithLargeLeadingWhitespace(t *testing.T) {
	leadingWhitespace := strings.Repeat(" ", 10000)
	data := leadingWhitespace + `{
		"version" : "https://jsonfeed.org/version/1",
		"title" : "Example with lots of leading whitespace"
	}`

	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeJSON, format)
}

func TestDetectJSONWithMixedWhitespace(t *testing.T) {
	leadingWhitespace := strings.Repeat("\n\t  ", 10000)
	data := leadingWhitespace + `{
		"version" : "https://jsonfeed.org/version/1",
		"title" : "Example with mixed whitespace"
	}`

	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeJSON, format)
}

func TestDetectOnlyWhitespace(t *testing.T) {
	data := strings.Repeat(" \t\n\r", 10000)

	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeUnknown, format)
}

func TestDetectJSONSmallerThanBuffer(t *testing.T) {
	data := `{"version":"1"}` // This is only 15 bytes, well below the 32-byte buffer
	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeJSON, format)
}

func TestDetectJSONWithWhitespaceSmallerThanBuffer(t *testing.T) {
	data := `  {"title":"test"}  `
	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeJSON, format)
}

func TestDetectJSONWithUTF8BOM(t *testing.T) {
	data := "\xEF\xBB\xBF" + `{"version":"https://jsonfeed.org/version/1.1","title":"Example"}`
	format := feedparsers.DetectFeedBytes([]byte(data))
	assert.Equal(t, feedparsers.FeedTypeJSON, format)
}
