package tokens

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nversion/agent-gateway-token-helper/internal/config"
	"github.com/nversion/agent-gateway-token-helper/internal/login"
	"github.com/nversion/agent-gateway-token-helper/internal/oidctest"
	"github.com/nversion/agent-gateway-token-helper/internal/store"
)

// syncBuffer is a bytes.Buffer safe for concurrent writers.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// browser plays the user's browser: it continues from the landing page to
// the authorization URL, which the fake provider immediately redirects to the
// loopback callback.
func browser(u string) error {
	if strings.Contains(u, "/.agw/start/") {
		u += login.ContinueSuffix
	}
	go func() {
		resp, err := http.Get(u)
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	return nil
}

func newManager(t *testing.T, p *oidctest.Provider, home string) (*Manager, *syncBuffer) {
	t.Helper()
	st, err := store.Open("file", home)
	if err != nil {
		t.Fatal(err)
	}
	var stderr syncBuffer
	return &Manager{
		Config: &config.Config{
			Issuer:       p.Issuer(),
			ClientID:     p.ClientID(),
			Scopes:       []string{"openid", "email", "offline_access"},
			MinValid:     5 * time.Minute,
			RedirectHost: "127.0.0.1",
			PortSearch:   1,
			CallbackPath: "/callback",
			LoginTimeout: 10 * time.Second,
			Dirs:         config.Dirs{Config: home, Cache: filepath.Join(home, "cache"), State: home},
		},
		Store:       st,
		OpenBrowser: browser,
		Stderr:      &stderr,
	}, &stderr
}

func TestLoginCacheRefresh(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{RotateRefreshTokens: true})
	m, stderr := newManager(t, p, t.TempDir())
	ctx := context.Background()

	first, err := m.Token(ctx, false)
	if err != nil {
		t.Fatalf("first Token: %v\n%s", err, stderr)
	}
	if first.Subject != "alice" || first.RefreshToken == "" {
		t.Fatalf("unexpected entry %+v", first)
	}

	// Cached: no new requests to the provider.
	before := p.Counters()
	second, err := m.Token(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if second.IDToken != first.IDToken || p.Counters() != before {
		t.Fatalf("expected cached token without provider requests; counters %+v -> %+v", before, p.Counters())
	}

	// Close to expiry: refreshed, rotated refresh token persisted. The longer
	// TTL keeps the refreshed token valid at the shifted clock.
	p.SetTokenTTL(2 * time.Hour)
	m.Now = func() time.Time { return first.Expiry.Add(-time.Minute) }
	third, err := m.Token(ctx, false)
	if err != nil {
		t.Fatalf("refresh Token: %v\n%s", err, stderr)
	}
	if c := p.Counters(); c.Refresh != 1 || c.Authorize != 1 {
		t.Fatalf("counters %+v, want 1 refresh and 1 authorize", c)
	}
	if third.RefreshToken == first.RefreshToken {
		t.Fatal("rotated refresh token was not stored")
	}
	stored, err := m.Stored()
	if err != nil || stored.RefreshToken != third.RefreshToken {
		t.Fatalf("stored %+v, %v", stored, err)
	}
}

func TestRefreshFallsBackToLogin(t *testing.T) {
	tests := []struct {
		name    string
		breakIt func(*oidctest.Provider)
	}{
		{"refresh fails", (*oidctest.Provider).FailNextRefresh},
		{"refresh tokens revoked", (*oidctest.Provider).RevokeRefreshTokens},
		{"no id_token on refresh", func(p *oidctest.Provider) { p.SetOmitIDTokenOnRefresh(true) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := oidctest.Start(t, oidctest.Options{})
			m, stderr := newManager(t, p, t.TempDir())
			first, err := m.Token(context.Background(), false)
			if err != nil {
				t.Fatal(err)
			}
			tt.breakIt(p)
			p.SetTokenTTL(2 * time.Hour)
			m.Now = func() time.Time { return first.Expiry.Add(-time.Minute) }
			if _, err := m.Token(context.Background(), false); err != nil {
				t.Fatalf("Token: %v\n%s", err, stderr)
			}
			if c := p.Counters(); c.Refresh != 1 || c.Authorize != 2 {
				t.Fatalf("counters %+v, want 1 refresh and 2 authorizes", c)
			}
			if !strings.Contains(stderr.String(), "signing in again") {
				t.Fatalf("stderr does not explain the fallback:\n%s", stderr)
			}
		})
	}
}

func TestShortLivedLoginFails(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*oidctest.Provider)
		want  string
	}{
		{"30s left", func(p *oidctest.Provider) { p.SetTokenTTL(30 * time.Second) }, "valid for only"},
		// Within the leeway ID token validation allows for clock skew.
		{"expired a minute ago", func(p *oidctest.Provider) {
			p.SetClaimOverrides(map[string]any{"exp": time.Now().Add(-time.Minute).Unix()})
		}, "expired 1m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := oidctest.Start(t, oidctest.Options{})
			tt.setup(p)
			m, _ := newManager(t, p, t.TempDir())
			_, err := m.Token(context.Background(), false)
			if !errors.Is(err, ErrTooShortLived) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Token: %v, want ErrTooShortLived mentioning %q", err, tt.want)
			}
		})
	}
}

