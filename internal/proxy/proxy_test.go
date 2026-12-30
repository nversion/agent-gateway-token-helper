package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nversion/agent-gateway-token-helper/internal/config"
	"github.com/nversion/agent-gateway-token-helper/internal/login"
	"github.com/nversion/agent-gateway-token-helper/internal/oidctest"
	"github.com/nversion/agent-gateway-token-helper/internal/store"
	"github.com/nversion/agent-gateway-token-helper/internal/tokens"
)

const testKey = "agw-local-test-key"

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

// follow plays a browser that is already signed in: it continues from the
// landing page, and the fake provider redirects straight to the loopback
// callback.
func follow(u string) {
	if strings.Contains(u, "/.agw/start/") {
		u += login.ContinueSuffix
	}
	resp, err := http.Get(u)
	if err == nil {
		_ = resp.Body.Close()
	}
}

// seen is one request as the gateway received it.
type seen struct {
	path, query, host string
	header            http.Header
}

type testEnv struct {
	t        *testing.T
	provider *oidctest.Provider
	proxy    *Proxy
	url      string
	log      *syncBuffer

	// browse plays the browser; it defaults to following the URL at once.
	browseMu sync.Mutex
	browse   func(string)
	opens    atomic.Int32

	upstreamMu sync.Mutex
	upstream   []seen
	// handle answers upstream requests after they are recorded.
	handle http.HandlerFunc

	clockMu sync.Mutex
	clock   time.Time
}

type envOption func(*Options, *tokens.Manager)

func newEnv(t *testing.T, opts ...envOption) *testEnv {
	t.Helper()
	e := &testEnv{t: t, log: &syncBuffer{}, browse: func(u string) { go follow(u) }}
	e.handle = func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }
	e.provider = oidctest.Start(t, oidctest.Options{})

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.upstreamMu.Lock()
		e.upstream = append(e.upstream, seen{r.URL.Path, r.URL.RawQuery, r.Host, r.Header.Clone()})
		e.upstreamMu.Unlock()
		e.handle(w, r)
	}))
	t.Cleanup(up.Close)

	home := t.TempDir()
	st, err := store.Open("file", home)
	if err != nil {
		t.Fatal(err)
	}
	m := &tokens.Manager{
		Config: &config.Config{
			Issuer:       e.provider.Issuer(),
			ClientID:     e.provider.ClientID(),
			Scopes:       []string{"openid", "email", "offline_access"},
			MinValid:     5 * time.Minute,
			RedirectHost: "127.0.0.1",
			PortSearch:   1,
			CallbackPath: "/callback",
			LoginTimeout: 10 * time.Second,
			Dirs:         config.Dirs{Config: home, Cache: filepath.Join(home, "cache"), State: home},
		},
		Store: st,
		OpenBrowser: func(u string) error {
			e.opens.Add(1)
			e.browseMu.Lock()
			b := e.browse
			e.browseMu.Unlock()
			b(u)
			return nil
		},
		Stderr: e.log,
		Now:    e.now,
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	o := Options{
		Gateway:       up.URL + "/base",
		Listen:        ln.Addr().String(),
		Key:           testKey,
		Manager:       m,
		LoginWait:     10 * time.Second,
		LoginCooldown: time.Hour,
		Log:           e.log,
		Version:       "test",
		Now:           e.now,
	}
	for _, opt := range opts {
		opt(&o, m)
	}
	e.proxy, err = New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.proxy.Close)
	srv := httptest.NewUnstartedServer(e.proxy.Handler())
	_ = srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	e.url = srv.URL
	return e
}

func (e *testEnv) now() time.Time {
	e.clockMu.Lock()
	defer e.clockMu.Unlock()
	if e.clock.IsZero() {
		return time.Now()
	}
	return e.clock
}

func (e *testEnv) setClock(t time.Time) {
	e.clockMu.Lock()
	defer e.clockMu.Unlock()
	e.clock = t
}

