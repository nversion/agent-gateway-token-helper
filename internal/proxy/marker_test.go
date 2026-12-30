package proxy

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestTakeMarker(t *testing.T) {
	for _, tt := range []struct{ in, marker, out string }{
		{"/v1/messages", "", "/v1/messages"},
		{"/.agw/harness", "", "/.agw/harness"},
		{"/.agw/harness/claude-code/v1/messages", "claude-code", "/v1/messages"},
		{"/.agw/harness/x", "x", "/"},
		{"/.agw/harness/x/", "x", "/"},
		{"/.agw/harness//v1", "", "/v1"},
		{"/.agw/harness/Our%20bot%2F2/v1/a%2Fb%20c", "Our bot/2", "/v1/a%2Fb%20c"},
	} {
		u, err := url.Parse("http://127.0.0.1" + tt.in + "?a=b%2Fc")
		if err != nil {
			t.Fatal(err)
		}
		marker, err := takeMarker(u)
		if err != nil || marker != tt.marker || u.EscapedPath() != tt.out || u.RawQuery != "a=b%2Fc" {
			t.Errorf("%s: marker %q, path %q, query %q, %v; want %q, %q", tt.in, marker, u.EscapedPath(), u.RawQuery, err, tt.marker, tt.out)
		}
	}
}

// net/http refuses a bad escape itself, before the proxy's own check.
func TestMarkerBadEscape(t *testing.T) {
	e := newEnv(t)
	addr := strings.TrimPrefix(e.url, "http://")
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = io.WriteString(conn, "POST /.agw/harness/%zz/v1/messages HTTP/1.1\r\nHost: "+addr+
		"\r\nAuthorization: Bearer "+testKey+"\r\nContent-Length: 0\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status %d, want 400", resp.StatusCode)
	}
	if n := len(e.seen()); n != 0 {
		t.Errorf("upstream saw %d requests", n)
	}
}

func TestMarkerIsNotForwarded(t *testing.T) {
	e := newEnv(t)
	for _, tt := range []struct{ in, path, query string }{
		{"/.agw/harness/claude-code/v1/messages?beta=true&x=a%2Fb", "/base/v1/messages", "beta=true&x=a%2Fb"},
		{"/.agw/harness/Our%20bot/v1/messages", "/base/v1/messages", ""},
		{"/.agw/harness/x", "/base/", ""},
	} {
		e.mustOK(tt.in, nil)
		all := e.seen()
		if got := all[len(all)-1]; got.path != tt.path || got.query != tt.query {
			t.Errorf("%s: gateway got %q ? %q, want %q ? %q", tt.in, got.path, got.query, tt.path, tt.query)
		}
	}
	if log := e.log.String(); strings.Contains(log, HarnessPrefix) || !strings.Contains(log, "POST /v1/messages 200") {
		t.Errorf("log does not show the forwarded path:\n%s", log)
	}

	// The proxy's own path still works, with and without a marker.
	n := len(e.seen())
	for _, path := range []string{StatusPath, "/.agw/harness/codex" + StatusPath} {
		if resp, body := e.request(http.MethodGet, path, nil); resp.StatusCode != http.StatusOK || !strings.Contains(body, Service) {
			t.Errorf("%s: %d %s", path, resp.StatusCode, body)
		}
	}
	if len(e.seen()) != n {
		t.Error("a status request reached the gateway")
	}

	// A marker is no way around the key.
	resp, _ := e.request(http.MethodPost, "/.agw/harness/codex/v1/messages", func(r *http.Request) { r.Header.Del("Authorization") })
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without the key: status %d, want 401", resp.StatusCode)
	}
}

func TestSignInNamesCaller(t *testing.T) {
	const geminiUA = "CloudCodeVSCode/0.73.0 (os_type=macOS; proxy_client=geminicli)"
	for _, tt := range []struct {
		name, path, ua string
		page, log      string
	}{
		{"marker", "/.agw/harness/claude-code/v1/messages", "curl/8",
			"<dd><strong>Claude Code</strong></dd>", "sign in (for Claude Code, from its configuration)\n"},
		{"free text", "/.agw/harness/Our%20%3Cbot%3E/v1/messages", "curl/8",
			"<dd><strong>Our &lt;bot&gt;</strong></dd>", "sign in (for Our <bot>, from its configuration)\n"},
		{"marker over User-Agent", "/.agw/harness/codex/v1/messages", geminiUA,
			"<dd><strong>Codex</strong></dd>", "sign in (for Codex, from its configuration)\n"},
		{"User-Agent", "/v1/messages", geminiUA,
			`<dd><strong>Gemini CLI</strong> <span class="muted">(detected)</span></dd>`, "sign in (for Gemini CLI, detected)\n"},
		{"unknown", "/v1/messages", "secret-agent/1", "An application on this computer needs", "opening the browser to sign in\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			pages := readLanding(t, e)
			e.mustOK(tt.path, func(r *http.Request) { r.Header.Set("User-Agent", tt.ua) })
			if page := <-pages; !strings.Contains(page, tt.page) {
				t.Errorf("landing page lacks %q:\n%s", tt.page, page)
			}
			if log := e.log.String(); !strings.Contains(log, tt.log) || strings.Contains(log, tt.ua) {
				t.Errorf("log lacks %q or has the User-Agent:\n%s", tt.log, log)
			}
		})
	}
}

func TestTraySignInNamesNobody(t *testing.T) {
	e := newEnv(t)
	pages := readLanding(t, e)
	e.proxy.SignIn()
	if page := <-pages; !strings.Contains(page, "You chose Sign in from the agw-token tray menu.") || strings.Contains(page, "<dt>Application</dt>") {
		t.Errorf("landing page:\n%s", page)
	}
	waitFor(t, "sign-in", func() bool { return e.proxy.State().SignedIn })
}

// readLanding makes e's browser hand over the landing page before it goes on.
func readLanding(t *testing.T, e *testEnv) <-chan string {
	t.Helper()
	pages := make(chan string, 1)
	e.setBrowser(func(u string) {
		go func() {
			resp, err := http.Get(u)
			if err != nil {
				t.Error(err)
				pages <- ""
				return
			}
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				t.Error(err)
			}
			pages <- string(body)
			follow(u)
		}()
	})
	return pages
}
