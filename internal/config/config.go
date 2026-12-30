// Package config merges provider presets, the profile file, AGW_* environment
// variables and command line flags into one Config.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// AppName names the per-user directories and the keychain service.
const AppName = "agw-token"

// FileName is the config file, read from the executable's directory and the
// user config directory.
const FileName = AppName + ".json"

// Keys lists every setting, in the spelling used for flags and profiles. The
// environment variable for a key is AGW_ plus the key upper-cased with dashes
// replaced by underscores.
var Keys = []string{
	"provider",
	"issuer",
	"tenant",
	"client-id",
	"client-secret",
	"scopes",
	"extra-auth-params",
	"no-account-picker",
	"min-valid",
	"redirect-host",
	"redirect-port",
	"callback-path",
	"no-browser",
	"login-timeout",
	"store",
	"output",
	"harness",
	"gateway",
	"proxy-listen",
	"proxy-login-wait",
	"proxy-login-cooldown",
}

// portSearchRange is how many ports a "<port>+" redirect port tries, the
// same range gcloud uses.
const portSearchRange = 100

// Config is the fully resolved configuration.
type Config struct {
	Profile      string
	Provider     string
	Issuer       string
	Tenant       string
	ClientID     string
	ClientSecret string
	Scopes       []string
	AuthParams   map[string]string
	MinValid     time.Duration
	RedirectHost string
	RedirectPort int
	// PortSearch is the number of consecutive ports from RedirectPort to try;
	// 1 means only RedirectPort.
	PortSearch   int
	CallbackPath string
	NoBrowser    bool
	LoginTimeout time.Duration
	Store        string
	Output       string
	// Harness names the program that runs this one, for the sign-in page: a
	// known id or free text, unchecked. It is only a label.
	Harness string
	// Gateway is the base URL "agw-token proxy" forwards to; empty if unset.
	Gateway string
	// ProxyListen is the loopback host:port the proxy listens on.
	ProxyListen string
	// ProxyLoginWait is how long a proxied request waits for a sign-in.
	ProxyLoginWait time.Duration
	// ProxyLoginCooldown is the minimum time between automatic browser
	// pop-ups after a failed sign-in.
	ProxyLoginCooldown time.Duration
	Dirs               Dirs
	// ConfigFiles lists the config files that were read, highest precedence
	// first.
	ConfigFiles []string
}

// Dirs are the per-user directories the helper uses.
type Dirs struct {
	// Config holds agw-token.json.
	Config string
	// Cache holds discovery documents.
	Cache string
	// State holds the file token store and lock files.
	State string
}

// Default returns a setting's built-in default, before presets.
func Default(key string) string {
	return defaults[key]
}

// EnvName returns the environment variable for a setting key.
func EnvName(key string) string {
	return "AGW_" + strings.ToUpper(strings.ReplaceAll(key, "-", "_"))
}

// Sources are the inputs Load merges.
type Sources struct {
	// Flags holds only the flags that were set on the command line, so an
	// explicit empty value still overrides lower layers.
	Flags  map[string]string
	Getenv func(string) string
	// DefaultProvider is the provider compiled into the binary, used when
	// nothing else picks one.
	DefaultProvider string
	// ExeName is the executable's file name; agw-token-<name> selects the
	// profile or provider <name>.
	ExeName string
	// ExeDir is the executable's directory, searched for agw-token.json
	// before the user config directory. Empty skips it.
	ExeDir string
	// SkipUserConfig leaves out agw-token.json in the user config directory,
	// for machine-wide settings that must not depend on who writes them.
	SkipUserConfig bool
}

// sources is the merged view of flags, environment and profiles that Load
// and Lookup share.
type sources struct {
	dirs         Dirs
	read         []string
	profile      string
	nameProvider string
	// lookup returns the highest-precedence value for key. A profile may
	// give extra-auth-params as a JSON object, which is returned as obj.
	lookup func(key string) (v string, obj map[string]string, ok bool)
}

