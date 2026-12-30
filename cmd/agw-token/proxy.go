package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/nversion/agent-gateway-token-helper/internal/autostart"
	"github.com/nversion/agent-gateway-token-helper/internal/browser"
	"github.com/nversion/agent-gateway-token-helper/internal/config"
	"github.com/nversion/agent-gateway-token-helper/internal/proxy"
	"github.com/nversion/agent-gateway-token-helper/internal/tokens"
	"github.com/nversion/agent-gateway-token-helper/internal/tray"
)

const trayTitle = "Agent Gateway proxy"

// tee writes to the log file and to stderr. Unlike io.MultiWriter it keeps
// writing to the file when stderr fails, as it does in agw-tokenw.exe,
// which has no console.
type tee struct {
	stderr io.Writer
	file   io.Writer
}

func (t tee) Write(b []byte) (int, error) {
	_, _ = t.stderr.Write(b)
	return t.file.Write(b)
}

// runProxy runs the proxy until ctx is done or, with a tray, until Quit.
// Messages go to stderr and to the log file in the state directory.
func runProxy(ctx context.Context, m *tokens.Manager, stderr io.Writer, withTray bool) int {
	cfg := m.Config
	if cfg.Gateway == "" {
		if withTray {
			return 0
		}
		_, _ = fmt.Fprintln(stderr, "agw-token: --gateway is required for proxy")
		return 2
	}
	logFile, err := proxy.OpenLog(cfg.Dirs.State)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "agw-token: opening the proxy log: %v\n", err)
		return 1
	}
	defer func() { _ = logFile.Close() }()
	log := tee{stderr, logFile}
	logf := func(format string, args ...any) {
		_, _ = fmt.Fprintf(log, "%s agw-token proxy: "+format+"\n", append([]any{time.Now().Format(time.RFC3339)}, args...)...)
	}
	// fail reports an error. With a tray, which nobody may be watching, it
	// shows the error in the tray and exits 0 after Quit, so launchd does
	// not restart it in a loop.
	fail := func(status, format string, args ...any) int {
		logf(format, args...)
		if withTray {
			return trayError(ctx, status, logFile.Path(), logf)
		}
		return 1
	}

	key, err := proxy.LoadOrCreateKey(ctx, cfg.Dirs.State)
	if err != nil {
		return fail("Local key error", "local key: %v", err)
	}
	m.Stderr = log
	p, err := proxy.New(proxy.Options{
		Gateway:       cfg.Gateway,
		Listen:        cfg.ProxyListen,
		Key:           key,
		Manager:       m,
		LoginWait:     cfg.ProxyLoginWait,
		LoginCooldown: cfg.ProxyLoginCooldown,
		Log:           log,
		Version:       buildVersion(),
	})
	if err != nil {
		return fail("Configuration error", "%v", err)
	}
	defer p.Close()

	listeners, err := proxy.Listen(cfg.ProxyListen)
	if err != nil {
		if running, _ := runningProxy(cfg.ProxyListen, ""); running {
			if withTray {
				// The second instance started at login, or twice by hand.
				logf("another agw-token proxy is already listening on %s; exiting", cfg.ProxyListen)
				return 0
			}
			logf("another agw-token proxy is already listening on %s", cfg.ProxyListen)
			return 1
		}
		return fail("Port "+portOf(cfg.ProxyListen)+" is in use", "listening on %s: %v", cfg.ProxyListen, err)
	}
	logf("version %s listening on http://%s, forwarding to %s (log %s)", buildVersion(), cfg.ProxyListen, cfg.Gateway, logFile.Path())

	if !withTray {
		err = p.Serve(ctx, listeners)
	} else {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		served := make(chan error, 1)
		go func() {
			served <- p.Serve(ctx, listeners)
			cancel()
		}()
		// The tray runs on this goroutine: on macOS it must be the main one.
		if terr := runTray(ctx, cancel, p, m, logFile.Path(), logf); terr != nil {
			if errors.Is(terr, tray.ErrUnavailable) {
				logf("no system tray available; running without an icon")
			} else {
				logf("tray: %v; running without an icon", terr)
			}
			<-ctx.Done()
		}
		err = <-served
	}
	if err != nil {
		return fail("Proxy error", "%v", err)
	}
	logf("stopped")
	return 0
}

func portOf(addr string) string {
	return addr[strings.LastIndex(addr, ":")+1:]
}

