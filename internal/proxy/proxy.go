// Package proxy is a reverse proxy on loopback for harnesses that only accept
// a static API key and a base URL. It checks the harness's local key,
// replaces it with a fresh ID token and forwards the request unchanged to the
// gateway, signing in through the browser when needed.
//
// The package has no OS-specific code. The tray and "agw-token proxy" read
// its state through State and Changed and act through SignIn and SignOut.
package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/nversion/agent-gateway-token-helper/internal/store"
	"github.com/nversion/agent-gateway-token-helper/internal/tokens"
)

// StatusPath is the one path the proxy answers itself instead of forwarding.
const StatusPath = "/.agw/status"

// Service identifies the proxy in the status response, so a second instance
// can tell that the port is taken by this program.
const Service = "agw-token-proxy"

// defaultTokenReuse is how long a token is used without asking the Manager
// again. It is short so that "agw-token logout" in a terminal takes effect
// soon, without a store read on every request.
const defaultTokenReuse = 30 * time.Second

// responseHeaderTimeout bounds the wait for the gateway's response headers.
// A model answering without streaming sends them only when it is done, so it
// is generous; streamed bodies have no limit.
const responseHeaderTimeout = 10 * time.Minute

// Options configures a Proxy.
type Options struct {
	// Gateway is the upstream base URL; request paths are joined onto it.
	Gateway string
	// Listen is the configured loopback host:port, used for the Host check.
	Listen string
	// Key is the local key harnesses must send.
	Key string
	// Manager gets tokens. Its OpenBrowser is wrapped for the pop-up policy.
	Manager *tokens.Manager
	// LoginWait is how long a request waits for a sign-in before it is
	// answered with 401.
	LoginWait time.Duration
	// LoginCooldown is the minimum time between automatic browser pop-ups
	// after a sign-in failed or timed out.
	LoginCooldown time.Duration
	// Log receives one line per request and the proxy's own messages. It
	// never receives headers, bodies, tokens or the local key.
	Log io.Writer
	// Version is reported by the status endpoint.
	Version string
	// Transport overrides the upstream transport; tests use it.
	Transport http.RoundTripper
	// TokenReuse overrides how long a token is reused without asking the
	// Manager; 30s if zero.
	TokenReuse time.Duration
	// Now overrides the clock; tests use it.
	Now func() time.Time
}

// Proxy is the local reverse proxy.
type Proxy struct {
	opts      Options
	gateway   *url.URL
	allowHost map[string]bool
	rp        *httputil.ReverseProxy

	// ctx outlives requests: sign-ins run on it so a harness cancelling its
	// request does not cancel the sign-in.
	ctx    context.Context
	cancel context.CancelFunc

	mu sync.Mutex
	// entry is the last token, fetchedAt when the Manager returned it.
	entry     *store.Entry
	fetchedAt time.Time
	// flight is the token fetch in progress, if any.
	flight *flight
	// lastFailure is when the last sign-in that opened the browser failed.
	lastFailure    time.Time
	signInRequired bool
	signInError    string
	upstreamError  string
	changed        chan struct{}
}

type tokenKey struct{}

// New creates a proxy. Call Close when done to stop a sign-in in progress.
func New(opts Options) (*Proxy, error) {
	gw, err := url.Parse(opts.Gateway)
	if err != nil || gw.Host == "" {
		return nil, fmt.Errorf("invalid gateway %q", opts.Gateway)
	}
	if opts.Key == "" {
		return nil, errors.New("proxy: empty local key")
	}
	if opts.Manager == nil {
		return nil, errors.New("proxy: no token manager")
	}
	if opts.Log == nil {
		opts.Log = io.Discard
	}
	if opts.TokenReuse == 0 {
		opts.TokenReuse = defaultTokenReuse
	}
	allow, err := allowedHosts(opts.Listen)
	if err != nil {
		return nil, err
	}
	transport := opts.Transport
	if transport == nil {
		// The default transport's settings: HTTPS_PROXY, system roots, HTTP/2.
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.ResponseHeaderTimeout = responseHeaderTimeout
		transport = t
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &Proxy{
		opts:      opts,
		gateway:   gw,
		allowHost: allow,
		ctx:       ctx,
		cancel:    cancel,
		changed:   make(chan struct{}),
	}
	p.rp = &httputil.ReverseProxy{
		Rewrite:       p.rewrite,
		Transport:     transport,
		FlushInterval: -1,
		ErrorLog:      nil,
		ModifyResponse: func(*http.Response) error {
			p.setUpstreamError("")
			return nil
		},
		ErrorHandler: p.upstreamFailed,
	}
	// Show who is signed in from the start, without refreshing.
	if e, err := opts.Manager.Stored(); err == nil {
		p.entry = e
	}
	return p, nil
}

// Close stops a sign-in in progress.
func (p *Proxy) Close() {
	p.cancel()
}

func (p *Proxy) now() time.Time {
	if p.opts.Now != nil {
		return p.opts.Now()
	}
	return time.Now()
}

func (p *Proxy) logf(format string, args ...any) {
	_, _ = fmt.Fprintf(p.opts.Log, "%s agw-token proxy: "+format+"\n",
		append([]any{time.Now().Format(time.RFC3339)}, args...)...)
}

// Listen binds the loopback address addr. For localhost it binds 127.0.0.1
// and, when the machine has it, [::1] on the same port.
func Listen(addr string) ([]net.Listener, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(host, "localhost") {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, err
		}
		return []net.Listener{l}, nil
	}
	l4, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return nil, err
	}
	if l6, err := net.Listen("tcp6", net.JoinHostPort("::1", port)); err == nil {
		return []net.Listener{l4, l6}, nil
	}
	return []net.Listener{l4}, nil
}

