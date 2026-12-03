package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"miniflux.app/v2/internal/model"
)

func Test_contentSecurityPolicy_Content(t *testing.T) {
	const (
		defaultPolicy = `default-src 'none'; ` +
			`connect-src 'self'; ` +
			`frame-src *; ` +
			`img-src * data:; ` +
			`manifest-src 'self'; ` +
			`media-src *; ` +
			`script-src 'nonce-1234' 'strict-dynamic'; ` +
			`style-src 'nonce-1234'`

		externalFontPolicy = `default-src 'none'; ` +
			`connect-src 'self'; ` +
			`font-src test.com; ` +
			`frame-src *; ` +
			`img-src * data:; ` +
			`manifest-src 'self'; ` +
			`media-src *; ` +
			`script-src 'nonce-1234' 'strict-dynamic'; ` +
			`style-src 'nonce-1234'`
	)

	scenarios := []struct {
		name string
		user *model.User
		want string
	}{
		{"no user", nil, defaultPolicy},
		{"no external font hosts", &model.User{}, defaultPolicy},
		{
			"stylesheet without external font hosts",
			&model.User{Stylesheet: "a {color: red;}"},
			defaultPolicy,
		},
		{
			"external font hosts",
			&model.User{ExternalFontHosts: "test.com"},
			externalFontPolicy,
		},
		{
			"custom JavaScript keeps the policy",
			&model.User{
				ExternalFontHosts: "test.com",
				CustomJS:          "alert(1)",
			},
			externalFontPolicy,
		},
		{
			"external font hosts with a stylesheet",
			&model.User{
				ExternalFontHosts: "test.com",
				Stylesheet:        "a {color: red;}",
			},
			`default-src 'none'; ` +
				`connect-src 'self'; ` +
				`font-src test.com; ` +
				`frame-src *; ` +
				`img-src * data:; ` +
				`manifest-src 'self'; ` +
				`media-src *; ` +
				`script-src 'nonce-1234' 'strict-dynamic'; ` +
				`style-src 'nonce-1234' test.com`,
		},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			csp := contentSecurityPolicy{nonce: "1234"}
			assert.Equal(t, scenario.want, csp.Content(scenario.user),
				"Unexpected policy")
		})
	}
}