func resolve(src Sources) (*sources, error) {
	getenv := src.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	if p := src.DefaultProvider; p != "" && Presets[p] == nil {
		return nil, fmt.Errorf("unknown build-time default provider %q (known: %s)", p, knownProviders())
	}

	dirs, err := ResolveDirs(getenv)
	// An installer may run without a home directory; then there is no user
	// config to skip either.
	if err != nil && !src.SkipUserConfig {
		return nil, err
	}

	var paths []string
	if src.ExeDir != "" && (src.ExeDir != dirs.Config || src.SkipUserConfig) {
		paths = append(paths, filepath.Join(src.ExeDir, FileName))
	}
	if !src.SkipUserConfig {
		paths = append(paths, filepath.Join(dirs.Config, FileName))
	}
	var files []*fileConfig
	var read []string
	for _, p := range paths {
		fc, err := readConfigFile(p)
		if err != nil {
			return nil, err
		}
		if fc != nil {
			files = append(files, fc)
			read = append(read, p)
		}
	}
	hasProfile := func(name string) bool {
		return slices.ContainsFunc(files, func(fc *fileConfig) bool {
			_, ok := fc.Profiles[name]
			return ok
		})
	}

	profile, explicit := src.Flags["profile"], true
	if profile == "" {
		profile = getenv("AGW_PROFILE")
	}
	// The executable name stands in for --profile or --provider, for
	// harnesses that cannot pass arguments.
	nameProvider := ""
	if profile == "" {
		for _, n := range exeNames(src.ExeName) {
			if hasProfile(n) {
				profile = n
				break
			}
			if Presets[n] != nil {
				nameProvider = n
				break
			}
		}
	}
	if profile == "" {
		profile, explicit = "default", false
	}
	if explicit && !hasProfile(profile) {
		if len(read) == 0 {
			return nil, fmt.Errorf("profile %q not found: %s does not exist", profile, strings.Join(paths, " or "))
		}
		return nil, fmt.Errorf("profile %q not found in %s", profile, strings.Join(read, " or "))
	}
	var profileValues []profileValues
	for i, fc := range files {
		v, err := fc.profile(read[i], profile)
		if err != nil {
			return nil, err
		}
		profileValues = append(profileValues, v)
	}

	// lookup returns the highest-precedence value for key. A profile may give
	// extra-auth-params as a JSON object, which is returned as obj.
	lookup := func(key string) (v string, obj map[string]string, ok bool) {
		if v, ok := src.Flags[key]; ok {
			return v, nil, true
		}
		if v := getenv(EnvName(key)); v != "" {
			return v, nil, true
		}
		for _, pv := range profileValues {
			if v, ok := pv.values[key]; ok {
				return v, nil, true
			}
			if key == "extra-auth-params" && pv.authParams != nil {
				return "", pv.authParams, true
			}
		}
		return "", nil, false
	}

	return &sources{dirs: dirs, read: read, profile: profile, nameProvider: nameProvider, lookup: lookup}, nil
}

// Lookup returns the value of one setting from flags, environment or
// profiles, without presets or defaults and without checking the rest of
// the configuration. "agw-token proxy --tray" uses it to stay quiet for
// users who never configured a gateway.
func Lookup(src Sources, key string) (string, error) {
	r, err := resolve(src)
	if err != nil {
		return "", err
	}
	v, _, _ := r.lookup(key)
	return v, nil
}

// Load resolves the configuration with precedence flag > env > profile (next
// to the executable, then in the config directory) > executable name >
// build-time default provider > preset > default.
func Load(src Sources) (*Config, error) {
	r, err := resolve(src)
	if err != nil {
		return nil, err
	}
	lookup, profile, nameProvider, dirs, read := r.lookup, r.profile, r.nameProvider, r.dirs, r.read
	provider, _, ok := lookup("provider")
	if !ok || provider == "" {
		switch {
		case nameProvider != "":
			provider = nameProvider
		case src.DefaultProvider != "":
			provider = src.DefaultProvider
		default:
			provider = defaults["provider"]
		}
	}
	preset, ok := Presets[provider]
	if !ok {
		return nil, fmt.Errorf("unknown provider %q (known: %s)", provider, knownProviders())
	}

	values := make(map[string]string, len(Keys))
	for _, k := range Keys {
		if v, _, ok := lookup(k); ok {
			values[k] = v
		} else if v, ok := preset[k]; ok {
			values[k] = v
		} else {
			values[k] = defaults[k]
		}
	}
	values["provider"] = provider

	// Extra auth params add to the preset's instead of replacing them, so
	// e.g. hd=example.com keeps Google's access_type.
	params := map[string]string{}
	if err := addParams(params, preset["extra-auth-params"]); err != nil {
		return nil, err
	}
	if v, obj, ok := lookup("extra-auth-params"); ok {
		if obj != nil {
			for _, k := range slices.Sorted(maps.Keys(obj)) {
				if err := setParam(params, k, obj[k]); err != nil {
					return nil, err
				}
			}
		} else if err := addParams(params, v); err != nil {
			return nil, err
		}
	}

	c, err := parse(values, params)
	if err != nil {
		return nil, err
	}
	c.Profile = profile
	c.Dirs = dirs
	c.ConfigFiles = read
	return c, nil
}

