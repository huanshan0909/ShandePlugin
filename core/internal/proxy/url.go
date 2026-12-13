package proxy

import (
	"net/http"
	"strings"

	"github.com/shande/shande-switch/core/internal/config"
)

// BuildUpstreamURL smartly combines a provider's BaseURL (which may or may not end in /v1)
// with an API suffix like "/v1/messages", "/v1/chat/completions", or "/v1/responses".
func BuildUpstreamURL(baseURL, endpointPath, rawQuery string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	path := "/" + strings.TrimLeft(endpointPath, "/")

	// Avoid /v1/v1/... duplication for relays whose base URL already ends with /v1
	if strings.HasSuffix(strings.ToLower(base), "/v1") && strings.HasPrefix(strings.ToLower(path), "/v1/") {
		path = path[3:]
	}
	full := base + path
	if rawQuery != "" {
		full += "?" + rawQuery
	}
	return full
}

// ApplyProviderAuth strips client virtual keys and attaches upstream credentials cleanly.
func ApplyProviderAuth(dst http.Header, p config.Provider) {
	dst.Del("Authorization")
	dst.Del("X-Api-Key")
	dst.Del("x-api-key")
	dst.Del("Host")

	switch p.AuthStyle {
	case config.AuthXAPIKey:
		if p.APIKey != "" {
			dst.Set("x-api-key", p.APIKey)
		}
		if p.Protocol == config.ProtocolAnthropic && dst.Get("anthropic-version") == "" {
			dst.Set("anthropic-version", "2023-06-01")
		}
	case config.AuthCustom:
		hdr := strings.TrimSpace(p.CustomAuthHeader)
		if hdr == "" {
			hdr = "Authorization"
		}
		if p.APIKey != "" {
			dst.Set(hdr, p.APIKey)
		}
	default: // bearer
		if p.APIKey != "" {
			if strings.HasPrefix(strings.ToLower(p.APIKey), "bearer ") {
				dst.Set("Authorization", p.APIKey)
			} else {
				dst.Set("Authorization", "Bearer "+p.APIKey)
			}
		}
	}

	for k, v := range p.ExtraHeaders {
		if strings.TrimSpace(k) != "" {
			dst.Set(k, v)
		}
	}
}

// ExtractVirtualProfile checks Authorization or x-api-key for "sk-shande-<profile>" virtual keys.
func ExtractVirtualProfile(headers http.Header) string {
	candidates := []string{
		headers.Get("x-api-key"),
		headers.Get("Authorization"),
	}
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if strings.HasPrefix(strings.ToLower(c), "bearer ") {
			c = strings.TrimSpace(c[7:])
		}
		if strings.HasPrefix(c, "sk-shande-") {
			rest := strings.TrimPrefix(c, "sk-shande-")
			if idx := strings.Index(rest, "-"); idx > 0 {
				// allow sk-shande-<slug>-<random> or sk-shande-<slug>
				// if suffix looks like a short token or user typed just slug, check exact match in caller
				return rest
			}
			return rest
		}
	}
	return ""
}
