package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nversion/agent-gateway-token-helper/internal/autostart"
	"github.com/nversion/agent-gateway-token-helper/internal/change"
	"github.com/nversion/agent-gateway-token-helper/internal/config"
	"github.com/nversion/agent-gateway-token-helper/internal/harness"
	"github.com/nversion/agent-gateway-token-helper/internal/proxy"
	"github.com/nversion/agent-gateway-token-helper/internal/tokens"
)

const setupUsage = `Usage: agw-token setup <harness,...|all> [--user|--system] [flags]

Writes the configuration that makes AI harnesses use the gateway, with this
program as their credential helper. Running it again only changes what differs.

Harnesses:
  claude-desktop  --user on Windows, --system on Windows and Linux
  claude-code     --system
  proxy           the entry that starts the local proxy at login
  all             every harness that supports the scope on this system

codex, copilot, gemini-cli and antigravity are not supported yet.

A harness named here that does not support the scope is an error, and nothing
is written. Settings come from flags and agw-token.json; AGW_* variables are
ignored, because the harness runs the helper without them.

Exit status: 0 when everything is as wanted, 1 when something failed or, with
--check, differs, and 2 when the command line or configuration is wrong.

Flags:
`

// setupOnly are the flags that are not settings of agw-token itself.
var setupOnly = []string{"user", "system", "dry-run", "check", "remove", "ttl", "timeout"}

// proxyOnly are the settings the credential helper has no use for.
var proxyOnly = []string{"gateway", "proxy-listen", "proxy-login-wait", "proxy-login-cooldown"}

type setupRun struct {
	src                   config.Sources
	stdout, stderr        io.Writer
	system                bool
	dryRun, check, remove bool
}

