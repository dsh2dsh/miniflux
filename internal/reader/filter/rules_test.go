package filter

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNew_validate(t *testing.T) {
	tests := []struct {
		name    string
		rules   string
		wantErr bool
	}{
		{"empty rules", "", false},
		{
			"every field with a regex",
			"EntryTitle=(?i)golang\nEntryURL=example\\.org\nEntryCommentsURL=news\nEntryContent=sponsored\nEntryAuthor=^Alice$\nEntryTag=go",
			false,
		},
		{
			"every date pattern",
			"EntryDate=future\nEntryDate=before:2024-01-01\nEntryDate=after:2024-01-01\nEntryDate=between:2024-01-01,2024-02-01\nEntryDate=max-age:30d\nEntryDate=max-age:12h",
			false,
		},
		{"trailing newline", "EntryTitle=foo\n", false},
		{"CRLF line breaks", "EntryTitle=foo\r\nEntryAuthor=bar\r\n", false},
		{"blank lines", "\nEntryTitle=foo\n\n   \nEntryAuthor=bar", false},
		{"spaces around the separator", "  EntryTitle  =  foo  ", false},
		{"unknown field", "Unknown=foo", true},
		{"field name with a suffix", "EntryTitleX=foo", true},
		{"no field and no separator", "foo", true},
		{"wrong separator", "EntryTitle:foo", true},
		{"field name only", "EntryTitle", true},
		{"empty pattern", "EntryTitle=", true},
		{"blank pattern", "EntryDate=   ", true},
		{"invalid regex", "EntryTitle=[", true},
		{"invalid max-age duration", "EntryDate=max-age:30days", true},
		{"invalid calendar date", "EntryDate=before:2024-13-45", true},
		{"unknown date pattern", "EntryDate=last-week", true},
		{"date keyword is case-sensitive", "EntryDate=Future", true},
		{"between with one date", "EntryDate=between:2024-01-01", true},
		{
			"between with a space after the comma",
			"EntryDate=between:2024-01-01, 2024-02-01",
			true,
		},
		{"line numbers count blank lines", "EntryTitle=a\n\nEntryDate=bad", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := New(tt.rules)
			if tt.wantErr {
				require.Error(t, err, "rules: %s", tt.rules)
				require.Nil(t, f)
				return
			}
			require.NoError(t, err, "rules: %s", tt.rules)
			require.NotNil(t, f)
		})
	}
}