func knownProviders() string {
	return strings.Join(slices.Sorted(maps.Keys(Presets)), ", ")
}

// exeNames returns the profile or provider names an executable called
// agw-token-<name> may stand for: <name> itself, then its first dash-separated
// part, so the release build agw-token-google-darwin-arm64 means google.
func exeNames(exe string) []string {
	if ext := filepath.Ext(exe); strings.EqualFold(ext, ".exe") {
		exe = strings.TrimSuffix(exe, ext)
	}
	name, ok := strings.CutPrefix(strings.ToLower(exe), AppName+"-")
	if !ok || name == "" {
		return nil
	}
	names := []string{name}
	if first, _, ok := strings.Cut(name, "-"); ok && first != "" {
		names = append(names, first)
	}
	return names
}

func parse(v map[string]string, params map[string]string) (*Config, error) {
	c := &Config{
		Provider:     v["provider"],
		Tenant:       v["tenant"],
		ClientID:     v["client-id"],
		ClientSecret: v["client-secret"],
		Scopes:       splitList(v["scopes"]),
		RedirectHost: v["redirect-host"],
		CallbackPath: v["callback-path"],
		Store:        v["store"],
		Output:       v["output"],
		Harness:      v["harness"],
	}

	c.Issuer = strings.TrimRight(v["issuer"], "/")
	if strings.Contains(c.Issuer, "{tenant}") {
		if c.Tenant == "" {
			return nil, errors.New("issuer " + c.Issuer + " needs --tenant")
		}
		c.Issuer = strings.ReplaceAll(c.Issuer, "{tenant}", url.PathEscape(c.Tenant))
	}
	if c.Issuer == "" {
		return nil, errors.New("--issuer is required (or use --provider google|entra)")
	}
	if err := CheckIssuerURL(c.Issuer); err != nil {
		return nil, err
	}
	if c.ClientID == "" {
		return nil, errors.New("--client-id is required")
	}
	if !slices.Contains(c.Scopes, "openid") {
		return nil, errors.New("--scopes must include openid")
	}

	c.AuthParams = params
	noPicker, err := strconv.ParseBool(v["no-account-picker"])
	if err != nil {
		return nil, fmt.Errorf("invalid no-account-picker %q: %w", v["no-account-picker"], err)
	}
	if noPicker {
		dropSelectAccount(params)
	}

	if c.MinValid, err = parseDuration("min-valid", v["min-valid"]); err != nil {
		return nil, err
	}
	if c.LoginTimeout, err = parseDuration("login-timeout", v["login-timeout"]); err != nil {
		return nil, err
	}
	if c.NoBrowser, err = strconv.ParseBool(v["no-browser"]); err != nil {
		return nil, fmt.Errorf("invalid no-browser %q: %w", v["no-browser"], err)
	}

	port, search := v["redirect-port"], 1
	if p, ok := strings.CutSuffix(port, "+"); ok {
		port, search = p, portSearchRange
	}
	if c.RedirectPort, err = strconv.Atoi(port); err != nil || c.RedirectPort < 0 || c.RedirectPort > 65535 {
		return nil, fmt.Errorf("invalid redirect-port %q: want 0-65535, optionally followed by + to try the next ports", v["redirect-port"])
	}
	if c.RedirectPort == 0 {
		search = 1
	}
	c.PortSearch = search

	switch c.RedirectHost {
	case "localhost", "127.0.0.1", "[::1]":
	default:
		return nil, fmt.Errorf("invalid redirect-host %q: want localhost, 127.0.0.1 or [::1]", c.RedirectHost)
	}
	if err := checkCallbackPath(c.CallbackPath); err != nil {
		return nil, err
	}
	switch c.Store {
	case "auto", "file":
	default:
		return nil, fmt.Errorf("invalid store %q: want auto or file", c.Store)
	}
	switch c.Output {
	case "raw", "json", "headers", "decoded":
	default:
		return nil, fmt.Errorf("invalid output %q: want raw, json, headers or decoded", c.Output)
	}

	if c.Gateway = strings.TrimRight(v["gateway"], "/"); c.Gateway != "" {
		if err := checkGatewayURL(c.Gateway); err != nil {
			return nil, err
		}
	}
	if err := checkListen(v["proxy-listen"]); err != nil {
		return nil, err
	}
	c.ProxyListen = v["proxy-listen"]
	if c.ProxyLoginWait, err = parseDuration("proxy-login-wait", v["proxy-login-wait"]); err != nil {
		return nil, err
	}
	if c.ProxyLoginCooldown, err = parseDuration("proxy-login-cooldown", v["proxy-login-cooldown"]); err != nil {
		return nil, err
	}
	return c, nil
}

