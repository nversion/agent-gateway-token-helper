// Command fake-oidc runs the fake OIDC provider from internal/oidctest over
// plain HTTP on a loopback address, for trying agw-token or a harness
// integration without a real identity provider:
//
//	fake-oidc --addr 127.0.0.1:9999 &
//	agw-token --issuer http://127.0.0.1:9999 --client-id agw-test-client
//
// It also serves a stand-in gateway under /gateway/ for trying "agw-token proxy"
// without a real one: it answers every request with what arrived, including who
// the bearer token was issued to. A query with alt=sse, as Gemini CLI sends for
// streaming, gets a few server-sent events a second apart.
//
//	agw-token proxy --issuer http://127.0.0.1:9999 --client-id agw-test-client \
//	    --gateway http://127.0.0.1:9999/gateway
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/nversion/agent-gateway-token-helper/internal/idtoken"
	"github.com/nversion/agent-gateway-token-helper/internal/oidctest"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:9999", "loopback address to listen on")
	clientID := flag.String("client-id", oidctest.DefaultClientID, "accepted client ID")
	clientSecret := flag.String("client-secret", "", "required client secret (empty: public client)")
	subject := flag.String("subject", "alice", "sub claim of issued tokens")
	email := flag.String("email", "alice@example.com", "email claim of issued tokens")
	ttl := flag.Duration("ttl", time.Hour, "lifetime of issued tokens")
	rotate := flag.Bool("rotate-refresh-tokens", false, "issue a new refresh token on every refresh")
	entraTenant := flag.String("entra-tenant-id", "", "mimic Entra ID multi-tenant issuers with this tenant ID")
	flag.Parse()

	if err := run(*addr, oidctest.Options{
		ClientID:            *clientID,
		ClientSecret:        *clientSecret,
		User:                oidctest.User{Subject: *subject, Email: *email},
		TokenTTL:            *ttl,
		RotateRefreshTokens: *rotate,
		EntraTenantID:       *entraTenant,
		Logf:                log.Printf,
	}); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "fake-oidc: %v\n", err)
		os.Exit(1)
	}
}

func run(addr string, opts oidctest.Options) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("refusing to listen on a non-loopback address: this provider signs tokens for anyone")
	}

	p, err := oidctest.New(opts)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	p.SetBaseURL("http://" + l.Addr().String())
	log.Printf("issuer: %s", p.Issuer())
	log.Printf("client id: %s", p.ClientID())
	log.Printf("gateway: %s/gateway", p.BaseURL())
	mux := http.NewServeMux()
	mux.Handle("/gateway/", http.StripPrefix("/gateway", http.HandlerFunc(gateway)))
	mux.Handle("/", p.Handler())
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	return srv.Serve(l)
}

// echo is what the stand-in gateway answers. It holds no credential: the token
// itself is never echoed.
type echo struct {
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	Query      string    `json:"query,omitempty"`
	Subject    string    `json:"subject"`
	Email      string    `json:"email,omitempty"`
	Expires    time.Time `json:"expires"`
	OtherCreds []string  `json:"other_credential_headers,omitempty"`
}

// gateway answers like a gateway that checks for a bearer ID token. It decodes
// the token without verifying it: this is a development aid, not a gateway.
func gateway(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	claims, err := idtoken.Parse(raw)
	if !ok || err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "no bearer ID token"})
		log.Printf("gateway: %s %s: 401, no bearer ID token", r.Method, r.URL.Path)
		return
	}
	e := echo{
		Method:  r.Method,
		Path:    r.URL.Path,
		Query:   r.URL.RawQuery,
		Subject: claims.Subject,
		Email:   claims.Email,
		Expires: claims.Expiry.Time().UTC(),
	}
	for _, h := range []string{"X-Api-Key", "Api-Key", "X-Goog-Api-Key"} {
		if r.Header.Get(h) != "" {
			e.OtherCreds = append(e.OtherCreds, h)
		}
	}
	log.Printf("gateway: %s %s as %s", r.Method, r.URL.Path, claims.Subject)
	if r.URL.Query().Get("alt") != "sse" {
		_ = json.NewEncoder(w).Encode(e)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	rc := http.NewResponseController(w)
	for i := range 3 {
		if i > 0 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(time.Second):
			}
		}
		b, _ := json.Marshal(map[string]any{"event": i + 1, "request": e})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		_ = rc.Flush()
	}
}
