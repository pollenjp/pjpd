package exttest

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// The hosts that the stand-in answers for. Everything else is a host that nothing should ever ask.
const (
	siteHost   = "github.com"
	rawHost    = "raw.githubusercontent.com"
	assetsHost = "github.githubassets.com"
)

// siteCSP is the policy of GitHub's file pages, without the hosts that do not matter here (seen in December 2026).
const siteCSP = "default-src 'none'; base-uri 'self'; child-src github.githubassets.com; " +
	"connect-src 'self' raw.githubusercontent.com api.github.com github.githubassets.com; font-src github.githubassets.com; " +
	"form-action 'self' github.com gist.github.com; frame-ancestors 'none'; " +
	"frame-src viewscreen.githubusercontent.com notebooks.githubusercontent.com; img-src 'self' data: blob: github.githubassets.com; " +
	"manifest-src 'self'; media-src github.com; script-src github.githubassets.com; style-src 'unsafe-inline' github.githubassets.com; " +
	"upgrade-insecure-requests; worker-src github.githubassets.com"

// pageScript moves between pages the way GitHub does: softNav() shows another page in the same document and pushes its
// address (as the file tree does), turboNav() also puts a new <body> in place of the old one (as links between tabs do).
const pageScript = `
async function show(path, swapBody) {
  const doc = new DOMParser().parseFromString(await (await fetch(path)).text(), 'text/html');
  if (swapBody) document.body.replaceWith(document.adoptNode(doc.body));
  else document.querySelector('main').replaceWith(document.adoptNode(doc.querySelector('main')));
  document.title = doc.title;
}
window.softNav = async (path, slow = 0) => {
  history.pushState({}, '', path);
  await new Promise(r => setTimeout(r, slow));
  await show(path, false);
  history.replaceState({ again: 1 }, '', path);
};
window.turboNav = async path => { await show(path, true); history.pushState({ turbo: 1 }, '', path); };
window.addEventListener('popstate', () => show(location.pathname, false));
window.addEventListener('keydown', e => { window.keysOnPage = (window.keysOnPage || '') + e.key + ','; });
`

// file is what the stand-in has at a path of a repository ("<owner>/<repo>/<ref>/<path>").
type file struct {
	body string
	// status answers for the raw file in place of 200.
	status int
	// hold makes the answer for the raw file wait until it is closed.
	hold chan struct{}
	// html is sent as text/html, as a login page would be.
	html bool
}

// hit is a request that reached the stand-in.
type hit struct {
	Method, Host, Path, Cookie, Origin, Referer string
}

// standIn plays github.com, raw.githubusercontent.com and the host of GitHub's scripts over TLS.
type standIn struct {
	srv *httptest.Server

	mu    sync.Mutex
	files map[string]file
	// commit is the commit that the pages say they show ("" for pages that do not tell).
	commit string
	mode   string
	hits   []hit
	taken  []hit
	// names are the hosts that somebody opened a connection for, also without asking for anything (a preconnect).
	names map[string]bool
}

func newStandIn() *standIn {
	s := &standIn{files: map[string]file{}, names: map[string]bool{}, mode: "auto"}
	s.srv = httptest.NewUnstartedServer(http.HandlerFunc(s.serve))
	s.srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.names[hello.ServerName] = true
		return nil, nil //nolint:nilnil // keep the configuration
	}}
	s.srv.Config.ErrorLog = log.New(io.Discard, "", 0) // browsers drop connections all the time
	s.srv.StartTLS()
	return s
}

// key names the certificate of the stand-in the way --ignore-certificate-errors-spki-list takes it. A browser that is told to
// trust this one keeps the answers in its cache, as it does those of the real GitHub.
func (s *standIn) key() string {
	sum := sha256.Sum256(s.srv.Certificate().RawSubjectPublicKeyInfo)
	return base64.StdEncoding.EncodeToString(sum[:])
}

func (s *standIn) addr() string {
	u, err := url.Parse(s.srv.URL)
	if err != nil {
		return ""
	}
	return net.JoinHostPort(u.Hostname(), u.Port())
}

func (s *standIn) put(path string, f file) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[path] = f
}

func (s *standIn) set(commit, mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.commit, s.mode = commit, mode
}

// take returns the requests since the last take.
func (s *standIn) take() []hit {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.hits
	s.taken = append(s.taken, out...)
	s.hits = nil
	return out
}

// all returns every request so far.
func (s *standIn) all() []hit {
	s.take()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taken
}

