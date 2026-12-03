package fetcher

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sync"
	"syscall"
	"time"

	"github.com/klauspost/compress/gzhttp"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/logging"
)

var ErrPrivateNetworkHost = errors.New(
	"reader/fetcher: refusing to access private network host")

var (
	defaultClient *http.Client
	clientOnce    sync.Once

	proxyFromEnvironment = http.ProxyFromEnvironment

	nat64WellKnownPrefix = netip.MustParsePrefix("64:ff9b::/96")
	nat64LocalUsePrefix  = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFourPrefix      = netip.MustParsePrefix("2002::/16")
)

type Client struct {
	rb *RequestBuilder

	httpClient *http.Client

	curl             []string
	enableKeepAlives bool
}

func (self *Client) build(rb *RequestBuilder) *Client {
	self.rb = rb
	if rb.feedProxy != nil {
		self.curl = rb.feedProxy.Curl
	}

	if self.customized() {
		self.httpClient = self.makeClient()
		if rb.jar != nil {
			self.httpClient.Jar = rb.jar
		}
		return self
	}

	clientOnce.Do(func() { defaultClient = self.makeClient() })
	self.httpClient = defaultClient

	if rb.jar != nil {
		self.httpClient = new(*defaultClient)
		self.httpClient.Jar = rb.jar
	}
	return self
}

func (self *Client) customized() bool {
	return self.rb.customized || len(self.curl) != 0
}

func (self *Client) makeClient() *http.Client {
	client := &http.Client{
		Transport:     self.transport(),
		CheckRedirect: checkRedirects,
	}
	return client
}

func (self *Client) transport() http.RoundTripper {
	if len(self.curl) != 0 {
		return &curlTransport{args: self.curl}
	}

	dialer := &net.Dialer{
		Timeout:        self.rb.clientTimeout,
		KeepAlive:      30 * time.Second,
		ControlContext: denyDialToPrivate,
	}

	transport := &http.Transport{
		Proxy:                 proxyFromClient,
		DialContext:           dialer.DialContext,
		TLSClientConfig:       self.rb.tlsConfig(),
		TLSHandshakeTimeout:   self.rb.clientTimeout,
		DisableKeepAlives:     self.rb.customized && !self.enableKeepAlives,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: self.rb.clientTimeout,
		ExpectContinueTimeout: time.Second,

		// Setting `DialContext` disables HTTP/2, this option forces the transport
		// to try HTTP/2 regardless.
		ForceAttemptHTTP2: true,
	}

	if self.rb.disableHTTP2 {
		transport.ForceAttemptHTTP2 = false

		// https://pkg.go.dev/net/http#hdr-HTTP_2
		//
		// Programs that must disable HTTP/2 can do so by setting
		// [Transport.TLSNextProto] (for clients) or [Server.TLSNextProto] (for
		// servers) to a non-nil, empty map.
		transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	}
	return gzhttp.Transport(transport)
}

func denyDialToPrivate(ctx context.Context, network, address string,
	_ syscall.RawConn,
) error {
	r := requestFromContext(ctx)
	if r.client.rb.allowPrivateNets || r.proxy.Host == address {
		return nil
	}

	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("split %q: %w", address, err)
	}

	addr, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("parse %q: %w", address, err)
	}

	if !privateAddr(addr) && !privateAddr6(addr) {
		return nil
	}

	reqURL := r.req.URL.String()
	ok := config.FetcherHostPermitted(address, reqURL) ||
		config.FetcherHostPermitted(host, reqURL)
	if !ok {
		return fmt.Errorf("%w: address=%q url=%q", ErrPrivateNetworkHost, address,
			reqURL)
	}
	return nil
}

func privateAddr(addr netip.Addr) bool {
	return addr.IsLinkLocalMulticast() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLoopback() ||
		addr.IsMulticast() ||
		addr.IsPrivate() ||
		addr.IsUnspecified() ||
		config.FetcherDeniedNetwork(addr.Unmap())
}

