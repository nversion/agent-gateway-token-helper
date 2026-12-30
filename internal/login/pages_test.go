package login

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nversion/agent-gateway-token-helper/internal/oidctest"
)

// noRedirect shows redirects instead of following them.
var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

// get fetches u without following redirects and returns the body.
func get(t *testing.T, u string) (*http.Response, string) {
	t.Helper()
	resp, err := noRedirect.Get(u)
	if err != nil {
		t.Error(err)
		return &http.Response{Header: http.Header{}}, ""
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Error(err)
	}
	return resp, string(body)
}

func checkHeaders(t *testing.T, h http.Header) {
	t.Helper()
	for name, want := range map[string]string{
		"Cache-Control":           "no-store",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'",
	} {
		if got := h.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func contains(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("page lacks %q:\n%s", w, body)
		}
	}
}

func TestRunLanding(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	var out bytes.Buffer
	prm := params(p, &out)
	prm.Landing = &Landing{Caller: "<Our> bot", CallerDetected: true, Gateway: "gw.example.com", Provider: "Google"}

	var opened, location string
	browserDone := make(chan struct{})
	prm.OpenBrowser = func(u string) error {
		opened = u
		go func() {
			defer close(browserDone)
			resp, body := get(t, u)
			if resp.StatusCode != http.StatusOK {
				t.Errorf("landing page: status %d", resp.StatusCode)
			}
			checkHeaders(t, resp.Header)
			landing, err := url.Parse(u)
			if err != nil {
				t.Error(err)
				return
			}
			contains(t, body, "<strong>&lt;Our&gt; bot</strong>", `content="5;url=`+landing.Path+`/go"`, `href="`+landing.Path+`/go"`)
			if strings.Contains(body, "<Our>") || strings.Contains(body, "/authorize") {
				t.Errorf("unescaped caller or authorization URL in the page:\n%s", body)
			}

			base := strings.TrimSuffix(u, landing.Path)
			for _, path := range []string{"/", "/.agw/start/", "/.agw/start/wrong", "/.agw/start/wrong/go", landing.Path + "/", landing.Path + "/other"} {
				if resp, _ := get(t, base+path); resp.StatusCode != http.StatusNotFound {
					t.Errorf("%s: status %d, want 404", path, resp.StatusCode)
				}
			}

			resp, _ = get(t, u+ContinueSuffix)
			if resp.StatusCode != http.StatusFound {
				t.Errorf("continue: status %d, want 302", resp.StatusCode)
			}
			checkHeaders(t, resp.Header)
			location = resp.Header.Get("Location")
			if resp, err := http.Get(location); err == nil {
				_ = resp.Body.Close()
			}
		}()
		return nil
	}

	if _, err := Run(context.Background(), prm); err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	<-browserDone
	if !strings.HasPrefix(opened, "http://localhost:") || !strings.Contains(opened, "/.agw/start/") {
		t.Errorf("opened %s, want the local landing page", opened)
	}
	// The printed URL and the redirect are the same authorization URL.
	_, printed, _ := strings.Cut(out.String(), URLPrefix)
	if printed = strings.TrimSpace(printed); printed != location || !strings.HasPrefix(printed, p.BaseURL()+"/authorize?") {
		t.Errorf("printed %q, continued to %q", printed, location)
	}
	u, err := url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}
	if state := u.Query().Get("state"); state == "" || state != p.LastAuthorizeParams().Get("state") {
		t.Errorf("state %q in the redirect", state)
	}
}

