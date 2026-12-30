package proxy

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/nversion/agent-gateway-token-helper/internal/caller"
)

// HarnessPrefix starts the path of a base URL that names its harness:
// HarnessPrefix, then one percent-encoded segment with a harness id or free
// text. The proxy removes both before it forwards a request.
const HarnessPrefix = "/.agw/harness/"

// takeMarker removes the harness marker from u's path and returns it, or ""
// if there is none.
func takeMarker(u *url.URL) (string, error) {
	rest, ok := strings.CutPrefix(u.EscapedPath(), HarnessPrefix)
	if !ok {
		return "", nil
	}
	marker, rest, _ := strings.Cut(rest, "/")
	marker, err := url.PathUnescape(marker)
	if err != nil {
		return "", err
	}
	rest = "/" + rest
	path, err := url.PathUnescape(rest)
	if err != nil {
		return "", err
	}
	u.Path, u.RawPath = path, rest
	return marker, nil
}

// callerFunc returns the display name of the harness behind a request, and
// whether it was detected rather than configured. It is called only when a
// sign-in opens the browser. The name is a hint: any local program can fake
// it.
type callerFunc func() (name string, detected bool)

func requestCaller(marker string, r *http.Request) callerFunc {
	ua := r.UserAgent()
	return func() (string, bool) {
		if name := caller.Display(marker); name != "" {
			return name, false
		}
		return caller.FromUserAgent(ua), true
	}
}

// describeCaller returns the name for the log, as " (for ...)", or "".
func describeCaller(who callerFunc) string {
	if who == nil {
		return ""
	}
	switch name, detected := who(); {
	case name == "":
		return ""
	case detected:
		return " (for " + name + ", detected)"
	default:
		return " (for " + name + ", from its configuration)"
	}
}
