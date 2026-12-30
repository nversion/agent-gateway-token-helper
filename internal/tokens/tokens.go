// Package tokens hands out a valid ID token: from the store while it has
// enough life left, otherwise by refreshing it, and as a last resort by
// signing in through the browser.
package tokens

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"time"

	"golang.org/x/oauth2"

	"github.com/nversion/agent-gateway-token-helper/internal/config"
	"github.com/nversion/agent-gateway-token-helper/internal/discovery"
	"github.com/nversion/agent-gateway-token-helper/internal/idtoken"
	"github.com/nversion/agent-gateway-token-helper/internal/lock"
	"github.com/nversion/agent-gateway-token-helper/internal/login"
	"github.com/nversion/agent-gateway-token-helper/internal/store"
)

// ErrNoIDToken is returned when a token response has no id_token.
var ErrNoIDToken = errors.New("token response has no id_token")

// ErrTooShortLived is returned when even a fresh sign-in yields an ID token
// that is valid for less than Config.MinValid.
var ErrTooShortLived = errors.New("ID token is valid for less than min-valid")

// Manager gets tokens for one configuration.
type Manager struct {
	Config *config.Config
	Store  *store.Store
	// HTTPClient is used for discovery and the token endpoint.
	HTTPClient *http.Client
	// OpenBrowser opens the sign-in's landing page unless Config.NoBrowser
	// is set.
	OpenBrowser func(url string) error
	// Caller returns the display name of the program that needs the token,
	// and whether it was detected rather than configured; nil or "" means
	// unknown. It is only a hint for the landing page, and is called only
	// when an automatic sign-in is about to open the browser.
	Caller func() (name string, detected bool)
	// FromTray says that a forced login was started from the tray.
	FromTray bool
	// Stderr receives messages for the user.
	Stderr io.Writer
	Now    func() time.Time
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) logf(format string, args ...any) {
	_, _ = fmt.Fprintf(m.Stderr, "agw-token: "+format+"\n", args...)
}

func (m *Manager) lock(ctx context.Context) (*lock.Lock, error) {
	return lock.Acquire(ctx, filepath.Join(m.Config.Dirs.State, "locks", m.Config.Key()+".lock"))
}

// Token returns an ID token valid for at least Config.MinValid, or
// ErrTooShortLived if the provider does not issue one that lives that long.
// forceLogin skips the store and refresh token.
func (m *Manager) Token(ctx context.Context, forceLogin bool) (*store.Entry, error) {
	l, err := m.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = l.Unlock() }()

	key := m.Config.Key()
	cached, err := m.Store.Get(key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		m.logf("ignoring stored token: %v", err)
	}

	if !forceLogin && cached != nil {
		if m.validEnough(cached) {
			return cached, nil
		}
		if cached.RefreshToken != "" {
			e, err := m.refresh(ctx, cached)
			switch {
			case err != nil:
				m.logf("refreshing the token failed, signing in again: %v", err)
			case !m.validEnough(e):
				// Keep it anyway: the provider may have rotated the refresh token.
				m.save(key, e)
				m.logf("the refreshed token %s, signing in again", m.describeExpiry(e))
			default:
				m.save(key, e)
				return e, nil
			}
		}
	}

	e, err := m.login(ctx, forceLogin)
	if err != nil {
		return nil, err
	}
	m.save(key, e)
	if !m.validEnough(e) {
		return nil, fmt.Errorf("%w (%v): the token from signing in %s; lower min-valid or raise the token lifetime at the provider",
			ErrTooShortLived, m.Config.MinValid, m.describeExpiry(e))
	}
	return e, nil
}

// validEnough reports whether e is valid for more than Config.MinValid. Unlike
// ID token validation it allows no clock skew, so it also rejects expired tokens.
func (m *Manager) validEnough(e *store.Entry) bool {
	return e.Expiry.Sub(m.now()) > m.Config.MinValid
}

func (m *Manager) describeExpiry(e *store.Entry) string {
	left := e.Expiry.Sub(m.now()).Round(time.Second)
	if left <= 0 {
		return fmt.Sprintf("expired %v ago", -left)
	}
	return fmt.Sprintf("is valid for only %v", left)
}

// save stores e. Failing to store is reported but not fatal: the caller still
// gets its token, it just has to sign in again next time.
func (m *Manager) save(key string, e *store.Entry) {
	if err := m.Store.Set(key, e); err != nil {
		m.logf("warning: %v", err)
	}
}

// Stored returns the stored entry without refreshing it.
func (m *Manager) Stored() (*store.Entry, error) {
	return m.Store.Get(m.Config.Key())
}

// Logout deletes the stored tokens.
func (m *Manager) Logout(ctx context.Context) error {
	l, err := m.lock(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = l.Unlock() }()
	return m.Store.Delete(m.Config.Key())
}