func privateAddr6(addr netip.Addr) bool {
	if nat64WellKnownPrefix.Contains(addr) {
		addrBytes := addr.As16()
		return privateAddr(netip.AddrFrom4([4]byte(addrBytes[12:])))
	}

	// The translator picks the prefix length, so only the /96 layout is accepted:
	// with bits 48 to 95 set to zero, every other layout decodes to 0.0.0.0/8.
	if nat64LocalUsePrefix.Contains(addr) {
		addrBytes := addr.As16()
		return [6]byte(addrBytes[6:12]) != [6]byte{} ||
			privateAddr(netip.AddrFrom4([4]byte(addrBytes[12:])))
	}

	if sixToFourPrefix.Contains(addr) {
		addrBytes := addr.As16()
		return privateAddr(netip.AddrFrom4([4]byte(addrBytes[2:6])))
	}
	return false
}

func proxyFromClient(req *http.Request) (*url.URL, error) {
	r := requestFromContext(req.Context())
	if u := r.client.rb.proxy(); u != nil {
		return r.WithProxy(u), nil
	}

	u, err := proxyFromEnvironment(req)
	if err != nil {
		return nil, fmt.Errorf("fetcher: proxy from env: %w", err)
	}
	return r.WithProxy(u), nil
}

func checkRedirects(r *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}

	rc := requestFromContext(r.Context())
	if rc.client.rb.withoutRedirects {
		return http.ErrUseLastResponse
	}
	return nil
}

func (self *Client) Do(req *http.Request) (*ResponseHandler, error) {
	ctx := req.Context()
	log := logging.FromContext(ctx)
	log.Debug("Making outgoing request",
		slog.String("method", req.Method),
		slog.String("url", req.URL.String()),
		slog.Any("headers", redactedHeaders(req.Header)),
		slog.Bool("without_redirects", self.rb.withoutRedirects),
		slog.Bool("use_app_client_proxy", self.rb.useClientProxy),
		slog.String("client_proxy_url", self.rb.proxyRedacted()),
		slog.Bool("ignore_tls_errors", self.rb.ignoreTLSErrors),
		slog.Bool("disable_http2", self.rb.disableHTTP2),
		slog.Bool("customized", self.rb.customized))

	hostname := req.URL.Hostname()
	if err := limits.Acquire(ctx, hostname); err != nil {
		return nil, err
	}

	rc := requestContext{client: self, req: req}
	ctx = contextWithRequest(ctx, &rc)

	ctx, cancel := context.WithTimeout(ctx, self.rb.clientTimeout)
	start := time.Now()

	//nolint:bodyclose // ResponseSemaphore.Close() it later
	resp, err := self.httpClient.Do(req.WithContext(ctx))
	if err != nil {
		limits.Release(hostname)
		cancel()
		return nil, fmt.Errorf("fetcher: do http request: %w", err)
	}

	log.Info("Got response",
		slog.Int("status_code", resp.StatusCode),
		slog.String("status", resp.Status),
		slog.Int64("content_length", resp.ContentLength),
		slog.String("proto", resp.Proto),
		slog.String("content_type", resp.Header.Get("Content-Type")),
		slog.Duration("request_time", time.Since(start)))

	//nolint:bodyclose // ResponseSemaphore.Close() it later
	return NewResponseHandler(req, afterBodyClose(resp, cancel)), nil
}

// redactedHeaders returns a copy of headers with the credential values
// replaced, for logging.
func redactedHeaders(headers http.Header) http.Header {
	names := [...]string{
		"Authorization",
		"Cookie",
		"Proxy-Authorization",
		"X-Goog-Api-Key",
	}
	var redacted http.Header
	for _, headerName := range names {
		if headers.Get(headerName) == "" {
			continue
		}
		if redacted == nil {
			redacted = headers.Clone()
		}
		redacted.Set(headerName, "<redacted>")
	}

	if redacted != nil {
		return redacted
	}
	return headers
}

func (self *Client) Request(ctx context.Context, requestURL string,
) (*ResponseHandler, error) {
	req, err := self.rb.NewRequest(ctx, requestURL)
	if err != nil {
		return nil, err
	}
	return self.Do(req)
}

func (self *Client) Close() {
	if self.customized() {
		self.httpClient.CloseIdleConnections()
	}
}
