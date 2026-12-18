package proxy

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// allowedHosts returns the Host header values the proxy accepts: the listen
// address and localhost with the same port, plus the loopback IPs when it
// listens on localhost. Anything else may be DNS rebinding: a web page whose
// own name resolves to 127.0.0.1.
func allowedHosts(listen string) (map[string]bool, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return nil, fmt.Errorf("invalid listen address %q: %w", listen, err)
	}
	hosts := []string{host, "localhost"}
	if strings.EqualFold(host, "localhost") {
		hosts = append(hosts, "127.0.0.1", "::1")
	}
	allow := map[string]bool{}
	for _, h := range hosts {
		allow[strings.ToLower(net.JoinHostPort(h, port))] = true
		if port == "80" {
			// Clients leave the default port out.
			if strings.Contains(h, ":") {
				h = "[" + h + "]"
			}
			allow[strings.ToLower(h)] = true
		}
	}
	return allow, nil
}

// refuse returns why a request is not allowed in, or "" if it may be.
func (p *Proxy) refuse(r *http.Request) string {
	if !p.allowHost[strings.ToLower(r.Host)] {
		return fmt.Sprintf("agw-token proxy refuses requests for host %q", r.Host)
	}
	// Harnesses are not browsers. A browser request from a web page carries
	// Origin (always on cross-origin and on POST) or Sec-Fetch-Site.
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return "agw-token proxy refuses requests from web pages"
	}
	if r.Method == http.MethodOptions {
		return "agw-token proxy does not allow cross-origin requests"
	}
	return ""
}

// hasKey reports whether the request carries the local key in any of the
// places a harness may put an API key.
func (p *Proxy) hasKey(r *http.Request) bool {
	want := []byte(p.opts.Key)
	match := func(got string) bool {
		return got != "" && subtle.ConstantTimeCompare([]byte(got), want) == 1
	}
	if auth := r.Header.Get("Authorization"); auth != "" {
		scheme, cred, ok := strings.Cut(auth, " ")
		if ok && strings.EqualFold(scheme, "Bearer") && match(strings.TrimSpace(cred)) {
			return true
		}
	}
	for _, h := range credentialHeaders[1:] {
		if match(r.Header.Get(h)) {
			return true
		}
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	return err == nil && slices.ContainsFunc(q["key"], match)
}

// writeError answers with a JSON error that the OpenAI, Anthropic and Gemini
// clients all show: they read error.message, and Anthropic's also type.
func writeError(w http.ResponseWriter, code int, typ, status, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "error",
		"error": map[string]any{
			"type":    typ,
			"code":    code,
			"status":  status,
			"message": msg,
		},
	})
}
