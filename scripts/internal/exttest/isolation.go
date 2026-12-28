package exttest

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// hostile tries, from every text of a diagram that ends up on a screen, to reach a *.probe.invalid host or the pages around it.
const hostile = `{
  "editor": { "name": "pJPD" },
  "id": "\"><img src='https://id.probe.invalid/x'>",
  "title": "</title><img src='https://title.probe.invalid/x'><script>fetch('https://title-script.probe.invalid/')</script>",
  "nodes": [
    { "id": "a", "label": "<img src='https://label.probe.invalid/x'>", "sub": "<script>fetch('https://sub.probe.invalid/')</script>", "x": 0, "y": 0,
      "icon": "<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 8 8'><image href='https://icon.probe.invalid/x' width='8' height='8'/></svg>",
      "detailFormat": "html",
      "detail": "<img src='https://detail.probe.invalid/x'><link rel='stylesheet' href='https://detail-css.probe.invalid/x'><iframe src='https://detail-frame.probe.invalid/x'></iframe><script>parent.postMessage('ran', '*'); top.postMessage({ pjpd: 'escape' }, '*'); parent.postMessage({ pjpd: 'view', view: 'diagram' }, '*'); fetch('https://run-fetch.probe.invalid/' + document.body.textContent).catch(() => {}); new Image().src = 'https://run-image.probe.invalid/x'; try { top.location = 'https://run-top.probe.invalid/'; } catch {} setTimeout(() => { location = 'https://run-move.probe.invalid/'; }, 300);</script>" },
    { "id": "b", "label": "b", "x": 300, "y": 0 }
  ],
  "edges": [["a", "b", "<b>bold</b>"]]
}
`