func (m *Manager) client() *http.Client {
	if m.HTTPClient != nil {
		return m.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (m *Manager) discover(ctx context.Context) (*discovery.Document, error) {
	return discovery.Get(ctx, m.client(), m.Config.Issuer, m.Config.Dirs.Cache, m.now())
}

func (m *Manager) oauthConfig(doc *discovery.Document) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     m.Config.ClientID,
		ClientSecret: m.Config.ClientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:   doc.AuthorizationEndpoint,
			TokenURL:  doc.TokenEndpoint,
			AuthStyle: authStyle(m.Config.ClientSecret, doc.TokenEndpointAuthMethodsSupported),
		},
		Scopes: m.Config.Scopes,
	}
}

// authStyle picks how the client authenticates at the token endpoint, so the
// oauth2 package doesn't have to probe (which costs a failed request).
func authStyle(secret string, supported []string) oauth2.AuthStyle {
	if secret == "" {
		return oauth2.AuthStyleInParams
	}
	if len(supported) == 0 || slices.Contains(supported, "client_secret_basic") {
		return oauth2.AuthStyleInHeader
	}
	return oauth2.AuthStyleInParams
}

func (m *Manager) refresh(ctx context.Context, cached *store.Entry) (*store.Entry, error) {
	doc, err := m.discover(ctx)
	if err != nil {
		return nil, err
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, m.client())
	tok, err := m.oauthConfig(doc).TokenSource(ctx, &oauth2.Token{RefreshToken: cached.RefreshToken}).Token()
	if err != nil {
		return nil, err
	}
	return m.entry(tok, idtoken.Expect{
		Issuer:         doc.Issuer,
		ClientID:       m.Config.ClientID,
		Subject:        cached.Subject,
		SignedInIssuer: cached.Issuer,
		Now:            m.now(),
	}, cached.RefreshToken)
}

// landing describes a sign-in that is about to open the browser.
func (m *Manager) landing(forceLogin bool) *login.Landing {
	l := &login.Landing{}
	switch {
	case !forceLogin:
		l.Started = login.StartedAutomatic
		if m.Caller != nil {
			l.Caller, l.CallerDetected = m.Caller()
		}
	case m.FromTray:
		l.Started = login.StartedTray
	default:
		l.Started = login.StartedLogin
	}
	if u, err := url.Parse(m.Config.Gateway); err == nil {
		l.Gateway = u.Host
	}
	switch m.Config.Provider {
	case "entra":
		l.Provider = "Microsoft Entra ID"
	case "google":
		l.Provider = "Google"
	}
	return l
}

func (m *Manager) login(ctx context.Context, forceLogin bool) (*store.Entry, error) {
	doc, err := m.discover(ctx)
	if err != nil {
		return nil, err
	}
	conf := m.oauthConfig(doc)
	open := m.OpenBrowser
	if m.Config.NoBrowser {
		open = nil
	}
	var landing *login.Landing
	if open != nil {
		landing = m.landing(forceLogin)
	}
	var e *store.Entry
	ctx = context.WithValue(ctx, oauth2.HTTPClient, m.client())
	_, err = login.Run(ctx, login.Params{
		AuthURL:      conf.Endpoint.AuthURL,
		TokenURL:     conf.Endpoint.TokenURL,
		AuthStyle:    conf.Endpoint.AuthStyle,
		ClientID:     conf.ClientID,
		ClientSecret: conf.ClientSecret,
		Scopes:       conf.Scopes,
		AuthParams:   m.Config.AuthParams,
		RedirectHost: m.Config.RedirectHost,
		RedirectPort: m.Config.RedirectPort,
		PortSearch:   m.Config.PortSearch,
		CallbackPath: m.Config.CallbackPath,
		OpenBrowser:  open,
		Landing:      landing,
		// Checked here so that the browser also learns when the ID token is
		// not acceptable.
		Finish: func(tok *oauth2.Token, nonce string) (string, error) {
			var err error
			e, err = m.entry(tok, idtoken.Expect{
				Issuer:   doc.Issuer,
				ClientID: m.Config.ClientID,
				Nonce:    nonce,
				Now:      m.now(),
			}, "")
			if err != nil {
				return "", err
			}
			if e.Email != "" {
				return e.Email, nil
			}
			return e.Subject, nil
		},
		Out:     m.Stderr,
		Timeout: m.Config.LoginTimeout,
	})
	if err != nil {
		return nil, err
	}
	return e, nil
}

// entry validates the ID token in tok and builds the store entry.
// prevRefresh is kept when the provider did not rotate the refresh token.
func (m *Manager) entry(tok *oauth2.Token, expect idtoken.Expect, prevRefresh string) (*store.Entry, error) {
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return nil, ErrNoIDToken
	}
	claims, err := idtoken.Parse(raw)
	if err != nil {
		return nil, err
	}
	if err := claims.Validate(expect); err != nil {
		return nil, err
	}
	refresh := tok.RefreshToken
	if refresh == "" {
		refresh = prevRefresh
	}
	return &store.Entry{
		IDToken:           raw,
		RefreshToken:      refresh,
		AccessToken:       tok.AccessToken,
		AccessTokenExpiry: tok.Expiry,
		Issuer:            claims.Issuer,
		Subject:           claims.Subject,
		Email:             claims.Email,
		Expiry:            claims.Expiry.Time(),
	}, nil
}