func (e *testEnv) setBrowser(b func(string)) {
	e.browseMu.Lock()
	defer e.browseMu.Unlock()
	e.browse = b
}

func (e *testEnv) seen() []seen {
	e.upstreamMu.Lock()
	defer e.upstreamMu.Unlock()
	return append([]seen(nil), e.upstream...)
}

// request sends a request with the local key as a bearer token, unless
// prepare changes that.
func (e *testEnv) request(method, path string, prepare func(*http.Request)) (*http.Response, string) {
	e.t.Helper()
	req, err := http.NewRequest(method, e.url+path, strings.NewReader(`{"model":"m"}`))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+testKey)
	if prepare != nil {
		prepare(req)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp, string(body)
}

func (e *testEnv) mustOK(path string, prepare func(*http.Request)) {
	e.t.Helper()
	resp, body := e.request(http.MethodPost, path, prepare)
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("POST %s: %d %s\nlog:\n%s", path, resp.StatusCode, body, e.log)
	}
}

func (e *testEnv) storedToken() string {
	e.t.Helper()
	entry, err := e.proxy.opts.Manager.Stored()
	if err != nil {
		e.t.Fatal(err)
	}
	return entry.IDToken
}

// waitFor polls cond until it holds or the test times out.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestReplacesCredential(t *testing.T) {
	e := newEnv(t)
	places := map[string]func(*http.Request){
		"Authorization": nil,
		"x-api-key": func(r *http.Request) {
			r.Header.Del("Authorization")
			r.Header.Set("x-api-key", testKey)
		},
		"api-key": func(r *http.Request) {
			r.Header.Del("Authorization")
			r.Header.Set("api-key", testKey)
		},
		"x-goog-api-key": func(r *http.Request) {
			r.Header.Del("Authorization")
			r.Header.Set("x-goog-api-key", testKey)
		},
		"key parameter": func(r *http.Request) {
			r.Header.Del("Authorization")
			r.URL.RawQuery = "alt=sse&key=" + testKey + "&x=a%2Fb"
		},
		"every place": func(r *http.Request) {
			for _, h := range []string{"x-api-key", "api-key", "x-goog-api-key"} {
				r.Header.Set(h, testKey)
			}
			r.Header.Set("X-Forwarded-For", "10.0.0.1")
			r.Header.Set("Forwarded", "for=10.0.0.1")
			r.URL.RawQuery = "alt=sse&key=" + testKey + "&x=a%2Fb"
		},
	}
	for name, prepare := range places {
		t.Run(name, func(t *testing.T) {
			before := len(e.seen())
			e.mustOK("/v1beta/models/gemini:streamGenerateContent", prepare)
			all := e.seen()
			if len(all) != before+1 {
				t.Fatalf("upstream saw %d requests, want 1", len(all)-before)
			}
			got := all[len(all)-1]
			if got.path != "/base/v1beta/models/gemini:streamGenerateContent" {
				t.Errorf("path %q", got.path)
			}
			if strings.Contains(got.query, "key=") {
				t.Errorf("query %q still has the key", got.query)
			}
			if strings.Contains(name, "key parameter") || name == "every place" {
				if got.query != "alt=sse&x=a%2Fb" {
					t.Errorf("query %q, want the other parameters unchanged", got.query)
				}
			}
			if want := "Bearer " + e.storedToken(); got.header.Get("Authorization") != want {
				t.Errorf("Authorization %q, want the ID token", got.header.Get("Authorization"))
			}
			for _, h := range []string{"X-Api-Key", "Api-Key", "X-Goog-Api-Key", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "Forwarded"} {
				if v := got.header.Get(h); v != "" {
					t.Errorf("%s reached the gateway: %q", h, v)
				}
			}
			if !strings.HasPrefix(e.url, "http://") || got.host == strings.TrimPrefix(e.url, "http://") {
				t.Errorf("upstream Host %q is the proxy's", got.host)
			}
		})
	}
	if strings.Contains(e.log.String(), testKey) || strings.Contains(e.log.String(), e.storedToken()) {
		t.Errorf("log contains the key or the token:\n%s", e.log)
	}
}