func TestShortLivedRefreshSignsInAgain(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{RotateRefreshTokens: true})
	m, stderr := newManager(t, p, t.TempDir())
	first, err := m.Token(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	// The refreshed token, like the stored one, has a minute left on the
	// shifted clock, and so does the one from signing in again.
	m.Now = func() time.Time { return first.Expiry.Add(-time.Minute) }
	if _, err := m.Token(context.Background(), false); !errors.Is(err, ErrTooShortLived) {
		t.Fatalf("Token: %v, want ErrTooShortLived", err)
	}
	if c := p.Counters(); c.Refresh != 1 || c.Authorize != 2 {
		t.Fatalf("counters %+v, want 1 refresh and 2 authorizes", c)
	}
	if !strings.Contains(stderr.String(), "refreshed token is valid for only") {
		t.Fatalf("stderr does not explain the fallback:\n%s", stderr)
	}
	// The new refresh token is kept for when min-valid is lowered.
	if stored, err := m.Stored(); err != nil || stored.RefreshToken == first.RefreshToken {
		t.Fatalf("stored %+v, %v; want the new refresh token", stored, err)
	}
}

func TestRejectsBadIDToken(t *testing.T) {
	for _, override := range []map[string]any{
		{"aud": "someone-else"},
		{"iss": "https://evil.example"},
		{"nonce": "replayed"},
	} {
		p := oidctest.Start(t, oidctest.Options{})
		p.SetClaimOverrides(override)
		m, _ := newManager(t, p, t.TempDir())
		if _, err := m.Token(context.Background(), false); err == nil {
			t.Errorf("override %v: expected error", override)
		}
		if _, err := m.Stored(); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("override %v: rejected token was stored", override)
		}
	}
}

func TestConcurrentCallsLoginOnce(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	home := t.TempDir()
	var wg sync.WaitGroup
	results := make([]string, 4)
	for i := range results {
		m, stderr := newManager(t, p, home)
		wg.Go(func() {
			e, err := m.Token(context.Background(), false)
			if err != nil {
				t.Errorf("Token: %v\n%s", err, stderr)
				return
			}
			results[i] = e.IDToken
		})
	}
	wg.Wait()
	if c := p.Counters(); c.Authorize != 1 {
		t.Fatalf("%d logins, want 1", c.Authorize)
	}
	for _, r := range results[1:] {
		if r != results[0] {
			t.Fatal("concurrent calls returned different tokens")
		}
	}
}

func TestForceLoginAndLogout(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	m, _ := newManager(t, p, t.TempDir())
	ctx := context.Background()
	if _, err := m.Token(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Token(ctx, true); err != nil {
		t.Fatal(err)
	}
	if c := p.Counters(); c.Authorize != 2 {
		t.Fatalf("%d logins, want 2", c.Authorize)
	}
	if err := m.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Stored(); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Stored after Logout: %v", err)
	}
}

func TestEntraTenantIssuer(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{EntraTenantID: "11111111-2222-3333-4444-555555555555"})
	m, stderr := newManager(t, p, t.TempDir())
	m.Config.Issuer = strings.ReplaceAll(p.Issuer(), "{tenant}", "organizations")
	e, err := m.Token(context.Background(), false)
	if err != nil {
		t.Fatalf("Token: %v\n%s", err, stderr)
	}
	if want := p.BaseURL() + "/11111111-2222-3333-4444-555555555555/v2.0"; e.Issuer != want {
		t.Fatalf("issuer %q, want %q", e.Issuer, want)
	}
}

func TestRefreshRejectsTenantChange(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{EntraTenantID: "11111111-2222-3333-4444-555555555555"})
	m, stderr := newManager(t, p, t.TempDir())
	m.Config.Issuer = strings.ReplaceAll(p.Issuer(), "{tenant}", "organizations")
	first, err := m.Token(context.Background(), false)
	if err != nil {
		t.Fatalf("Token: %v\n%s", err, stderr)
	}
	// Same sub, different tenant: still matches the {tenantid} template.
	p.SetClaimOverrides(map[string]any{
		"iss": p.BaseURL() + "/66666666-7777-8888-9999-000000000000/v2.0",
		"tid": "66666666-7777-8888-9999-000000000000",
	})
	m.Now = func() time.Time { return first.Expiry.Add(-time.Minute) }
	_, err = m.Token(context.Background(), false)
	if c := p.Counters(); c.Refresh != 1 || c.Authorize != 2 {
		t.Fatalf("counters %+v, want 1 refresh and 2 authorizes (err %v)", c, err)
	}
	if !strings.Contains(stderr.String(), "refreshed ID token issuer") {
		t.Fatalf("refresh was not rejected for its issuer:\n%s", stderr)
	}
}

