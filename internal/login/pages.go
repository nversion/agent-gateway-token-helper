package login

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	landingPrefix = "/.agw/start/"

	// ContinueSuffix added to the landing page's URL gives the address that
	// continues to the provider. Tests that play the browser use it.
	ContinueSuffix = "/go"

	// landingDelay is how long the landing page waits before it continues
	// by itself.
	landingDelay = 5 * time.Second
)

// Landing describes a sign-in on the local page the browser opens first.
type Landing struct {
	Started        Started // who started the sign-in
	Caller         string  // display name, "" if unknown
	CallerDetected bool    // false: the name is a marker from the configuration
	Gateway        string  // host, "" if none
	Provider       string  // label, "" if none
}

// Started is who started a sign-in.
type Started int

const (
	StartedAutomatic Started = iota // a harness needed a token
	StartedLogin                    // "agw-token login"
	StartedTray                     // the tray's "Sign in"
)

// landingPage returns the landing page. continuePath is where it goes next,
// authURL what that leads to.
func landingPage(l *Landing, continuePath, authURL string, opened time.Time, timeout time.Duration) string {
	const reason = " agw-token opened this window so you can sign in."
	var text, application string
	switch l.Started {
	case StartedLogin:
		text = "You ran agw-token login." + reason
	case StartedTray:
		text = "You chose Sign in from the agw-token tray menu." + reason
	default:
		who := "An application on this computer"
		if l.Caller != "" {
			who = "<strong>" + html.EscapeString(l.Caller) + "</strong>"
			application = who
			if l.CallerDetected {
				application += ` <span class="muted">(detected)</span>`
			}
		}
		text = who + " needs a new token for your organization's agent gateway." + reason
	}

	provider := l.Provider
	if u, err := url.Parse(authURL); err == nil && u.Host != "" {
		if provider != "" {
			provider += " · "
		}
		provider += u.Host
	}

	seconds := int(landingDelay.Seconds())
	next := html.EscapeString(continuePath)
	return page("Sign in",
		fmt.Sprintf(`<meta http-equiv="refresh" content="%d;url=%s">`, seconds, next)+countdownCSS(seconds),
		"<h1>Sign in to keep using your AI tools</h1>\n<p>"+text+"</p>\n"+
			rows(
				row{"Application", application},
				row{"Gateway", html.EscapeString(l.Gateway)},
				row{"Sign in with", html.EscapeString(provider)},
				row{"Opened", opened.Format("15:04")},
			)+
			fmt.Sprintf(`<p class="go"><a class="button" href="%s">Continue to sign in</a>
<span class="small">Continues automatically in %s</span></p>
<p class="small">Did not expect this? Close this tab and nothing is sent. This page is served by agw-token on your own computer and stops working after %s.</p>
`, next, countdown(seconds), describe(timeout)))
}

// countdown returns "5 seconds" counting down to 0 without a script: a column
// with one line per second, behind a window one line high that countdownCSS
// moves down. Screen readers get the first line only.
func countdown(seconds int) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, `<span class="count" role="img" aria-label="%s"><span>`, describe(time.Duration(seconds)*time.Second))
	for n := seconds; n > 0; n-- {
		b.WriteString(describe(time.Duration(n)*time.Second) + "<br>")
	}
	b.WriteString("0 seconds</span></span>")
	return b.String()
}

func countdownCSS(seconds int) string {
	const line = 20 // px
	return fmt.Sprintf(`<style>.count{display:inline-block;height:%[1]dpx;line-height:%[1]dpx;overflow:hidden;vertical-align:bottom;white-space:nowrap}
.count>span{display:block;animation:count %[2]ds steps(%[2]d) forwards}
@keyframes count{to{transform:translateY(-%[3]dpx)}}</style>
`, line, seconds, line*seconds)
}

// sendResult answers the callback with how the login ended.
func sendResult(w http.ResponseWriter, o outcome, gateway string) {
	if o.err != nil {
		sendPage(w, http.StatusBadRequest, failedPage(o.err))
		return
	}
	sendPage(w, http.StatusOK, signedInPage(o.account, gateway))
}

func signedInPage(account, gateway string) string {
	return page("Signed in", "", `<h1>You are signed in</h1>
<p>You can close this tab and return to your application. If it showed a sign-in error while you were here, try the request again.</p>
`+rows(
		row{"Signed in as", html.EscapeString(account)},
		row{"Gateway", html.EscapeString(gateway)},
	))
}

func failedPage(err error) string {
	return page("Sign-in failed", "", `<h1>Sign-in failed</h1>
<p>You are not signed in, and your AI tools cannot reach the agent gateway until you are.</p>
<div class="error"><strong>What went wrong</strong><code>`+html.EscapeString(err.Error())+`</code></div>
<p>To try again, choose Sign in from the agw-token tray icon, or run agw-token login in a terminal.</p>
`)
}