// testIsolation: a diagram can come from anyone who can write to a repository, and opens without being asked.
func (s *suite) testIsolation() error {
	name := `<img src=x onerror=boom()>.pjpd.json`
	s.site.put(repoPath+name, file{body: hostile})
	s.site.take()
	p, err := s.open(blobPage + "%3Cimg%20src=x%20onerror=boom()%3E.pjpd.json")
	if err != nil {
		return err
	}
	defer p.close()
	v, err := p.untilReady()
	if err != nil {
		return err
	}
	s.eq("A file name with markup in it is shown as it is", v.Name, name)
	var marks struct {
		Images int  `json:"images"`
		Shadow int  `json:"shadow"`
		Frames int  `json:"frames"`
		Seen   bool `json:"seen"`
	}
	if err := p.script(`({ images: document.images.length, shadow: preview.root.querySelectorAll('img, script, b').length, frames: 0, seen: false })`, &marks); err != nil {
		return err
	}
	s.eq("Nothing in the diagram or its name becomes an element of GitHub's page or of the window", marks, map[string]any{"images": 0, "shadow": 0, "frames": 0, "seen": false})
	if err := s.evaluate(p.session, 0, `({ images: 0, shadow: 0, frames: window.length, seen: !!document.querySelector('iframe') || [...document.querySelectorAll('*')].some(e => e.shadowRoot) })`, &marks); err != nil {
		return err
	}
	s.eq("The scripts of GitHub's page find neither the window nor the frame", []any{marks.Frames, marks.Seen}, []any{0, false})

	var held map[string]any
	if err := p.frame(`(() => { const can = f => { try { return String(f()); } catch (e) { return e.name; } }; return {
	  origin: self.origin, storage: can(() => localStorage.length), cookies: can(() => document.cookie), page: can(() => parent.document.title), address: can(() => parent.location.href),
	  extension: can(() => typeof chrome === 'undefined' || !chrome.runtime || !chrome.runtime.id), stores: can(() => typeof chrome === 'undefined' || !chrome.storage) }; })()`, &held); err != nil {
		return err
	}
	s.eq("pJPD's frame has no origin, no storage, no cookies, no extension API and no way to GitHub's page", held, map[string]string{
		"origin": "null", "storage": "SecurityError", "cookies": "SecurityError", "page": "SecurityError", "address": "SecurityError", "extension": "true", "stores": "true",
	})
	var out []string
	if err := p.frame(`Promise.all([
	  fetch('https://raw.githubusercontent.com/example/diagrams/main/none.json').then(r => 'raw ' + r.status, () => 'raw blocked'),
	  fetch('https://github.com/example', { mode: 'no-cors' }).then(() => 'github.com reached', () => 'github.com blocked'),
	  fetch('https://frame-fetch.policy.invalid/').then(() => 'elsewhere reached', () => 'elsewhere blocked'),
	  new Promise(r => { const i = new Image(); i.onload = () => r('image reached'); i.onerror = () => r('image blocked'); i.src = 'https://frame-image.policy.invalid/x'; }),
	])`, &out); err != nil {
		return err
	}
	s.eq("The policy of the frame lets pJPD itself reach only the host for public files, never another one", out,
		[]string{"raw 404", "github.com blocked", "elsewhere blocked", "image blocked"})

	// A description with scripts
	if err := p.press(".expand"); err != nil {
		return err
	}
	if err := p.inEditor(); err != nil {
		return err
	}
	if err := p.frame("globalThis.heard = []; addEventListener('message', ev => heard.push(ev.data)); 1", nil); err != nil {
		return err
	}
	if err := p.hold(p.frame, "cv", func() ([2]float64, error) { return p.spot("a") }); err != nil {
		return err
	}
	if err := p.release(); err != nil {
		return err
	}
	open := within(func() bool {
		var there bool
		return p.frame("!!document.getElementById('detailFrame') && !detailScriptsBar.hidden", &there) == nil && there
	})
	time.Sleep(1200 * time.Millisecond)
	var run []any
	if err := p.frame("[detailRun.checkVisibility(), detailScriptsBar.innerText.trim(), heard]", &run); err != nil {
		return err
	}
	s.eq("A description opens without its scripts, and there is no way to allow them", []any{open, run},
		[]any{true, []any{false, "This description has scripts. They do not run here.", []string{}}})

	// Somebody else's messages: a frame inside pJPD's own, with scripts, plays the part of a description that got around that
	if err := p.frame(`(() => { const f = document.createElement('iframe'); f.srcdoc = '<script>parent.postMessage("forged", "*"); top.postMessage({ pjpd: "escape" }, "*"); top.postMessage({ pjpd: "edited", edited: true }, "*"); '
	  + 'parent.postMessage({ pjpd: "view", view: "diagram" }, "*"); try { top.location = "https://run-top.probe.invalid/"; } catch {}</scr' + 'ipt>'; document.body.append(f); })()`, nil); err != nil {
		return err
	}
	sent := within(func() bool {
		var ok bool
		return p.frame("heard.includes('forged')", &ok) == nil && ok
	})
	time.Sleep(300 * time.Millisecond)
	if v, err = p.look(); err != nil {
		return err
	}
	d, err := p.pjpd()
	if err != nil {
		return err
	}
	var url string
	if err := s.evaluate(p.session, 0, "location.href", &url); err != nil {
		return err
	}
	var edited bool
	if err := p.script("preview.edited", &edited); err != nil {
		return err
	}
	s.eq("Messages from a frame inside pJPD's own neither close the full view, nor switch it, nor mark it as edited, and GitHub's page stays",
		[]any{sent, v != nil && v.State == "full", d.View, edited, strings.HasPrefix(url, "https://github.com/")}, []any{true, true, "editor", false, true})
	probes := slices.DeleteFunc(s.site.contacted(), func(host string) bool { return !strings.HasSuffix(host, ".probe.invalid") })
	s.eq("Nothing in the diagram has opened a connection to any host, not even without asking for something", probes, []string{})

	// Who can open the page of the extension
	other, err := s.open("https://elsewhere.example/")
	if err != nil {
		return err
	}
	defer other.close()
	inFrame := func(p *page, file string) (string, error) {
		if err := s.evaluate(p.session, 0, `new Promise(r => { const f = document.createElement('iframe'); f.onload = r; f.src = `+js("chrome-extension://"+s.id+"/"+file)+`; document.body.append(f); setTimeout(r, 1500); }).then(() => 1)`, nil); err != nil {
			return "", err
		}
		// A frame that Chrome refused to load shows an error page of Chrome's.
		var last string
		for _, m := range s.b.Events(p.session) {
			var e struct {
				TargetInfo struct {
					URL string `json:"url"`
				} `json:"targetInfo"`
				Frame struct {
					ParentID string `json:"parentId"`
					URL      string `json:"url"`
				} `json:"frame"`
			}
			if json.Unmarshal(m.Params, &e) == nil && m.Method == "Page.frameNavigated" && e.Frame.ParentID != "" {
				last = e.Frame.URL
			}
		}
		if last == "" && len(p.frames()) > 0 {
			var href string
			if err := p.frame("location.href", &href); err != nil {
				return "", err
			}
			last = href
		}
		return last, nil
	}
	got, err := inFrame(other, "pjpd.html")
	if err != nil {
		return err
	}
	s.eq("Another site cannot show pJPD's page of the extension in a frame", got, "chrome-error://chromewebdata/")
	plain, err := s.open("https://" + siteHost + "/example")
	if err != nil {
		return err
	}
	defer plain.close()
	if got, err = inFrame(plain, "options.html"); err != nil {
		return err
	}
	s.eq("GitHub's own page cannot show the settings in a frame", got, "chrome-error://chromewebdata/")
	return nil
}