// contacted are the hosts that somebody opened a connection for so far, but for those of the browser itself.
func (s *standIn) contacted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for name := range s.names {
		if !ofBrowser(name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (s *standIn) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.hits = append(s.hits, hit{
		Method: r.Method, Host: r.Host, Path: r.URL.EscapedPath(), Cookie: r.Header.Get("Cookie"),
		Origin: r.Header.Get("Origin"), Referer: r.Header.Get("Referer"),
	})
	s.mu.Unlock()

	switch r.Host {
	case siteHost:
		if owner, repo, rest, ok := split(r.URL.EscapedPath(), "raw"); ok {
			w.Header().Set("Cache-Control", "no-cache")
			http.Redirect(w, r, "https://"+rawHost+"/"+owner+"/"+repo+"/"+rest, http.StatusFound) //nolint:gosec // G710: as GitHub does, to a fixed host
			return
		}
		s.servePage(w, r)
	case rawHost:
		s.serveRaw(w, r)
	case assetsHost:
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = fmt.Fprint(w, pageScript)
	default:
		// Any other host lets everyone read it, so that only the extension itself keeps its frame from doing so.
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Header.Get("Sec-Fetch-Dest") == "image" {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"/>`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, "<!doctype html><title>elsewhere</title>")
	}
}

// split takes /<owner>/<repo>/<kind>/<rest> apart.
func split(path, kind string) (owner, repo, rest string, ok bool) {
	parts := strings.SplitN(strings.TrimPrefix(path, "/"), "/", 4)
	if len(parts) != 4 || parts[2] != kind {
		return "", "", "", false
	}
	return parts[0], parts[1], parts[3], true
}

// lookUp finds the file at <owner>/<repo>/<ref>/<path>; any commit id as the ref stands for main.
func (s *standIn) lookUp(owner, repo, rest string) (file, bool) {
	name, err := url.PathUnescape(rest)
	if err != nil {
		return file{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.commit != "" {
		name = strings.Replace(name, s.commit+"/", "main/", 1)
	}
	f, ok := s.files[owner+"/"+repo+"/"+name]
	return f, ok
}

func (s *standIn) serveRaw(w http.ResponseWriter, r *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/", 3)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "max-age=300")
	if len(parts) != 3 {
		http.Error(w, "404: Not Found", http.StatusNotFound)
		return
	}
	f, ok := s.lookUp(parts[0], parts[1], parts[2])
	if !ok {
		http.Error(w, "404: Not Found", http.StatusNotFound)
		return
	}
	if f.hold != nil {
		select {
		case <-f.hold:
		case <-r.Context().Done():
			return
		}
	}
	if f.html {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
	}
	_, _ = fmt.Fprint(w, f.body)
}

func (s *standIn) servePage(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	commit, mode := s.commit, s.mode
	s.mu.Unlock()

	title, main, data := "elsewhere on GitHub", "", ""
	path := r.URL.EscapedPath()
	owner, repo, rest, isFile := split(path, "blob")
	if isFile {
		if _, ok := s.lookUp(owner, repo, rest); !ok {
			w.WriteHeader(http.StatusNotFound)
			title, main = "Page not found", "This is not the web page you are looking for."
			isFile = false
		}
	}
	if isFile {
		name, _ := url.PathUnescape(rest)
		title = name
		rawLink := "https://" + siteHost + "/" + owner + "/" + repo + "/raw/refs/heads/" + rest
		main = `<div style="display:flex;justify-content:flex-end;height:46px;margin-top:240px"><a data-testid="raw-button" href="` + html.EscapeString(rawLink) + `">Raw</a></div>` +
			`<pre style="height:3000px">` + html.EscapeString(name) + `</pre>`
		if ref, file, ok := strings.Cut(name, "/"); ok && commit != "" {
			payload := map[string]any{"payload": map[string]any{
				"codeViewBlobRoute":   map[string]any{"csv": nil},
				"codeViewLayoutRoute": map[string]any{"path": file, "refInfo": map[string]any{"name": ref, "currentOid": commit}},
			}}
			raw, err := json.Marshal(payload)
			if err == nil {
				data = `<script type="application/json" data-target="react-app.embeddedData">` + string(raw) + `</script>`
			}
		}
	}
	http.SetCookie(w, &http.Cookie{Name: "user_session", Value: "fake-session", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", siteCSP)
	w.Header().Set("X-Frame-Options", "deny")
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="en" data-color-mode="%s"><head><title>%s</title><script src="https://%s/app.js"></script></head>`+
		`<body style="margin:0"><header style="height:64px">GitHub</header>%s<main>%s</main></body></html>`,
		html.EscapeString(mode), html.EscapeString(title), assetsHost, data, main)
}