// row is one line of a page's table. value is HTML.
type row struct{ label, value string }

// rows returns the table, without the rows that have no value.
func rows(all ...row) string {
	var b strings.Builder
	for _, r := range all {
		if r.value != "" {
			_, _ = fmt.Fprintf(&b, "<dt>%s</dt><dd>%s</dd>\n", r.label, r.value)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "<dl>\n" + b.String() + "</dl>\n"
}

// describe writes a duration for people: "5 minutes" rather than "5m0s".
func describe(d time.Duration) string {
	n, unit := int64(d/time.Second), "second"
	switch {
	case d < time.Second || d%time.Second != 0:
		return d.String()
	case d%time.Minute == 0:
		n, unit = int64(d/time.Minute), "minute"
	}
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}

// page puts body, which is HTML, in the frame all pages share. The colours
// are those of docs/index.html.
func page(title, head, body string) string {
	return `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
` + head + `<title>agw-token: ` + html.EscapeString(title) + `</title>
<style>` + css + `</style></head>
<body><main>
<div class="top"><p class="brand">agw-token</p>
<label class="theme small"><input type="checkbox" id="theme" aria-label="Switch between light and dark mode"><span class="dark">Dark mode</span><span class="light">Light mode</span></label></div>
` + body + `</main></body></html>
`
}

const (
	lightColors = `{color-scheme:light;--bg:#f6f7f9;--panel:#fff;--text:#1d2026;--muted:#5d6470;--border:#d9dde3;--accent:#2457c5;--accent-text:#fff;--err-bg:#fdecec;--err-border:#e39a9a;--to-dark:inline;--to-light:none}`
	darkColors  = `{color-scheme:dark;--bg:#15171b;--panel:#1e2126;--text:#e7e9ee;--muted:#9aa2ad;--border:#343941;--accent:#6f9cf0;--accent-text:#0f1420;--err-bg:#3d1f1f;--err-border:#7a3a3a;--to-dark:none;--to-light:inline}`
)

// The button in the corner is a hidden checkbox that switches to the theme the
// system does not use, and its label names the theme it switches to.
// It is plain CSS, so the choice lasts for one page. The rules that use :has
// stand alone because a browser without it drops them; it then follows the
// system and hides the switch.
const css = `
:root` + lightColors + `
@media(prefers-color-scheme:dark){:root` + darkColors + `}
@media(prefers-color-scheme:light){:root:has(#theme:checked)` + darkColors + `}
@media(prefers-color-scheme:dark){:root:has(#theme:checked)` + lightColors + `}
@supports not selector(:has(a)){.theme{display:none}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--text);font:15px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
main{max-width:32rem;margin:0 auto;padding:4rem 0;width:calc(100% - 2rem)}
h1{margin:0;font-size:28px;line-height:1.2;font-weight:650}
p,dl,.error{margin:18px 0 0}
strong{font-weight:650}
.top{display:flex;justify-content:space-between;align-items:center;margin:0 0 18px}
.theme{position:relative;padding:4px 12px;border:1px solid var(--border);border-radius:999px;background:var(--panel);cursor:pointer}
.theme:focus-within{outline:2px solid var(--accent);outline-offset:2px}
.theme input{position:absolute;opacity:0;pointer-events:none}
.dark{display:var(--to-dark)}
.light{display:var(--to-light)}
.brand{margin:0;font-size:13px;font-weight:600;color:var(--muted)}
.muted,.small,dt{color:var(--muted)}
.small{font-size:13px}
dl{display:grid;grid-template-columns:minmax(6rem,9rem) minmax(0,1fr);row-gap:6px;padding:14px 16px;background:var(--panel);border:1px solid var(--border);border-radius:8px;font-size:14px}
dd{margin:0;overflow-wrap:anywhere}
.error{padding:14px 16px;background:var(--err-bg);border:1px solid var(--err-border);border-radius:8px;font-size:14px}
code{display:block;margin-top:4px;font:13px/1.5 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;white-space:pre-wrap;overflow-wrap:anywhere}
.go{display:flex;flex-wrap:wrap;align-items:center;gap:16px}
.button{display:inline-flex;align-items:center;min-height:44px;padding:0 20px;background:var(--accent);color:var(--accent-text);border-radius:8px;font-weight:600;text-decoration:none}
`

// setHeaders sets what every answer of the local server has in common.
func setHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
}

func sendPage(w http.ResponseWriter, status int, content string) {
	setHeaders(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(content))
}