// runTray shows the proxy's state in the tray and acts on its menu until
// ctx is done.
func runTray(ctx context.Context, quit context.CancelFunc, p *proxy.Proxy, m *tokens.Manager, logPath string, logf func(string, ...any)) error {
	// Where there is no dialog, the decoded token shown from the menu goes
	// to a file next to the log. It holds no signature, so it is not a
	// credential, but it names the user: it is readable by the user only and
	// removed on sign-out and quit.
	decodedPath := filepath.Join(filepath.Dir(logPath), "decoded-token.json")
	defer func() { _ = os.Remove(decodedPath) }()
	updates := make(chan tray.State)
	go func() {
		// Expiry changes the state without an event; look again now and then.
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		last := trayState(p.State())
		for {
			changed := p.Changed()
			if s := trayState(p.State()); s != last {
				select {
				case updates <- s:
					last = s
				case <-ctx.Done():
					return
				}
			}
			select {
			case <-changed:
			case <-tick.C:
			case <-ctx.Done():
				return
			}
		}
	}()
	return tray.Run(ctx, tray.Options{
		Title:   trayTitle,
		Updates: updates,
		Initial: trayState(p.State()),
		Logf:    logf,
		OnClick: func(it tray.Item) {
			switch it {
			case tray.ItemSignIn:
				logf("sign-in requested from the tray")
				p.SignIn()
			case tray.ItemSignOut:
				logf("sign-out requested from the tray")
				if err := p.SignOut(ctx); err != nil {
					logf("signing out: %v", err)
				}
				_ = os.Remove(decodedPath)
			case tray.ItemShowToken:
				if err := showDecoded(m, decodedPath); err != nil {
					logf("showing the decoded token: %v", err)
				}
			case tray.ItemOpenLog:
				if err := browser.Open(logPath); err != nil {
					logf("opening the log: %v", err)
				}
			case tray.ItemQuit:
				logf("quit from the tray")
				quit()
			}
		},
	})
}

// showDecoded shows the stored token's header and claims in a dialog. Where
// the system has no dialog it writes them to path and opens that instead.
func showDecoded(m *tokens.Manager, path string) error {
	e, err := m.Stored()
	if err != nil {
		return err
	}
	if e == nil {
		return errors.New("no stored token")
	}
	var b strings.Builder
	if err := writeDecoded(&b, e.IDToken); err != nil {
		return err
	}
	who := e.Email
	if who == "" {
		who = e.Subject
	}
	info := fmt.Sprintf("Signed in as %s until %s. Header and claims, without the signature:", who, e.Expiry.Local().Format("2 Jan 15:04"))
	err = tray.ShowText("Decoded ID token", info, strings.TrimSpace(b.String()))
	if !errors.Is(err, tray.ErrUnavailable) {
		return err
	}
	if err := writeDecodedFile(m, path); err != nil {
		return err
	}
	return browser.Open(path)
}

// writeDecodedFile writes the stored token's header and payload to path,
// readable by the user only.
func writeDecodedFile(m *tokens.Manager, path string) error {
	e, err := m.Stored()
	if err != nil {
		return err
	}
	if e == nil {
		return errors.New("no stored token")
	}
	// Removed first so a file left with wider permissions is not reused.
	_ = os.Remove(path)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := writeDecoded(f, e.IDToken); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// trayState turns the proxy's state into the icon and status line.
func trayState(s proxy.State) tray.State {
	who := s.Email
	if who == "" {
		who = s.Subject
	}
	switch {
	case s.SigningIn:
		return tray.State{Icon: tray.IconSignInRequired, Status: "Signing in: continue in your browser", SignedIn: s.SignedIn}
	case s.SignedIn && s.UpstreamError != "":
		return tray.State{Icon: tray.IconError, Status: "Gateway unreachable (signed in as " + who + ")", SignedIn: true}
	case s.SignedIn:
		return tray.State{Icon: tray.IconSignedIn, Status: "Signed in as " + who, SignedIn: true}
	case s.SignInRequired:
		return tray.State{Icon: tray.IconSignInRequired, Status: "Sign-in required"}
	default:
		return tray.State{Icon: tray.IconSignInRequired, Status: "Not signed in"}
	}
}

// trayError shows an error in the tray, with only "Open log" and "Quit"
// doing anything, until Quit. It returns 0: the error is in the log, and a
// failed exit would make launchd start it again.
func trayError(ctx context.Context, status, logPath string, logf func(string, ...any)) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	err := tray.Run(ctx, tray.Options{
		Title:   trayTitle,
		Updates: make(chan tray.State),
		Initial: tray.State{Icon: tray.IconError, Status: status + " (see log)"},
		Logf:    logf,
		OnClick: func(it tray.Item) {
			switch it {
			case tray.ItemOpenLog:
				_ = browser.Open(logPath)
			case tray.ItemQuit:
				cancel()
			}
		},
	})
	if err != nil {
		logf("no system tray to show the error: %v", err)
	}
	return 0
}

