package ui

import (
	"crypto/rand"
	"strings"

	"miniflux.app/v2/internal/model"
)

type contentSecurityPolicy struct {
	nonce string
}

func (self *contentSecurityPolicy) Nonce() string {
	if self.nonce == "" {
		self.nonce = rand.Text()
	}
	return self.nonce
}

func (self *contentSecurityPolicy) Content(user *model.User) string {
	nonce := self.Nonce()

	var fontSrc string
	styleSrc := "'nonce-" + nonce + "'"

	if user != nil && user.ExternalFontHosts != "" {
		fontSrc = user.ExternalFontHosts
		if user.Stylesheet != "" {
			styleSrc += " " + user.ExternalFontHosts
		}
	}

	directives := [...][2]string{
		{"default-src", "'none'"},
		{"connect-src", "'self'"},
		{"font-src", fontSrc},
		{"frame-src", "*"},
		{"img-src", "* data:"},
		{"manifest-src", "'self'"},
		{"media-src", "*"},
		// {"require-trusted-types-for", "'script'"},
		{"script-src", "'nonce-" + nonce + "' 'strict-dynamic'"},
		{"style-src", styleSrc},
		// {"trusted-types", "html url"},
	}

	policy := make([]string, 0, len(directives))
	for _, directive := range directives {
		// font-src is only set when the user has external font hosts.
		if directive[1] != "" {
			policy = append(policy, directive[0]+" "+directive[1])
		}
	}
	return strings.Join(policy, "; ")
}