// setup writes, checks or removes harness configuration.
func setup(ctx context.Context, args []string, stdout, stderr io.Writer, src config.Sources) int {
	errorf := func(code int, format string, args ...any) int {
		_, _ = fmt.Fprintf(stderr, "agw-token: "+format+"\n", args...)
		return code
	}
	r := setupRun{stdout: stdout, stderr: stderr}
	fl := flag.NewFlagSet("agw-token setup", flag.ContinueOnError)
	fl.SetOutput(stderr)
	fl.Usage = func() {
		_, _ = fmt.Fprint(stderr, setupUsage)
		fl.PrintDefaults()
	}
	user := fl.Bool("user", false, "configure the current user (the default)")
	fl.BoolVar(&r.system, "system", false, "configure every user of this machine; needs administrator rights")
	fl.BoolVar(&r.dryRun, "dry-run", false, "show what would be written or removed, and change nothing")
	fl.BoolVar(&r.check, "check", false, "exit with status 1 if anything differs, and change nothing")
	fl.BoolVar(&r.remove, "remove", false, "remove what setup wrote")
	ttl := fl.Int("ttl", 240, "seconds a harness reuses a token; must be below min-valid")
	timeout := fl.Int("timeout", 300, "seconds a harness waits for the helper, including a browser sign-in")
	fl.String("profile", "", "profile in agw-token.json (default \"default\")")
	for _, k := range config.Keys {
		// Harnesses need the raw token.
		if k != "output" {
			addConfigFlag(fl, k, src)
		}
	}

	// The harness list may come before, between or after the flags.
	var lists []string
	for {
		if err := fl.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if fl.NArg() == 0 {
			break
		}
		lists = append(lists, fl.Arg(0))
		args = fl.Args()[1:]
	}
	switch {
	case len(lists) == 0:
		return errorf(2, `name the harnesses to set up, such as "agw-token setup claude-code --system"; see agw-token setup -h`)
	case len(lists) > 1:
		return errorf(2, "unexpected argument %q; separate harnesses with commas", lists[1])
	case *user && r.system:
		return errorf(2, "--user and --system exclude each other")
	case r.check && (r.dryRun || r.remove):
		return errorf(2, "--check cannot be combined with --dry-run or --remove")
	case *ttl < 1:
		return errorf(2, "--ttl must be at least 1 second")
	case *timeout < 1 || *timeout > 600:
		return errorf(2, "--timeout must be between 1 and 600 seconds")
	}
	harnesses, all, err := harness.Parse(lists[0])
	if err != nil {
		return errorf(2, "%v", err)
	}

	src.Flags = map[string]string{}
	fl.Visit(func(f *flag.Flag) {
		if !slices.Contains(setupOnly, f.Name) {
			src.Flags[f.Name] = f.Value.String()
		}
	})
	ignored := envSettings(src)
	src = withoutEnv(src)
	src.SkipUserConfig = r.system
	r.src = src

	// Everything is checked before anything is written.
	skipped := map[string]error{}
	for _, h := range harnesses {
		err := h.Unsupported(r.system)
		if err == nil && !r.remove && h.Conflict != nil {
			err = h.Conflict(r.system)
		}
		if err == nil {
			continue
		}
		if !all {
			return errorf(2, "%s: %v", h.Name, err)
		}
		skipped[h.Name] = err
	}
	if !r.dryRun && !r.check {
		if err := checkRights(r.system); err != nil {
			return errorf(2, "%v", err)
		}
	}
	opts := harness.Options{System: r.system}
	var cfg *config.Config
	if !r.remove {
		if cfg, err = config.Load(src); err != nil {
			return errorf(2, "%v", err)
		}
		if opts, err = setupOptions(src, cfg, r.system, *ttl, *timeout); err != nil {
			return errorf(2, "%v", err)
		}
		if len(ignored) > 0 {
			_, _ = fmt.Fprintf(stderr, "agw-token: ignoring %s; pass flags or use agw-token.json instead\n", strings.Join(ignored, ", "))
		}
	}
	plans := map[string]change.Change{}
	for _, h := range harnesses {
		if skipped[h.Name] != nil {
			continue
		}
		if plans[h.Name], err = h.Plan(opts); err != nil {
			return errorf(2, "%s: %v", h.Name, err)
		}
	}

	code := 0
	for _, h := range harnesses {
		if err := skipped[h.Name]; err != nil {
			_, _ = fmt.Fprintf(stdout, "%s: skipped: %v\n", h.Name, err)
			continue
		}
		result, ok, err := r.run(ctx, h, plans[h.Name], cfg)
		if err != nil {
			if errors.Is(err, fs.ErrPermission) && !r.system {
				err = fmt.Errorf("%w (this may need administrator rights)", err)
			}
			_, _ = fmt.Fprintf(stderr, "agw-token: %s: %v\n", h.Name, err)
			code = 1
			continue
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", h.Name, result)
		if !ok {
			code = 1
		}
	}
	return code
}

// run handles one harness. It returns the line to print, and false if
// --check found a difference.
func (r *setupRun) run(ctx context.Context, h harness.Harness, c change.Change, cfg *config.Config) (string, bool, error) {
	// The current user's proxy is also started and stopped.
	userProxy := h.Name == "proxy" && !r.system
	if r.remove {
		found, err := c.Installed()
		switch {
		case err != nil:
			return "", false, err
		case !found:
			return "ok, nothing to remove", true, nil
		case r.dryRun:
			return "would remove " + c.Target(), true, nil
		case userProxy:
			err = quietly(func(stderr io.Writer) int {
				return proxyUninstall(ctx, io.Discard, stderr, r.src)
			})
		default:
			err = c.Remove()
		}
		return "removed " + c.Target(), true, err
	}

	diff, err := c.Diff()
	if err != nil {
		return "", false, err
	}
	if diff == "" && userProxy && !r.check && !r.dryRun && oldProxyRunning(ctx, cfg) {
		diff = "an older version is running"
	}
	switch {
	case diff == "":
		return "ok", true, nil
	case r.check:
		return "differs: " + diff, false, nil
	case r.dryRun:
		return "would write " + c.Target() + "\n" + indent(c.Preview()), true, nil
	case userProxy:
		err = quietly(func(stderr io.Writer) int {
			return proxyInstall(ctx, &tokens.Manager{Config: cfg}, r.src, io.Discard, stderr)
		})
	default:
		err = c.Apply()
	}
	return "updated " + c.Target(), true, err
}

// quietly runs a command and turns what it writes to stderr into an error if
// it fails.
func quietly(f func(stderr io.Writer) int) error {
	var b strings.Builder
	if f(&b) == 0 {
		return nil
	}
	return errors.New(strings.TrimPrefix(strings.TrimSpace(b.String()), "agw-token: "))
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n  ")
}

// oldProxyRunning reports whether the proxy that is running is another
// version than this program, as after an upgrade. One the user quit stays so.
func oldProxyRunning(ctx context.Context, cfg *config.Config) bool {
	key, err := proxy.LoadOrCreateKey(ctx, cfg.Dirs.State)
	if err != nil {
		return false
	}
	running, s := runningProxy(cfg.ProxyListen, key)
	return running && s.Version != buildVersion()
}

// setupOptions checks the configuration and turns it into what the harness
// files need.
func setupOptions(src config.Sources, cfg *config.Config, system bool, ttl, timeout int) (harness.Options, error) {
	o := harness.Options{System: system, Gateway: cfg.Gateway, TTL: ttl, Timeout: timeout}
	if cfg.Gateway == "" {
		return o, errors.New("set the gateway with --gateway or in agw-token.json")
	}
	if cfg.Output != "raw" {
		return o, fmt.Errorf("the profile sets output to %q, but harnesses need the raw token", cfg.Output)
	}
	if d := time.Duration(ttl) * time.Second; d >= cfg.MinValid {
		return o, fmt.Errorf("--ttl %d is not below min-valid (%s), so a harness could hold an expired token; lower --ttl or raise min-valid", ttl, cfg.MinValid)
	}
	exe, err := os.Executable()
	if err != nil {
		return o, err
	}
	o.Helper, o.Args = helperCommand(src, cfg, exe)
	o.Proxy = func() (autostart.Entry, error) { return proxyEntry(src, cfg) }
	return o, nil
}

// helperCommand returns the program and arguments that print a token with the
// configuration cfg, which src resolved to.
func helperCommand(src config.Sources, cfg *config.Config, exe string) (string, []string) {
	flags := maps.Clone(src.Flags)
	for _, k := range proxyOnly {
		delete(flags, k)
	}
	// Prefer agw-token-entra to agw-token --provider entra: some harnesses
	// cannot pass arguments. The names mean something else when a profile
	// says so, hence the comparison.
	if p := flags["provider"]; p != "" {
		named := filepath.Join(filepath.Dir(exe), config.AppName+"-"+p+filepath.Ext(exe))
		if _, err := os.Stat(named); err == nil {
			nsrc := src
			nsrc.Flags = maps.Clone(flags)
			delete(nsrc.Flags, "provider")
			nsrc.ExeName, nsrc.DefaultProvider = filepath.Base(named), ""
			if ncfg, err := config.Load(nsrc); err == nil && ncfg.Profile == cfg.Profile && ncfg.Key() == cfg.Key() {
				exe = named
				delete(flags, "provider")
			}
		}
	}
	var args []string
	for _, k := range slices.Sorted(maps.Keys(flags)) {
		if slices.Contains(boolSettings, k) {
			args = append(args, "--"+k+"="+flags[k])
		} else {
			args = append(args, "--"+k, flags[k])
		}
	}
	return exe, args
}