// Serve answers requests on the listeners until ctx is done.
func (p *Proxy) Serve(ctx context.Context, listeners []net.Listener) error {
	srv := &http.Server{
		Handler:           p.Handler(),
		ReadHeaderTimeout: 30 * time.Second,
	}
	errs := make(chan error, len(listeners))
	for _, l := range listeners {
		go func() { errs <- srv.Serve(l) }()
	}
	var err error
	select {
	case <-ctx.Done():
	case err = <-errs:
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	p.Close()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

// Handler is the proxy's HTTP handler.
func (p *Proxy) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		p.serve(rec, r)
		p.logf("%s %s %d %s", r.Method, r.URL.Path, rec.status(), time.Since(start).Round(time.Millisecond))
	})
}

func (p *Proxy) serve(w http.ResponseWriter, r *http.Request) {
	if msg := p.refuse(r); msg != "" {
		writeError(w, http.StatusForbidden, "permission_error", "PERMISSION_DENIED", msg)
		return
	}
	marker, err := takeMarker(r.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "INVALID_ARGUMENT", "bad escape in the path: "+err.Error())
		return
	}
	authorized := p.hasKey(r)
	if r.URL.Path == StatusPath {
		p.serveStatus(w, authorized)
		return
	}
	if !authorized {
		writeError(w, http.StatusUnauthorized, "authentication_error", "UNAUTHENTICATED",
			"missing or wrong local key: use the key that \"agw-token proxy key\" prints as the API key")
		return
	}
	e, err := p.token(r.Context(), requestCaller(marker, r))
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeError(w, http.StatusUnauthorized, "authentication_error", "UNAUTHENTICATED", err.Error())
		return
	}
	// Without this the server takes the rest of the request for itself once
	// the answer begins. If the gateway answers early, the forwarded request
	// then breaks off, and the answer with it.
	_ = http.NewResponseController(w).EnableFullDuplex()
	p.rp.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tokenKey{}, e.IDToken)))
}

// credentialHeaders are where harnesses put an API key.
var credentialHeaders = []string{"Authorization", "X-Api-Key", "Api-Key", "X-Goog-Api-Key"}

func (p *Proxy) rewrite(pr *httputil.ProxyRequest) {
	pr.SetURL(p.gateway)
	pr.Out.URL.RawQuery = dropQueryKey(pr.Out.URL.RawQuery, "key")
	for _, h := range credentialHeaders {
		pr.Out.Header.Del(h)
	}
	// Rewrite already drops X-Forwarded-*; Forwarded says the same.
	pr.Out.Header.Del("Forwarded")
	tok, _ := pr.In.Context().Value(tokenKey{}).(string)
	pr.Out.Header.Set("Authorization", "Bearer "+tok)
}

// dropQueryKey removes every name parameter from a raw query and leaves the
// rest exactly as it was, in order and escaping.
func dropQueryKey(raw, name string) string {
	if raw == "" {
		return raw
	}
	parts := strings.Split(raw, "&")
	kept := parts[:0]
	for _, part := range parts {
		k, _, _ := strings.Cut(part, "=")
		if uk, err := url.QueryUnescape(k); err == nil && uk == name {
			continue
		}
		kept = append(kept, part)
	}
	return strings.Join(kept, "&")
}

func (p *Proxy) upstreamFailed(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		// The harness went away; nothing to answer.
		return
	}
	p.setUpstreamError(err.Error())
	p.logf("upstream: %v", err)
	writeError(w, http.StatusBadGateway, "api_error", "UNAVAILABLE", "agw-token proxy could not reach the gateway: "+err.Error())
}

// statusRecorder remembers the response status for the log and passes
// flushes through, which streaming needs.
type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.code == 0 {
		s.code = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.code == 0 {
		s.code = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

func (s *statusRecorder) status() int {
	if s.code == 0 {
		// Nothing written: the client went away.
		return 499
	}
	return s.code
}
