package fetcher

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalizedErrorWithInvalidCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()

	trustedCertificates := x509.NewCertPool()
	trustedCertificates.AddCert(server.Certificate())

	tests := []struct {
		name      string
		tlsConfig *tls.Config
	}{
		{"expired certificate", &tls.Config{
			RootCAs: trustedCertificates,
			Time: func() time.Time {
				return server.Certificate().NotAfter.Add(time.Hour)
			},
		}},
		{"unknown authority", &tls.Config{RootCAs: x509.NewCertPool()}},
		{"wrong hostname", &tls.Config{
			RootCAs:    trustedCertificates,
			ServerName: "miniflux.app",
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, server.URL, nil)
			require.NoError(t, err)

			client := &http.Client{
				Transport: &http.Transport{TLSClientConfig: tt.tlsConfig},
			}

			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
			}

			lerr := LocalizedError(err)
			require.Error(t, lerr)

			message := lerr.Translate("en_US")
			assert.True(t, strings.HasPrefix(message, "TLS error:"),
				"Expected a TLS error: got %q", message)
		})
	}
}
