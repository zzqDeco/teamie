// Package upstream implements SSRF-safe outbound HTTP transport for LLM providers and Tavily web search.
package upstream

import (
	"crypto/tls"
	"net/http"
	"time"

	"teamie/pkg/netguard"
)

// NewHTTPClient creates an SSRF-safe *http.Client that resolves and pins only
// globally routable public IP addresses and disables environment proxies and redirects.
func NewHTTPClient() *http.Client {
	tr := &http.Transport{
		Proxy:                  nil,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		MaxIdleConns:           2,
		MaxIdleConnsPerHost:    1,
		IdleConnTimeout:        30 * time.Second,
		TLSHandshakeTimeout:    5 * time.Second,
		MaxResponseHeaderBytes: 32768,
		DialContext: netguard.NewPinnedDialContext(netguard.DialConfig{
			DialTimeout:    5 * time.Second,
			KeepAlive:      30 * time.Second,
			ResolveTimeout: 5 * time.Second,
		}),
	}
	return &http.Client{
		Transport:     tr,
		CheckRedirect: netguard.NoRedirects,
	}
}