// trayConfigError handles a configuration error in tray mode, where there
// may be no terminal to print it to.
func trayConfigError(ctx context.Context, cfgErr error, src config.Sources) int {
	dirs, err := config.ResolveDirs(getenv(src))
	if err != nil {
		return 0
	}
	l, err := proxy.OpenLog(dirs.State)
	if err != nil {
		return 0
	}
	defer func() { _ = l.Close() }()
	logf := func(format string, args ...any) {
		_, _ = fmt.Fprintf(tee{os.Stderr, l}, "%s agw-token proxy: "+format+"\n", append([]any{time.Now().Format(time.RFC3339)}, args...)...)
	}
	logf("configuration error: %v", cfgErr)
	return trayError(ctx, "Configuration error", l.Path(), logf)
}

func getenv(src config.Sources) func(string) string {
	if src.Getenv != nil {
		return src.Getenv
	}
	return os.Getenv
}

// runningProxy reports whether an agw-token proxy answers on addr, and with
// key, returns its full state.
func runningProxy(addr, key string) (bool, proxy.State) {
	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "http://"+addr+proxy.StatusPath, nil)
	if err != nil {
		return false, proxy.State{}
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, proxy.State{}
	}
	defer func() { _ = resp.Body.Close() }()
	var s proxy.State
	ok := resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&s) == nil && s.Service == proxy.Service
	return ok, s
}