func TestRefusals(t *testing.T) {
	e := newEnv(t)
	tests := []struct {
		name    string
		method  string
		prepare func(*http.Request)
		want    int
	}{
		{"no key", http.MethodPost, func(r *http.Request) { r.Header.Del("Authorization") }, http.StatusUnauthorized},
		{"wrong key", http.MethodPost, func(r *http.Request) { r.Header.Set("Authorization", "Bearer nope") }, http.StatusUnauthorized},
		{"wrong key in x-api-key", http.MethodPost, func(r *http.Request) {
			r.Header.Del("Authorization")
			r.Header.Set("x-api-key", testKey+"x")
		}, http.StatusUnauthorized},
		{"foreign Host", http.MethodPost, func(r *http.Request) { r.Host = "evil.example:80" }, http.StatusForbidden},
		{"foreign Host on the right port", http.MethodPost, func(r *http.Request) {
			_, port, _ := net.SplitHostPort(strings.TrimPrefix(e.url, "http://"))
			r.Host = "rebind.example:" + port
		}, http.StatusForbidden},
		{"Origin", http.MethodPost, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, http.StatusForbidden},
		{"cross-site fetch", http.MethodPost, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		{"preflight", http.MethodOptions, nil, http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := e.request(tt.method, "/v1/messages", tt.prepare)
			if resp.StatusCode != tt.want {
				t.Fatalf("status %d, want %d: %s", resp.StatusCode, tt.want, body)
			}
			var msg struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(body), &msg); err != nil || msg.Error.Message == "" {
				t.Fatalf("body %q is not a JSON error", body)
			}
		})
	}
	if n := len(e.seen()); n != 0 {
		t.Fatalf("upstream saw %d requests", n)
	}
	if c := e.provider.Counters(); c.Authorize != 0 {
		t.Fatalf("a refused request started a sign-in: %+v", c)
	}

	// localhost with the right port is the same address.
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(e.url, "http://"))
	e.mustOK("/v1/messages", func(r *http.Request) { r.Host = "localhost:" + port })
}

func TestStatus(t *testing.T) {
	e := newEnv(t)
	status := func(withKey bool) (State, string) {
		t.Helper()
		resp, body := e.request(http.MethodGet, StatusPath, func(r *http.Request) {
			if !withKey {
				r.Header.Del("Authorization")
			}
		})
		var s State
		if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &s) != nil {
			t.Fatalf("status: %d %s", resp.StatusCode, body)
		}
		return s, body
	}

	if s, _ := status(true); s.Service != Service || s.SignedIn {
		t.Fatalf("before sign-in: %+v", s)
	}
	e.mustOK("/v1/messages", nil)

	s, body := status(true)
	if !s.SignedIn || s.Email != "alice@example.com" || s.Listen == "" || s.Gateway == "" {
		t.Fatalf("with key: %+v", s)
	}
	if strings.Contains(body, e.storedToken()) || strings.Contains(body, testKey) {
		t.Fatalf("status leaks the token or key: %s", body)
	}
	s, _ = status(false)
	if s.Service != Service || s.Version != "test" || s.SignedIn || s.Email != "" || s.Gateway != "" {
		t.Fatalf("without key: %+v", s)
	}
	if n := len(e.seen()); n != 1 {
		t.Fatalf("status requests reached the gateway: %d requests", n)
	}
}

