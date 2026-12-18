package proxy

import (
	"encoding/json"
	"net/http"
	"os"
	"time"
)

// State is what the status endpoint and the tray show.
type State struct {
	Service string `json:"service"`
	Version string `json:"version,omitempty"`
	// Listen and Gateway are only filled in for a caller with the local key.
	Listen  string `json:"listen,omitempty"`
	Gateway string `json:"gateway,omitempty"`
	// SignedIn means a token is held that has not expired; Email and Subject
	// say whose, Expiry until when.
	SignedIn bool      `json:"signed_in"`
	Email    string    `json:"email,omitempty"`
	Subject  string    `json:"subject,omitempty"`
	Expiry   time.Time `json:"expires_at,omitzero"`
	// SigningIn means a browser window was opened and the sign-in has not
	// finished.
	SigningIn bool `json:"signing_in"`
	// SignInRequired means the last attempt to get a token failed; the next
	// request or SignIn tries again. SignInError says why.
	SignInRequired bool   `json:"sign_in_required"`
	SignInError    string `json:"sign_in_error,omitempty"`
	// UpstreamError is the last failure to reach the gateway, cleared by
	// the next response from it.
	UpstreamError string `json:"upstream_error,omitempty"`
	// PID is the proxy's process ID, so "proxy uninstall" can stop it.
	PID int `json:"pid,omitempty"`
}

// State returns the current state.
func (p *Proxy) State() State {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := State{
		Service:        Service,
		Version:        p.opts.Version,
		Listen:         p.opts.Listen,
		Gateway:        p.gateway.String(),
		SigningIn:      p.flight != nil && p.flight.browserOpened,
		SignInRequired: p.signInRequired,
		SignInError:    p.signInError,
		UpstreamError:  p.upstreamError,
		PID:            os.Getpid(),
	}
	if e := p.entry; e != nil && e.Expiry.After(p.now()) {
		s.SignedIn, s.Email, s.Subject, s.Expiry = true, e.Email, e.Subject, e.Expiry
	}
	return s
}

// Changed returns a channel that is closed at the next state change. Call
// it again after each change.
func (p *Proxy) Changed() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.changed
}

func (p *Proxy) notify() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.notifyLocked()
}

func (p *Proxy) notifyLocked() {
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *Proxy) setUpstreamError(msg string) {
	p.mu.Lock()
	if p.upstreamError == msg {
		p.mu.Unlock()
		return
	}
	p.upstreamError = msg
	p.notifyLocked()
	p.mu.Unlock()
}

// serveStatus answers StatusPath. Without the local key it only says that
// this is the proxy, which is enough to detect a running instance; who is
// signed in is for the user's own programs.
func (p *Proxy) serveStatus(w http.ResponseWriter, authorized bool) {
	s := State{Service: Service, Version: p.opts.Version}
	if authorized {
		s = p.State()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(s)
}