func TestRunWithoutLanding(t *testing.T) {
	p := oidctest.Start(t, oidctest.Options{})
	var out bytes.Buffer
	prm := params(p, &out)
	var opened string
	prm.OpenBrowser = func(u string) error {
		opened = u
		authURL, err := url.Parse(u)
		if err != nil {
			return err
		}
		local, err := url.Parse(authURL.Query().Get("redirect_uri"))
		if err != nil {
			return err
		}
		go func() {
			for _, path := range []string{"/.agw/start/", "/.agw/start/x", "/.agw/start/x/go", "/go"} {
				if resp, _ := get(t, "http://"+local.Host+path); resp.StatusCode != http.StatusNotFound {
					t.Errorf("%s: status %d, want 404", path, resp.StatusCode)
				}
			}
			if resp, err := http.Get(u); err == nil {
				_ = resp.Body.Close()
			}
		}()
		return nil
	}
	if _, err := Run(context.Background(), prm); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.HasPrefix(opened, p.BaseURL()+"/authorize?") {
		t.Errorf("opened %s, want the authorization URL", opened)
	}
}

func TestLandingPage(t *testing.T) {
	opened := time.Date(2026, 12, 30, 14, 32, 0, 0, time.UTC)
	for _, tt := range []struct {
		name    string
		landing Landing
		want    []string
		not     []string
	}{
		{"marker", Landing{Caller: "Claude Code", Gateway: "gw.example.com", Provider: "Microsoft Entra ID"},
			[]string{
				"<strong>Claude Code</strong> needs a new token",
				"<dt>Application</dt><dd><strong>Claude Code</strong></dd>",
				"<dt>Gateway</dt><dd>gw.example.com</dd>",
				"<dt>Sign in with</dt><dd>Microsoft Entra ID · idp.example.com</dd>",
				"<dt>Opened</dt><dd>14:32</dd>",
				`Continues automatically in <span class="count" role="img" aria-label="5 seconds"><span>5 seconds<br>4 seconds<br>3 seconds<br>2 seconds<br>1 second<br>0 seconds</span></span>`,
				"animation:count 5s steps(5) forwards",
				"stops working after 5 minutes.",
			}, []string{"(detected)"}},
		{"detected", Landing{Caller: "Gemini CLI", CallerDetected: true},
			[]string{`<strong>Gemini CLI</strong> <span class="muted">(detected)</span></dd>`, "<dt>Sign in with</dt><dd>idp.example.com</dd>"},
			[]string{"<dt>Gateway</dt>"}},
		{"unknown", Landing{CallerDetected: true},
			[]string{"An application on this computer needs a new token"}, []string{"<dt>Application</dt>", "(detected)"}},
		{"login", Landing{Started: StartedLogin, Caller: "Codex"},
			[]string{"You ran agw-token login."}, []string{"Codex", "<dt>Application</dt>", "needs a new token"}},
		{"tray", Landing{Started: StartedTray, Caller: "Codex"},
			[]string{"You chose Sign in from the agw-token tray menu."}, []string{"Codex", "<dt>Application</dt>", "needs a new token"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := landingPage(&tt.landing, "/.agw/start/x/go", "https://idp.example.com/authorize?a=b", opened, 5*time.Minute)
			contains(t, body, tt.want...)
			for _, n := range tt.not {
				if strings.Contains(body, n) {
					t.Errorf("page has %q", n)
				}
			}
		})
	}
}

// Every page can be switched between light and dark without a script.
func TestThemeSwitch(t *testing.T) {
	for name, body := range map[string]string{
		"landing":   landingPage(&Landing{}, "/x/go", "https://idp.example.com/", time.Now(), time.Minute),
		"signed in": signedInPage("a@example.com", ""),
		"failed":    failedPage(io.EOF),
	} {
		t.Run(name, func(t *testing.T) {
			contains(t, body, `<input type="checkbox" id="theme"`, ":has(#theme:checked)")
			if strings.Contains(body, "<script") {
				t.Error("page has a script")
			}
		})
	}
}

func TestDescribe(t *testing.T) {
	for d, want := range map[time.Duration]string{
		5 * time.Minute:         "5 minutes",
		time.Minute:             "1 minute",
		90 * time.Second:        "90 seconds",
		time.Second:             "1 second",
		1500 * time.Millisecond: "1.5s",
		0:                       "0s",
	} {
		if got := describe(d); got != want {
			t.Errorf("describe(%v) = %q, want %q", d, got, want)
		}
	}
}