// stopProxy stops the proxy answering on addr, if it is ours, and waits
// for the port to be free. It reports whether one was running.
func stopProxy(addr, key string) (bool, error) {
	running, s := runningProxy(addr, key)
	if !running {
		return false, nil
	}
	if s.PID == 0 {
		return true, fmt.Errorf("the proxy on %s did not accept the local key, so it was not stopped", addr)
	}
	proc, err := os.FindProcess(s.PID)
	if err != nil {
		return true, err
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		// Windows has no SIGTERM.
		if err := proc.Kill(); err != nil {
			return true, fmt.Errorf("stopping the proxy (pid %d): %w", s.PID, err)
		}
	}
	for range 50 {
		if running, _ := runningProxy(addr, ""); !running {
			return true, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true, fmt.Errorf("the proxy (pid %d) on %s did not stop", s.PID, addr)
}

// proxyInstall writes the start-at-login entry with the flags that were
// given, and starts it.
func proxyInstall(ctx context.Context, m *tokens.Manager, src config.Sources, stdout, stderr io.Writer) int {
	cfg := m.Config
	errorf := func(code int, format string, args ...any) int {
		_, _ = fmt.Fprintf(stderr, "agw-token: "+format+"\n", args...)
		return code
	}
	// The entry runs without this shell's environment.
	if gw, err := config.Lookup(withoutEnv(src), "gateway"); err != nil {
		return errorf(2, "%v", err)
	} else if gw == "" {
		return errorf(2, "set the gateway with --gateway or in agw-token.json first; environment variables are not copied into the entry")
	}
	fromEnv := envSettings(src)
	entry, err := proxyEntry(src, cfg)
	if err != nil {
		return errorf(1, "%v", err)
	}

	key, err := proxy.LoadOrCreateKey(ctx, cfg.Dirs.State)
	if err != nil {
		return errorf(1, "%v", err)
	}
	if stopped, err := stopProxy(cfg.ProxyListen, key); err != nil {
		return errorf(1, "%v", err)
	} else if stopped {
		_, _ = fmt.Fprintf(stdout, "Stopped the proxy that was running on %s.\n", cfg.ProxyListen)
	}
	where, err := autostart.Install(entry)
	if err != nil {
		return errorf(1, "%v", err)
	}
	_, _ = fmt.Fprintf(stdout, "Wrote %s, which starts at login:\n  %s\n", where, entry)
	_, _ = fmt.Fprintf(stdout, "The proxy is starting now on http://%s, forwarding to %s.\n", cfg.ProxyListen, cfg.Gateway)
	_, _ = fmt.Fprintln(stdout, `Use the output of "agw-token proxy key" as the API key in your harness.`)
	if len(fromEnv) > 0 {
		_, _ = fmt.Fprintf(stdout, "Not copied into the entry: %s. Pass them as flags or put them in agw-token.json if the proxy needs them.\n", strings.Join(fromEnv, ", "))
	}
	return 0
}

// withoutEnv returns src without AGW_* settings, as a program started by the
// system or by a harness sees it. AGW_HOME is kept: it says where this user's
// files are rather than what is in them.
func withoutEnv(src config.Sources) config.Sources {
	env := getenv(src)
	src.Getenv = func(k string) string {
		if k == "AGW_HOME" {
			return env(k)
		}
		return ""
	}
	return src
}

// envSettings returns the AGW_* variables that are set.
func envSettings(src config.Sources) []string {
	var out []string
	for _, k := range append([]string{"profile"}, config.Keys...) {
		if getenv(src)(config.EnvName(k)) != "" {
			out = append(out, config.EnvName(k))
		}
	}
	return out
}

// proxyEntry returns the start-at-login entry for the flags that were given.
func proxyEntry(src config.Sources, cfg *config.Config) (autostart.Entry, error) {
	running, err := os.Executable()
	if err != nil {
		return autostart.Entry{}, err
	}
	exe, err := autostart.Executable(running)
	if err != nil {
		return autostart.Entry{}, err
	}
	args := []string{"proxy", "--tray"}
	for _, k := range slices.Sorted(maps.Keys(src.Flags)) {
		args = append(args, "--"+k+"="+src.Flags[k])
	}
	args = append(args, nameSelection(src, cfg, exe)...)
	return autostart.Entry{Exe: exe, Args: args}, nil
}

// nameSelection returns the --provider and --profile flags the entry needs
// because the executable's name or build picked them, and the program the
// entry runs would not. That happens on Windows, where the entry runs
// agw-tokenw.exe even when agw-token-google.exe was installed.
func nameSelection(src config.Sources, cfg *config.Config, exe string) []string {
	entrySrc := src
	entrySrc.ExeName = filepath.Base(exe)
	if entrySrc.ExeName != src.ExeName {
		// agw-tokenw.exe is built without a default provider.
		entrySrc.DefaultProvider = ""
	}
	entryCfg, err := config.Load(entrySrc)
	var out []string
	if _, ok := src.Flags["profile"]; !ok && (err != nil || entryCfg.Profile != cfg.Profile) && cfg.Profile != "default" {
		out = append(out, "--profile="+cfg.Profile)
	}
	if _, ok := src.Flags["provider"]; !ok && (err != nil || entryCfg.Provider != cfg.Provider) {
		out = append(out, "--provider="+cfg.Provider)
	}
	return out
}

// proxyUninstall removes the start-at-login entry and stops the proxy. It
// needs no provider settings.
func proxyUninstall(ctx context.Context, stdout, stderr io.Writer, src config.Sources) int {
	listen, err := config.Lookup(src, "proxy-listen")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "agw-token: %v\n", err)
		return 2
	}
	if listen == "" {
		listen = config.Default("proxy-listen")
	}
	where, removed, err := autostart.Uninstall()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "agw-token: removing %s: %v\n", where, err)
		return 1
	}
	if removed {
		_, _ = fmt.Fprintf(stdout, "Removed %s.\n", where)
	} else {
		_, _ = fmt.Fprintf(stdout, "No start-at-login entry at %s.\n", where)
	}
	dirs, err := config.ResolveDirs(getenv(src))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "agw-token: %v\n", err)
		return 1
	}
	key, err := proxy.LoadOrCreateKey(ctx, dirs.State)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "agw-token: %v\n", err)
		return 1
	}
	stopped, err := stopProxy(listen, key)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "agw-token: %v\n", err)
		return 1
	}
	if stopped {
		_, _ = fmt.Fprintf(stdout, "Stopped the proxy on %s.\n", listen)
	}
	return 0
}

// proxyKey prints the local key, creating it on first use. It needs no
// provider settings, only the state directory.
func proxyKey(ctx context.Context, args []string, stdout, stderr io.Writer, src config.Sources) int {
	if len(args) > 0 {
		_, _ = fmt.Fprintf(stderr, "agw-token: proxy key takes no arguments, got %q\n", args[0])
		return 2
	}
	dirs, err := config.ResolveDirs(getenv(src))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "agw-token: %v\n", err)
		return 1
	}
	key, err := proxy.LoadOrCreateKey(ctx, dirs.State)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "agw-token: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, key)
	return 0
}