func TestStreaming(t *testing.T) {
	e := newEnv(t)
	release := make(chan struct{})
	e.handle = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		<-release
		_, _ = io.WriteString(w, "data: second\n\n")
	}
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()

	req, _ := http.NewRequest(http.MethodPost, e.url+"/v1/chat/completions", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+testKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	r := bufio.NewReader(resp.Body)
	got := make(chan string, 1)
	go func() {
		line, _ := r.ReadString('\n')
		got <- line
	}()
	select {
	case line := <-got:
		if line != "data: first\n" {
			t.Fatalf("first line %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first event did not arrive before the response ended")
	}
	close(release)
	rest, _ := io.ReadAll(r)
	if !strings.Contains(string(rest), "data: second") {
		t.Fatalf("rest %q", rest)
	}
}

func TestConcurrentRequestsSignInOnce(t *testing.T) {
	e := newEnv(t)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			req, _ := http.NewRequest(http.MethodPost, e.url+"/v1/messages", strings.NewReader("{}"))
			req.Header.Set("x-api-key", testKey)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("status %d", resp.StatusCode)
			}
		})
	}
	wg.Wait()
	if c := e.provider.Counters(); c.Authorize != 1 {
		t.Fatalf("%d sign-ins, want 1", c.Authorize)
	}
	if n := e.opens.Load(); n != 1 {
		t.Fatalf("browser opened %d times, want 1", n)
	}
}

func TestLoginWait(t *testing.T) {
	e := newEnv(t, func(o *Options, _ *tokens.Manager) { o.LoginWait = 200 * time.Millisecond })
	urls := make(chan string, 1)
	e.setBrowser(func(u string) { urls <- u })

	resp, body := e.request(http.MethodPost, "/v1/messages", nil)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "browser window was opened") {
		t.Fatalf("first request: %d %s", resp.StatusCode, body)
	}
	if s := e.proxy.State(); !s.SigningIn {
		t.Fatalf("state %+v, want signing in", s)
	}
	// The user finishes signing in after the request gave up.
	follow(<-urls)
	waitFor(t, "sign-in", func() bool { return e.proxy.State().SignedIn })
	e.mustOK("/v1/messages", nil)
	if c := e.provider.Counters(); c.Authorize != 1 {
		t.Fatalf("%d sign-ins, want 1", c.Authorize)
	}
}

func TestCooldown(t *testing.T) {
	e := newEnv(t, func(_ *Options, m *tokens.Manager) { m.Config.LoginTimeout = 300 * time.Millisecond })
	// The user ignores the browser window.
	e.setBrowser(func(string) {})

	resp, body := e.request(http.MethodPost, "/v1/messages", nil)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "waiting for the browser sign-in") {
		t.Fatalf("first request: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(http.MethodPost, "/v1/messages", nil)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "no browser window opens automatically") {
		t.Fatalf("request in the cooldown: %d %s", resp.StatusCode, body)
	}
	if n := e.opens.Load(); n != 1 {
		t.Fatalf("browser opened %d times in the cooldown, want 1", n)
	}
	if s := e.proxy.State(); !s.SignInRequired || s.SigningIn {
		t.Fatalf("state %+v", s)
	}

	// An explicit sign-in is not held back.
	e.setBrowser(func(u string) { go follow(u) })
	e.proxy.SignIn()
	waitFor(t, "sign-in", func() bool { return e.proxy.State().SignedIn })
	if n := e.opens.Load(); n != 2 {
		t.Fatalf("browser opened %d times, want 2", n)
	}
	e.mustOK("/v1/messages", nil)
	if s := e.proxy.State(); s.SignInRequired {
		t.Fatalf("state after sign-in %+v", s)
	}
}

func TestSignInReplacesWaitingSignIn(t *testing.T) {
	e := newEnv(t)
	urls := make(chan string, 2)
	e.setBrowser(func(u string) { urls <- u })
	done := make(chan int)
	go func() {
		resp, _ := e.request(http.MethodPost, "/v1/messages", nil)
		done <- resp.StatusCode
	}()
	<-urls // the automatic sign-in's window, which the user closed
	e.proxy.SignIn()
	follow(<-urls)
	if code := <-done; code != http.StatusOK {
		t.Fatalf("waiting request: %d", code)
	}
}