func TestClientSecretSent(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{ClientSecret: "s3cret"})
	m, stderr := newManager(t, p, t.TempDir())
	if _, err := m.Token(context.Background(), false); err == nil {
		t.Fatal("expected failure without the client secret")
	}
	m.Config.ClientSecret = "s3cret"
	if _, err := m.Token(context.Background(), false); err != nil {
		t.Fatalf("Token: %v\n%s", err, stderr)
	}
}

// fetch returns the body of the page at u.
func fetch(t *testing.T, u string) string {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Error(err)
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Error(err)
	}
	return string(body)
}

// pages makes m play a browser that reads the landing page and the result
// page, which it returns in that order.
func pages(t *testing.T, m *Manager) <-chan string {
	t.Helper()
	got := make(chan string, 2)
	m.OpenBrowser = func(u string) error {
		go func() {
			got <- fetch(t, u)
			got <- fetch(t, u+login.ContinueSuffix)
		}()
		return nil
	}
	return got
}

func TestLandingPage(t *testing.T) {
	for _, tt := range []struct {
		name       string
		force      bool
		tray       bool
		caller     string
		detected   bool
		wantCalls  int
		want, lack string
	}{
		{"marker", false, false, "Claude Code", false, 1, "<strong>Claude Code</strong> needs a new token", "(detected)"},
		{"detected", false, false, "Gemini CLI", true, 1, "(detected)", "An application on"},
		{"unknown", false, false, "", true, 1, "An application on this computer needs", "(detected)"},
		{"login", true, false, "Codex", false, 0, "You ran agw-token login.", "Codex"},
		{"tray", true, true, "Codex", false, 0, "from the agw-token tray menu.", "Codex"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := oidctest.Start(t, oidctest.Options{})
			m, stderr := newManager(t, p, t.TempDir())
			m.Config.Provider, m.Config.Gateway = "entra", "https://gw.example.com/base"
			m.FromTray = tt.tray
			calls := 0
			m.Caller = func() (string, bool) {
				calls++
				return tt.caller, tt.detected
			}
			got := pages(t, m)
			if _, err := m.Token(context.Background(), tt.force); err != nil {
				t.Fatalf("Token: %v\n%s", err, stderr)
			}
			landing, result := <-got, <-got
			for _, want := range []string{tt.want, "<dd>gw.example.com</dd>", "Microsoft Entra ID · 127.0.0.1:"} {
				if !strings.Contains(landing, want) {
					t.Errorf("landing page lacks %q:\n%s", want, landing)
				}
			}
			if strings.Contains(landing, tt.lack) {
				t.Errorf("landing page has %q:\n%s", tt.lack, landing)
			}
			if !strings.Contains(result, "<dd>alice@example.com</dd>") || !strings.Contains(result, "<dd>gw.example.com</dd>") {
				t.Errorf("result page lacks the account or gateway:\n%s", result)
			}
			if calls != tt.wantCalls {
				t.Errorf("Caller called %d times, want %d", calls, tt.wantCalls)
			}

			// A stored token needs no caller.
			if _, err := m.Token(context.Background(), false); err != nil {
				t.Fatal(err)
			}
			if calls != tt.wantCalls {
				t.Error("Caller called for a stored token")
			}
		})
	}
}

func TestResultPageAccountWithoutEmail(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{User: oidctest.User{Subject: "sub-1"}})
	m, _ := newManager(t, p, t.TempDir())
	got := pages(t, m)
	if _, err := m.Token(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	<-got
	if result := <-got; !strings.Contains(result, "<dd>sub-1</dd>") {
		t.Errorf("result page lacks the subject:\n%s", result)
	}
}

func TestResultPageRejectedIDToken(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	p.SetClaimOverrides(map[string]any{"aud": "someone-else"})
	m, _ := newManager(t, p, t.TempDir())
	got := pages(t, m)
	if _, err := m.Token(context.Background(), false); err == nil {
		t.Fatal("Token succeeded")
	}
	<-got
	if result := <-got; !strings.Contains(result, "Sign-in failed") || !strings.Contains(result, "someone-else") {
		t.Errorf("result page does not show the error:\n%s", result)
	}
}

func TestNoBrowserHasNoLandingPage(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	m, _ := newManager(t, p, t.TempDir())
	m.Config.NoBrowser = true
	m.Config.LoginTimeout = 50 * time.Millisecond
	m.Caller = func() (string, bool) {
		t.Error("Caller called with --no-browser")
		return "", false
	}
	if _, err := m.Token(context.Background(), false); err == nil {
		t.Fatal("Token succeeded without a browser")
	}
}
