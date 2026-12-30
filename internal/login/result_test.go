package login

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/nversion/agent-gateway-token-helper/internal/oidctest"
)

// result is what the browser got in the end.
type result struct {
	status int
	header http.Header
	body   string
}

// browse makes prm play a browser that follows every redirect, and returns
// where its last page arrives.
func browse(t *testing.T, prm *Params) <-chan result {
	t.Helper()
	pages := make(chan result, 1)
	prm.OpenBrowser = func(u string) error {
		go func() {
			resp, err := http.Get(u)
			if err != nil {
				t.Error(err)
				pages <- result{header: http.Header{}}
				return
			}
			defer func() { _ = resp.Body.Close() }()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Error(err)
			}
			pages <- result{resp.StatusCode, resp.Header, string(body)}
		}()
		return nil
	}
	return pages
}

// callbackURL returns the redirect the provider would send for authURL.
func callbackURL(t *testing.T, authURL, code string) string {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Error(err)
		return ""
	}
	q := u.Query()
	return q.Get("redirect_uri") + "?" + url.Values{"state": {q.Get("state")}, "code": {code}}.Encode()
}

func TestRunShowsAccount(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	var out bytes.Buffer
	prm := params(p, &out)
	pages := browse(t, &prm)
	var nonce string
	prm.Finish = func(tok *oauth2.Token, n string) (string, error) {
		if tok.Extra("id_token") == nil {
			t.Error("Finish got a token without an ID token")
		}
		nonce = n
		return "<alice>@example.com", nil
	}
	res, err := Run(context.Background(), prm)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if nonce == "" || nonce != res.Nonce {
		t.Errorf("Finish got nonce %q, want %q", nonce, res.Nonce)
	}
	page := <-pages
	if page.status != http.StatusOK {
		t.Errorf("status %d", page.status)
	}
	checkHeaders(t, page.header)
	contains(t, page.body, "<title>agw-token: Signed in</title>", "<dt>Signed in as</dt><dd>&lt;alice&gt;@example.com</dd>")
}

func TestRunFinishError(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	var out bytes.Buffer
	prm := params(p, &out)
	pages := browse(t, &prm)
	bad := errors.New("wrong <audience>")
	prm.Finish = func(*oauth2.Token, string) (string, error) { return "", bad }
	if _, err := Run(context.Background(), prm); !errors.Is(err, bad) {
		t.Fatalf("Run: %v, want %v", err, bad)
	}
	checkFailed(t, <-pages, "wrong &lt;audience&gt;")
}

func TestRunExchangeError(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{ClientSecret: "right"})
	var out bytes.Buffer
	prm := params(p, &out)
	prm.ClientSecret = "wrong"
	pages := browse(t, &prm)
	prm.Finish = func(*oauth2.Token, string) (string, error) {
		t.Error("Finish called without a token")
		return "", nil
	}
	if _, err := Run(context.Background(), prm); err == nil || !strings.Contains(err.Error(), "exchanging") {
		t.Fatalf("Run: %v, want an exchange error", err)
	}
	checkFailed(t, <-pages, "exchanging authorization code", "invalid_client")
}

func TestRunProviderErrorPage(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	var out bytes.Buffer
	prm := params(p, &out)
	prm.Scopes = []string{"email"} // the fake rejects requests without openid
	pages := browse(t, &prm)
	if _, err := Run(context.Background(), prm); err == nil {
		t.Fatal("Run succeeded")
	}
	checkFailed(t, <-pages, "invalid_request", "openid")
}

func checkFailed(t *testing.T, page result, want ...string) {
	t.Helper()
	if page.status != http.StatusBadRequest {
		t.Errorf("status %d, want 400", page.status)
	}
	checkHeaders(t, page.header)
	contains(t, page.body, append(want, "<title>agw-token: Sign-in failed</title>", "What went wrong")...)
	if strings.Contains(page.body, "You are signed in") {
		t.Error("the failed page says the user is signed in")
	}
}

// slowToken is a token endpoint that reports when it is called and answers
// once release is closed.
func slowToken(t *testing.T) (tokenURL string, called <-chan struct{}, release chan struct{}) {
	t.Helper()
	calls := make(chan struct{}, 1)
	release = make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls <- struct{}{}
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"a","token_type":"Bearer"}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, calls, release
}

func TestRunSecondCallback(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	var out bytes.Buffer
	prm := params(p, &out)
	tokenURL, called, release := slowToken(t)
	prm.TokenURL = tokenURL
	first := make(chan string, 1)
	prm.OpenBrowser = func(u string) error {
		cb := callbackURL(t, u, "x")
		go func() {
			_, body := get(t, cb)
			first <- body
		}()
		go func() {
			defer close(release)
			<-called
			resp, body := get(t, cb)
			if resp.StatusCode != http.StatusBadRequest || strings.Contains(body, "<html") {
				t.Errorf("second callback: status %d, body %q", resp.StatusCode, body)
			}
		}()
		return nil
	}
	if _, err := Run(context.Background(), prm); err != nil {
		t.Fatalf("Run: %v", err)
	}
	contains(t, <-first, "You are signed in")
}

func TestRunBrowserDisconnects(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	var out bytes.Buffer
	prm := params(p, &out)
	tokenURL, called, release := slowToken(t)
	prm.TokenURL = tokenURL
	prm.OpenBrowser = func(u string) error {
		ctx, cancel := context.WithCancel(context.Background())
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, callbackURL(t, u, "x"), nil)
		if err != nil {
			cancel()
			return err
		}
		gone := make(chan struct{})
		go func() {
			defer close(gone)
			if resp, err := http.DefaultClient.Do(req); err == nil {
				_ = resp.Body.Close()
				t.Error("the browser got an answer before the exchange ended")
			}
		}()
		go func() {
			<-called
			cancel()
			<-gone
			close(release)
		}()
		return nil
	}
	start := time.Now()
	if _, err := Run(context.Background(), prm); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Run took %v", d)
	}
}