func TestTokenRollover(t *testing.T) {
	e := newEnv(t, func(o *Options, _ *tokens.Manager) { o.TokenReuse = time.Millisecond })
	e.mustOK("/v1/messages", nil)
	first := e.storedToken()
	entry, _ := e.proxy.opts.Manager.Stored()

	// The token is now within min-valid of expiring.
	e.provider.SetTokenTTL(2 * time.Hour)
	e.setClock(entry.Expiry.Add(-time.Minute))
	for range 5 {
		e.mustOK("/v1/messages", nil)
	}
	all := e.seen()
	if got := all[len(all)-1].header.Get("Authorization"); got == "Bearer "+first {
		t.Fatal("the gateway still got the old token")
	}
	if c := e.provider.Counters(); c.Refresh != 1 || c.Authorize != 1 {
		t.Fatalf("counters %+v, want one refresh and one sign-in", c)
	}
}

func TestUpstreamUnauthorizedPassedThrough(t *testing.T) {
	e := newEnv(t)
	e.mustOK("/v1/messages", nil)
	e.handle = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"not on the roster"}`)
	}
	resp, body := e.request(http.MethodPost, "/v1/messages", nil)
	if resp.StatusCode != http.StatusUnauthorized || body != `{"error":"not on the roster"}` {
		t.Fatalf("got %d %s", resp.StatusCode, body)
	}
	// Let a sign-in it might have started show up.
	time.Sleep(100 * time.Millisecond)
	if c := e.provider.Counters(); c.Authorize != 1 || c.Refresh != 0 {
		t.Fatalf("counters %+v: the gateway's 401 started a sign-in", c)
	}
	if n := e.opens.Load(); n != 1 {
		t.Fatalf("browser opened %d times", n)
	}
}

func TestUpstreamDown(t *testing.T) {
	e := newEnv(t, func(o *Options, _ *tokens.Manager) { o.Gateway = "http://127.0.0.1:1" })
	resp, body := e.request(http.MethodPost, "/v1/messages", nil)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("got %d %s", resp.StatusCode, body)
	}
	if s := e.proxy.State(); s.UpstreamError == "" {
		t.Fatalf("state %+v has no upstream error", s)
	}
}

func TestSignOut(t *testing.T) {
	e := newEnv(t)
	e.mustOK("/v1/messages", nil)
	if err := e.proxy.SignOut(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := e.proxy.State(); s.SignedIn {
		t.Fatalf("state after sign-out %+v", s)
	}
	e.mustOK("/v1/messages", nil)
	if c := e.provider.Counters(); c.Authorize != 2 {
		t.Fatalf("%d sign-ins, want 2", c.Authorize)
	}
}

func TestLoadOrCreateKey(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	keys := make([]string, 5)
	for i := range keys {
		wg.Go(func() {
			k, err := LoadOrCreateKey(context.Background(), dir)
			if err != nil {
				t.Error(err)
			}
			keys[i] = k
		})
	}
	wg.Wait()
	for _, k := range keys {
		if k != keys[0] || !strings.HasPrefix(k, KeyPrefix) || len(k) < len(KeyPrefix)+20 {
			t.Fatalf("keys %q", keys)
		}
	}
}

func TestDropQueryKey(t *testing.T) {
	for raw, want := range map[string]string{
		"":                       "",
		"key=x":                  "",
		"alt=sse&key=x":          "alt=sse",
		"k%65y=x&a=1&key&b=%2F+": "a=1&b=%2F+",
		"keys=1&monkey=2":        "keys=1&monkey=2",
	} {
		if got := dropQueryKey(raw, "key"); got != want {
			t.Errorf("dropQueryKey(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestLogRotates(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	line := bytes.Repeat([]byte("x"), 1000)
	for range 2 * maxLogSize / len(line) {
		if _, err := l.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	if l.size > maxLogSize {
		t.Fatalf("log is %d bytes, cap %d", l.size, maxLogSize)
	}
	if _, err := os.Stat(filepath.Join(dir, LogFile+".1")); err != nil {
		t.Fatalf("no rotated log: %v", err)
	}
}