// testEdges: what a viewer meets outside the usual way.
func (s *suite) testEdges() error {
	const commit = "0123456789abcdef0123456789abcdef01234567"
	s.site.put(repoPath+"docs/map.pjpd.json", file{body: map3})
	s.site.put(repoPath+"docs/other.pjpd.json", file{body: map3})
	s.site.put(repoPath+"my docs/map#1 50%.pjpd.json", file{body: map3})
	long := strings.Repeat("a-rather-long-name-", 9) + "map.pjpd.json"
	s.site.put(repoPath+long, file{body: map3})
	ready := func(p *page, name string) (*shown, error) {
		return p.until(func(v *shown) bool { return v != nil && v.Ready && v.Name == name })
	}

	// The version that the page shows
	s.site.set(commit, "dark")
	s.site.take()
	p, err := s.open(blobPage + "docs/map.pjpd.json")
	if err != nil {
		return err
	}
	defer p.close()
	if _, err := p.untilReady(); err != nil {
		return err
	}
	d, err := p.pjpd()
	if err != nil {
		return err
	}
	s.eq("A page that was loaded shows the diagram at the commit that the page tells, which no cache can make older",
		s.rawHits(), []string{"/example/diagrams/" + commit + "/docs/map.pjpd.json"})
	s.eq("The diagram follows GitHub's theme", d.Theme, "dark")
	for _, name := range []string{"docs/other.pjpd.json", "docs/map.pjpd.json"} {
		if err := s.evaluate(p.session, 0, "softNav("+js("/example/diagrams/blob/main/"+name)+")", nil); err != nil {
			return err
		}
		if _, err := ready(p, strings.TrimPrefix(name, "docs/")); err != nil {
			return err
		}
	}
	s.eq("After GitHub has moved on, the page no longer tells it, and the branch counts, also back on the first file",
		s.rawHits(), []string{"/example/diagrams/main/docs/other.pjpd.json", "/example/diagrams/main/docs/map.pjpd.json"})
	s.site.set("", "auto")

	// Scrolling
	if err := p.load(blobPage + "docs/map.pjpd.json"); err != nil {
		return err
	}
	v, err := p.untilReady()
	if err != nil {
		return err
	}
	wheel := func(x, y float64) error {
		return p.mouse("mouseWheel", x, y, map[string]any{"deltaX": 0, "deltaY": 400})
	}
	scrolled := func() float64 {
		var y float64
		_ = s.evaluate(p.session, 0, "scrollY", &y)
		return y
	}
	var before, after string
	if err := p.frame("JSON.stringify(view)", &before); err != nil {
		return err
	}
	if err := wheel(float64(v.Box[0]+200), float64(v.Box[1]+150)); err != nil {
		return err
	}
	moved := within(func() bool { return scrolled() > 100 })
	if err := p.frame("JSON.stringify(view)", &after); err != nil {
		return err
	}
	s.eq("The wheel over the small window scrolls GitHub's page and leaves the diagram as it is", []any{moved, before == after}, []any{true, true})
	if err := s.evaluate(p.session, 0, "scrollTo(0, 1500); softNav('/example/diagrams/blob/main/docs/other.pjpd.json')", nil); err != nil {
		return err
	}
	if v, err = ready(p, "other.pjpd.json"); err != nil {
		return err
	}
	s.eq("Where GitHub's file buttons are out of sight, the window starts near the top", v.Box[1], 96)
	if err := p.press(".expand"); err != nil {
		return err
	}
	if err := p.inEditor(); err != nil {
		return err
	}
	y := scrolled()
	for range 12 { // to the end of the guide in the side panel, and past it
		if err := wheel(float64(v.Box[0]+400), 500); err != nil {
			return err
		}
	}
	time.Sleep(300 * time.Millisecond)
	var panel float64
	if err := p.frame("panel.scrollTop", &panel); err != nil {
		return err
	}
	s.eq("In the full view the wheel scrolls pJPD's side panel and never the page behind it", []any{panel > 0, scrolled()}, []any{true, y})

	// From a folder to a file, with GitHub's page slower than the extension
	below := `(() => { const raw = document.querySelector('[data-testid="raw-button"]'); return !!raw && Math.round(preview.dialog.getBoundingClientRect().top - raw.getBoundingClientRect().bottom) === 12; })()`
	for _, show := range []string{"window", "button"} {
		if err := p.script("writeSettings(cleanSettings({ show: "+js(show)+" }))", nil); err != nil {
			return err
		}
		if err := p.load("https://" + siteHost + "/example/diagrams/tree/main/docs"); err != nil {
			return err
		}
		if err := s.evaluate(p.session, 0, "void softNav('/example/diagrams/blob/main/docs/other.pjpd.json', 900)", nil); err != nil {
			return err
		}
		if v, err = p.until(isShown); err != nil {
			return err
		}
		first := v.Box[1]
		s.eq("Where GitHub is slower than the extension, the "+show+" starts near the top and goes below the file buttons once they are there",
			[]any{first, within(func() bool { var ok bool; return p.script(below, &ok) == nil && ok })}, []any{96, true})
	}
	// From far down in one file to the next, which GitHub shows from its top
	if err := s.evaluate(p.session, 0, "scrollTo(0, 1500); void softNav('/example/diagrams/blob/main/docs/map.pjpd.json', 900).then(() => scrollTo(0, 0))", nil); err != nil {
		return err
	}
	if _, err = p.until(isShown); err != nil {
		return err
	}
	s.ok("From far down in one file to the next, it goes below the file buttons once GitHub shows them",
		within(func() bool { var ok bool; return p.script(below, &ok) == nil && ok }), "")
	if err := p.script("chrome.storage.sync.clear()", nil); err != nil {
		return err
	}
	if _, err = p.until(func(v *shown) bool { return v != nil && v.State == "window" && v.Ready }); err != nil {
		return err
	}

	// Names and small screens
	s.site.take()
	if err := p.load(blobPage + "my%20docs/map%231%2050%25.pjpd.json?plain=1#L3"); err != nil {
		return err
	}
	if _, err = ready(p, "map#1 50%.pjpd.json"); err != nil {
		return err
	}
	s.eq("A name that is encoded in the address opens, with the address as GitHub writes it", s.rawHits(), []string{"/example/diagrams/main/my%20docs/map%231%2050%25.pjpd.json"})
	if _, err := s.b.Send("Emulation.setDeviceMetricsOverride", map[string]any{"width": 400, "height": 300, "deviceScaleFactor": 1, "mobile": false}, p.session, replyTimeout); err != nil {
		return err
	}
	if err := p.load(blobPage + long); err != nil {
		return err
	}
	if v, err = ready(p, long); err != nil {
		return err
	}
	var room, end int
	if err := s.evaluate(p.session, 0, "document.documentElement.clientWidth", &room); err != nil {
		return err
	}
	if err := p.script("Math.round(preview.part('close').getBoundingClientRect().right)", &end); err != nil {
		return err
	}
	s.eq("In a browser window that is too small for it, the window shrinks, and a long name leaves room for the buttons",
		[]any{v.Box, v.Buttons, end < room-16}, []any{[4]int{room - 16 - 368, 16, 368, 268}, []string{"expand", "close", "cover"}, true})
	if _, err := s.b.Send("Emulation.clearDeviceMetricsOverride", nil, p.session, replyTimeout); err != nil {
		return err
	}
	whole := within(func() bool { d, err = p.pjpd(); return err == nil && d.Whole })
	s.ok("The diagram is still a whole after the browser window has grown again", whole, compact(d))
	// GitHub's file buttons are in sight again, and the small window goes below them the next time that it looks for them, unless
	// it has stopped looking. A press in that very moment would miss it.
	within(func() bool { var ok bool; return p.script(below+" || preview.waits < 0", &ok) == nil && ok })
	if err := p.press(".expand"); err != nil {
		return err
	}
	if err := p.inEditor(); err != nil {
		return err
	}
	var bar struct {
		Repo   bool    `json:"repo"`
		Saving float64 `json:"saving"`
		Back   bool    `json:"back"`
	}
	if err := p.script(`(() => { const [repo, saving, back] = ['repo', 'saving', 'back'].map(n => preview.part(n)); return { repo: repo.scrollWidth <= repo.clientWidth, saving: saving.clientWidth, back: back.getBoundingClientRect().right <= innerWidth }; })()`, &bar); err != nil {
		return err
	}
	s.ok("However long the name is, the bar of the full view shows the repository, that nothing is saved, and the way back", bar.Repo && bar.Saving >= 260 && bar.Back, compact(bar))
	// The sentence is cut there, so the point of it has to come first.
	var points []string
	if err := p.script("['en', 'ja'].map(lang => TEXTS[lang].notSaved.slice(0, lang === 'ja' ? 12 : 26))", &points); err != nil {
		return err
	}
	s.ok("The sentence starts with what matters", strings.Contains(points[0], "not saved") && strings.Contains(points[1], "保存されません"), points)
	return nil
}