// checkGatewayURL applies the issuer rule to the gateway: https, or http on
// a loopback host. The proxy joins request paths onto it, so a query or
// fragment would be ambiguous.
func checkGatewayURL(gateway string) error {
	u, err := url.Parse(gateway)
	if err != nil {
		return fmt.Errorf("invalid gateway %q: %w", gateway, err)
	}
	ok := (u.Scheme == "https" && u.Host != "") || (u.Scheme == "http" && isLoopback(u.Hostname()))
	if !ok {
		return fmt.Errorf("invalid gateway %q: must be an https URL (http is only allowed for loopback hosts)", gateway)
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("invalid gateway %q: want a base URL without credentials, query or fragment", gateway)
	}
	return nil
}

// checkListen accepts host:port with a loopback host (localhost or a loopback
// IP) and a port from 1 to 65535. Port 0 is refused: harness configs need a
// stable URL.
func checkListen(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err == nil {
		n, perr := strconv.Atoi(port)
		if perr != nil || n < 1 || n > 65535 {
			err = errors.New("bad port")
		}
	}
	if err != nil || !isLoopback(host) {
		return fmt.Errorf("invalid proxy-listen %q: want a loopback host:port such as 127.0.0.1:18484", addr)
	}
	return nil
}

// checkCallbackPath accepts an absolute URL path that the browser sends back
// unchanged: nothing needing escaping, no percent-encoding, no query or
// fragment, and no dot segments (browsers resolve those away). Empty means no
// path.
func checkCallbackPath(p string) error {
	if p == "" {
		return nil
	}
	u, err := url.Parse(p)
	ok := err == nil && strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") &&
		u.Path == p && u.EscapedPath() == p && u.RawQuery == "" && u.Fragment == "" && !u.ForceQuery
	if ok {
		for seg := range strings.SplitSeq(p, "/") {
			if seg == "." || seg == ".." {
				ok = false
			}
		}
	}
	if !ok {
		return fmt.Errorf("invalid callback-path %q: want a plain URL path such as /callback", p)
	}
	return nil
}

// CheckIssuerURL requires https, except for loopback hosts so a local test
// provider can be used without custom CA roots.
func CheckIssuerURL(issuer string) error { return CheckURL("issuer", issuer) }

