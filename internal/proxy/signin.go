package proxy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nversion/agent-gateway-token-helper/internal/store"
)

// errSuppressed ends an automatic sign-in that the cooldown kept from
// opening the browser.
var errSuppressed = errors.New("browser not opened: cooldown after a failed sign-in")

// flight is one call to Manager.Token, shared by every request that needs a
// token while it runs.
type flight struct {
	done   chan struct{}
	cancel context.CancelFunc
	// explicit sign-ins (tray menu) are not held back by the cooldown.
	explicit bool
	// who is the harness whose request started this flight; nil for an
	// explicit sign-in. Requests that join later do not change it.
	who callerFunc

	// Guarded by Proxy.mu.
	browserOpened bool
	suppressed    bool
	// superseded is set when an explicit sign-in replaced this flight;
	// waiters move to the new one.
	superseded bool

	// Set before done is closed.
	entry *store.Entry
	err   error
}

// token returns an ID token for a request, waiting up to LoginWait for a
// sign-in. who names the harness if this request starts the sign-in.
func (p *Proxy) token(ctx context.Context, who callerFunc) (*store.Entry, error) {
	timer := time.NewTimer(p.opts.LoginWait)
	defer timer.Stop()
	for {
		p.mu.Lock()
		if e := p.reusable(); e != nil {
			p.mu.Unlock()
			return e, nil
		}
		f := p.flight
		if f == nil {
			f = p.start(who)
		}
		p.mu.Unlock()

		select {
		case <-f.done:
			p.mu.Lock()
			superseded := f.superseded
			p.mu.Unlock()
			if superseded {
				continue
			}
			if f.err != nil {
				return nil, p.describe(f)
			}
			return f.entry, nil
		case <-timer.C:
			p.mu.Lock()
			opened := f.browserOpened
			p.mu.Unlock()
			if opened {
				return nil, errors.New("sign-in required: a browser window was opened; finish signing in there and try again")
			}
			return nil, errors.New("sign-in required: still waiting for the identity provider; try again")
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// reusable returns the last token if it was fetched recently and still has
// min-valid left. Callers hold p.mu.
func (p *Proxy) reusable() *store.Entry {
	now := p.now()
	if p.entry == nil || p.fetchedAt.IsZero() || now.Sub(p.fetchedAt) >= p.opts.TokenReuse {
		return nil
	}
	if p.entry.Expiry.Sub(now) <= p.opts.Manager.Config.MinValid {
		return nil
	}
	return p.entry
}

// describe turns a failed flight into the message a harness shows.
func (p *Proxy) describe(f *flight) error {
	if errors.Is(f.err, errSuppressed) {
		p.mu.Lock()
		until := p.lastFailure.Add(p.opts.LoginCooldown)
		p.mu.Unlock()
		return fmt.Errorf("sign-in required: the last sign-in failed, so no browser window opens automatically until %s; run \"agw-token login\" in a terminal or sign in from the tray",
			until.Format(time.Kitchen))
	}
	return fmt.Errorf("sign-in required: %v", f.err)
}

// start begins a token fetch: for the harness who, or an explicit sign-in if
// who is nil. Callers hold p.mu.
func (p *Proxy) start(who callerFunc) *flight {
	explicit := who == nil
	ctx, cancel := context.WithCancel(p.ctx)
	f := &flight{done: make(chan struct{}), cancel: cancel, explicit: explicit, who: who}
	p.flight = f

	// A copy of the Manager per flight, so its browser hook knows which
	// flight it belongs to even while a superseded one winds down.
	m := *p.opts.Manager
	open := m.OpenBrowser
	m.OpenBrowser = func(u string) error { return p.openBrowser(f, open, u) }
	m.Stderr = p.opts.Log
	m.Caller, m.FromTray = who, explicit

	go func() {
		e, err := m.Token(ctx, explicit)
		cancel()
		p.mu.Lock()
		if f.suppressed {
			err = errSuppressed
		}
		f.entry, f.err = e, err
		if p.flight == f {
			p.flight = nil
		}
		if !f.superseded {
			p.finish(f)
		}
		p.mu.Unlock()
		close(f.done)
		p.notify()
	}()
	p.notifyLocked()
	return f
}

// finish records a flight's outcome. Callers hold p.mu.
func (p *Proxy) finish(f *flight) {
	if f.err == nil {
		p.entry, p.fetchedAt = f.entry, p.now()
		p.signInRequired, p.signInError = false, ""
		return
	}
	p.signInRequired = true
	if !errors.Is(f.err, errSuppressed) {
		p.signInError = f.err.Error()
		p.logf("getting a token failed: %v", f.err)
	}
	if f.browserOpened {
		p.lastFailure = p.now()
	}
}

// openBrowser wraps Manager.OpenBrowser with the pop-up policy: a cancelled
// flight opens nothing, and an automatic one opens nothing while the
// cooldown after a failed sign-in lasts.
func (p *Proxy) openBrowser(f *flight, open func(string) error, u string) error {
	p.mu.Lock()
	switch {
	case f.superseded:
		p.mu.Unlock()
		return errors.New("sign-in replaced by a newer one")
	case !f.explicit && !p.lastFailure.IsZero() && p.now().Before(p.lastFailure.Add(p.opts.LoginCooldown)):
		f.suppressed = true
		f.cancel()
		p.mu.Unlock()
		return errSuppressed
	}
	f.browserOpened = true
	p.mu.Unlock()
	p.notify()
	p.logf("opening the browser to sign in%s", describeCaller(f.who))
	if open == nil {
		return errors.New("no browser")
	}
	return open(u)
}

// SignIn starts a sign-in through the browser, as the tray's "Sign in"
// does. It is never held back by the cooldown and replaces a fetch in
// progress. It returns without waiting; follow the outcome through State.
func (p *Proxy) SignIn() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if old := p.flight; old != nil {
		old.superseded = true
		old.cancel()
	}
	p.start(nil)
}

// SignOut deletes the stored tokens and forgets the one in memory.
func (p *Proxy) SignOut(ctx context.Context) error {
	err := p.opts.Manager.Logout(ctx)
	p.mu.Lock()
	if err == nil {
		p.entry, p.fetchedAt = nil, time.Time{}
	}
	p.mu.Unlock()
	p.notify()
	return err
}