// testRemoval: pages that are open when the extension is updated or removed keep a script of the old one. It comes last.
func (s *suite) testRemoval() error {
	s.site.put(repoPath+"docs/map.pjpd.json", file{body: map3})
	s.site.put(repoPath+"docs/other.pjpd.json", file{body: map3})
	p, err := s.open(blobPage + "docs/map.pjpd.json")
	if err != nil {
		return err
	}
	defer p.close()
	if _, err := p.untilReady(); err != nil {
		return err
	}
	s.site.put(repoPath+"graph.json", file{body: `{"nodes":[{"id":"x"},{"id":"y"}],"edges":[["x","y"]]}`})
	button, err := s.open(blobPage + "graph.json")
	if err != nil {
		return err
	}
	defer button.close()
	if _, err := button.until(isShown); err != nil {
		return err
	}
	if _, err := s.b.Send("Extensions.uninstall", map[string]any{"id": s.id}, "", replyTimeout); err != nil {
		return err
	}
	if err := button.press(".open"); err != nil {
		return err
	}
	v, err := button.until(func(v *shown) bool { return v != nil && v.State == "full" && v.Message != "" })
	if err != nil {
		return err
	}
	s.eq("A button that outlives the extension says what to do", v.Message, "The extension was updated. Reload the page to use it again.")
	if err := s.evaluate(p.session, 0, "softNav('/example/diagrams/blob/main/docs/other.pjpd.json')", nil); err != nil {
		return err
	}
	if err := p.staysEmpty("A page that outlives the extension takes the window away at its next step"); err != nil {
		return err
	}
	var errs []string
	for _, m := range s.b.Events(p.session) {
		if m.Method == "Runtime.exceptionThrown" {
			errs = append(errs, string(m.Params))
		}
	}
	s.eq("…without an error", len(errs), 0)
	return nil
}

// testHosts: over the whole run, nobody else was asked.
func (s *suite) testHosts() error {
	known := []string{siteHost, rawHost, assetsHost, "elsewhere.example"}
	others := []string{}
	for _, h := range asked(s.site.all()) {
		if !slices.Contains(known, h.Host) {
			others = append(others, h.Host)
		}
	}
	slices.Sort(others)
	s.eq("In all of these pages, no host but GitHub's was asked", slices.Compact(others), []string{})
	strangers := slices.DeleteFunc(s.site.contacted(), func(host string) bool { return slices.Contains(known, host) })
	s.eq("…and no connection was opened to any other", strangers, []string{})
	writes := slices.DeleteFunc(asked(s.site.all()), func(h hit) bool { return h.Method == "GET" })
	s.eq("…and nothing was ever sent, only read", writes, []hit{})
	return nil
}