// CheckURL is the same check for a setting called name.
func CheckURL(name, value string) error {
	u, err := url.Parse(value)
	if err != nil {
		return fmt.Errorf("invalid %s %q: %w", name, value, err)
	}
	switch {
	case u.Scheme == "https" && u.Host != "":
		return nil
	case u.Scheme == "http" && isLoopback(u.Hostname()):
		return nil
	default:
		return fmt.Errorf("invalid %s %q: must be an https URL (http is only allowed for loopback hosts)", name, value)
	}
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Key identifies the token cache entry for this configuration. Anything that
// changes which token the provider would issue is part of it, so a config
// change never returns a stale token.
func (c *Config) Key() string {
	// url.Values escapes keys and values, so a value containing "&" or "="
	// can't collide with a different set of params. Encode sorts by key.
	params := url.Values{}
	for k, v := range c.AuthParams {
		if k == "prompt" {
			// Only changes the login UI, not the token.
			continue
		}
		params.Set(k, v)
	}
	scopes := slices.Sorted(slices.Values(c.Scopes))
	sum := sha256.Sum256([]byte(strings.Join([]string{
		c.Issuer,
		c.ClientID,
		strings.Join(scopes, " "),
		params.Encode(),
	}, "\n")))
	return hex.EncodeToString(sum[:16])
}

// ResolveDirs returns the per-user directories. AGW_HOME puts all of them in
// one directory, which tests use for isolation.
func ResolveDirs(getenv func(string) string) (Dirs, error) {
	if home := getenv("AGW_HOME"); home != "" {
		return Dirs{Config: home, Cache: filepath.Join(home, "cache"), State: home}, nil
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return Dirs{}, fmt.Errorf("locating user config dir: %w", err)
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return Dirs{}, fmt.Errorf("locating user cache dir: %w", err)
	}
	d := Dirs{
		Config: filepath.Join(configDir, AppName),
		Cache:  filepath.Join(cacheDir, AppName),
	}
	d.State = d.Config
	if runtime.GOOS == "windows" {
		// %LOCALAPPDATA% rather than the roaming %APPDATA%: tokens and
		// locks belong to this machine.
		d.State = d.Cache
	}
	return d, nil
}

// fileConfig is the layout of agw-token.json:
//
//	{"profiles": {"default": {"provider": "entra", "tenant": "contoso.com"}}}
type fileConfig struct {
	Profiles map[string]map[string]any `json:"profiles"`
}

// readConfigFile parses a config file, returning nil if it does not exist.
func readConfigFile(path string) (*fileConfig, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var fc fileConfig
	if err := json.Unmarshal(data, &fc); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return &fc, nil
}

// profileValues are one profile's settings.
type profileValues struct {
	// values are the settings in flag syntax.
	values map[string]string
	// authParams is extra-auth-params when given as a JSON object. It is kept
	// as a map because a value may itself contain commas, such as a claims
	// parameter.
	authParams map[string]string
}

// profile returns the named profile's settings, which are empty if the file
// has no such profile. path is only used in errors.
func (fc *fileConfig) profile(path, name string) (profileValues, error) {
	raw := fc.Profiles[name]
	out := profileValues{values: make(map[string]string, len(raw))}
	for k, v := range raw {
		if !slices.Contains(Keys, k) {
			return profileValues{}, fmt.Errorf("%s: profile %q: unknown setting %q", path, name, k)
		}
		var err error
		if obj, ok := v.(map[string]any); ok && k == "extra-auth-params" {
			out.authParams, err = stringMap(obj)
		} else {
			out.values[k], err = profileValue(v)
		}
		if err != nil {
			return profileValues{}, fmt.Errorf("%s: profile %q: %s: %w", path, name, k, err)
		}
	}
	return out, nil
}

func stringMap(obj map[string]any) (map[string]string, error) {
	out := make(map[string]string, len(obj))
	for k, v := range obj {
		s, ok := v.(string)
		if !ok {
			return nil, errors.New("objects may only contain string values")
		}
		out[k] = s
	}
	return out, nil
}

// profileValue converts a JSON value to the flag syntax: arrays become
// comma-separated lists.
func profileValue(v any) (string, error) {
	switch v := v.(type) {
	case string:
		return v, nil
	case bool, float64:
		return fmt.Sprint(v), nil
	case []any:
		parts := make([]string, 0, len(v))
		for _, e := range v {
			s, ok := e.(string)
			if !ok {
				return "", errors.New("arrays may only contain strings")
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, ","), nil
	case map[string]any:
		return "", errors.New("objects are only allowed for extra-auth-params")
	default:
		return "", fmt.Errorf("unsupported value %v", v)
	}
}

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

// managedParams are the authorization request parameters the login sets
// itself. Overriding them would break the flow (a fixed state no longer
// matches the callback) or weaken it (a different PKCE method or nonce).
var managedParams = []string{
	"state", "nonce", "code_challenge", "code_challenge_method",
	"redirect_uri", "client_id", "response_type", "scope",
}

// addParams applies the key=value,key=value list s to params.
func addParams(params map[string]string, s string) error {
	for kv := range strings.SplitSeq(s, ",") {
		kv = strings.TrimSpace(kv)
		if kv == "" {
			continue
		}
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return fmt.Errorf("invalid extra-auth-params entry %q: want key=value", kv)
		}
		if err := setParam(params, k, v); err != nil {
			return err
		}
	}
	return nil
}

// setParam sets one extra authorization parameter. Later calls win; an empty
// value removes the key, which is how a preset parameter is turned off
// (prompt=).
func setParam(params map[string]string, k, v string) error {
	if k == "" {
		return fmt.Errorf("invalid extra-auth-params entry %q: want key=value", "="+v)
	}
	if slices.Contains(managedParams, k) {
		return fmt.Errorf("extra-auth-params cannot set %q: agw-token sets it itself", k)
	}
	if v == "" {
		delete(params, k)
	} else {
		params[k] = v
	}
	return nil
}

func parseDuration(key, s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid %s %q: want a duration like 5m", key, s)
	}
	return d, nil
}

// dropSelectAccount removes select_account from prompt so the provider reuses
// the account the browser is already signed in with instead of showing its
// account picker. Other prompt values, such as Google's consent, stay.
func dropSelectAccount(params map[string]string) {
	prompts := slices.DeleteFunc(strings.Fields(params["prompt"]), func(p string) bool { return p == "select_account" })
	if len(prompts) == 0 {
		delete(params, "prompt")
	} else {
		params["prompt"] = strings.Join(prompts, " ")
	}
}
