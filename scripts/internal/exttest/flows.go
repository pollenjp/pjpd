package exttest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pollenjp/pjpd/scripts/internal/cdp"
)

func isShown(v *shown) bool { return v != nil }

// staysEmpty checks that nothing shows up for a while.
func (p *page) staysEmpty(why string) error {
	time.Sleep(700 * time.Millisecond)
	v, err := p.look()
	if err != nil {
		return err
	}
	p.s.eq(why, v, nil)
	return nil
}

// rawHits are the files that were read since the last call.
func (s *suite) rawHits() []string {
	out := []string{}
	for _, h := range s.site.take() {
		if h.Host == rawHost {
			out = append(out, h.Path)
		}
	}
	return out
}

// browserHosts are the hosts that the browser itself asks, for its components, dictionaries and the like.
var browserHosts = []string{"google.com", "googleapis.com", "gvt1.com", "gvt2.com", "gstatic.com", "googleusercontent.com", "chromium.org"}

func ofBrowser(host string) bool {
	return host == "" || slices.ContainsFunc(browserHosts, func(own string) bool { return host == own || strings.HasSuffix(host, "."+own) })
}

// asked leaves out what the browser asks for itself.
func asked(hits []hit) []hit {
	return slices.DeleteFunc(append([]hit{}, hits...), func(h hit) bool { return h.Path == "/favicon.ico" || ofBrowser(h.Host) })
}

// downloadSince waits for a download that started after the mark and returns the name that it was given.
func (s *suite) downloadSince(mark int) string {
	m := s.b.WaitEvent(func(m cdp.Msg) bool { return m.Method == "Browser.downloadWillBegin" }, waitTimeout, mark)
	if m == nil {
		return ""
	}
	var e struct {
		Name string `json:"suggestedFilename"`
	}
	_ = json.Unmarshal(m.Params, &e)
	return e.Name
}

// testContent: .json files, which only their content can tell.
func (s *suite) testContent() error {
	const shape = `{"nodes":[{"id":"x"},{"id":"y"}],"edges":[{"from":"x","to":"y"}]}`
	big := strings.Repeat(" ", 1100*1024)
	s.site.put(repoPath+"named.json", file{body: map3})
	s.site.put(repoPath+"graph.json", file{body: shape})
	s.site.put(repoPath+"package.json", file{body: `{"name":"shop","version":"1.0.0"}`})
	s.site.put(repoPath+"big.json", file{body: strings.TrimSpace(map3) + big})
	s.site.put(repoPath+"big.pjpd.json", file{body: strings.TrimSpace(map3) + big})
	s.site.put(repoPath+"huge.pjpd.json", file{body: strings.TrimSpace(map3) + big + big + big + big + big})
	s.site.put(repoPath+"login.pjpd.json", file{body: "<!doctype html><title>Sign in</title>", html: true})
	s.site.put(repoPath+"down.pjpd.json", file{body: "oops", status: 502})
	s.site.put(repoPath+"broken.pjpd.json", file{body: `{"editor":{"name":"pJPD"},"nodes":[{"id":"a"}],"edges":[["a","nowhere"]]}`})
	s.site.put(repoPath+"cut.json", file{body: "{\n \"editor\": { \"name\": \"pJPD\" },\n \"nodes\": [{ \"id\":"})

	p, err := s.open(blobPage + "named.json")
	if err != nil {
		return err
	}
	defer p.close()
	v, err := p.untilReady()
	if err != nil {
		return err
	}
	s.eq("A .json file that names pJPD as its editor shows in the small window", []any{v.State, v.Name}, []any{"window", "named.json"})

	s.site.take()
	if err := p.load(blobPage + "graph.json"); err != nil {
		return err
	}
	if v, err = p.until(isShown); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	s.eq("A .json file that only has the shape of a diagram gets a button, and pJPD is not loaded", []any{v.State, v.Buttons, len(p.frames())}, []any{"button", []string{"open", "close"}, 0})
	if err := p.press(".open"); err != nil {
		return err
	}
	if _, err := p.until(func(v *shown) bool { return v != nil && v.State == "full" && v.Ready }); err != nil {
		return err
	}
	if err := p.inEditor(); err != nil {
		return err
	}
	d, err := p.pjpd()
	if err != nil {
		return err
	}
	s.eq("The button opens it over the whole window, in the editor, without reading the file again", []any{d.View, d.Whole, d.Focused, s.rawHits()}, []any{"editor", true, true, []string{"/example/diagrams/main/graph.json"}})
	if err := p.key("Escape"); err != nil {
		return err
	}
	if v, err = p.until(func(v *shown) bool { return v != nil && v.State != "full" }); err != nil {
		return err
	}
	s.eq("Esc goes back to the button", []any{v.State, v.Buttons, v.Frame}, []any{"button", []string{"open", "close"}, false})
	if err := p.press(".open"); err != nil {
		return err
	}
	if _, err = p.until(func(v *shown) bool { return v != nil && v.State == "full" }); err != nil {
		return err
	}
	fits := within(func() bool { d, err = p.pjpd(); return err == nil && d.View == "editor" && d.Whole })
	s.eq("Opening it again shows the same frame, with the whole diagram", []any{fits, len(p.frames()), s.rawHits()}, []any{true, 1, []string{}})

	for _, c := range []struct{ name, why string }{
		{"package.json", "Any other .json file shows nothing"},
		{"big.json", "A .json file over 1 MiB is not looked into, whatever it is"},
		{"missing.pjpd.json", "A page that says that there is no such file shows nothing"},
	} {
		if err := p.load(blobPage + c.name); err != nil {
			return err
		}
		if err := p.staysEmpty(c.why); err != nil {
			return err
		}
	}

	if err := p.load(blobPage + "big.pjpd.json"); err != nil {
		return err
	}
	if v, err = p.untilReady(); err != nil {
		return err
	}
	s.eq("A file of that size with a diagram's name does show", []any{v.State, v.Message}, []any{"window", ""})

	for _, c := range []struct{ name, why, want string }{
		{"huge.pjpd.json", "A diagram over 5 MiB says that it is too large", "This diagram is too large for the preview."},
		{"login.pjpd.json", "A page in place of the file says so", "GitHub did not hand out this file (HTTP 200)."},
		{"down.pjpd.json", "An error of GitHub says so", "GitHub did not hand out this file (HTTP 502)."},
	} {
		if err := p.load(blobPage + c.name); err != nil {
			return err
		}
		if v, err = p.until(func(v *shown) bool { return v != nil && v.Message == c.want }); err != nil {
			return err
		}
		s.eq(c.why+", in the small window", []any{v.State, v.Frame, len(p.frames())}, []any{"window", false, 0})
	}
	s.site.put(repoPath+"down.pjpd.json", file{body: map3})
	if err := p.press(".cover"); err != nil {
		return err
	}
	if v, err = p.until(func(v *shown) bool { return v != nil && v.Ready }); err != nil {
		return err
	}
	s.eq("Spreading it tries again", []any{v.State, v.Message, v.Frame}, []any{"full", "", true})

	slow := make(chan struct{})
	s.site.put(repoPath+"slow.pjpd.json", file{body: "oops", status: 502})
	if err := p.load(blobPage + "slow.pjpd.json"); err != nil {
		return err
	}
	if _, err := p.until(func(v *shown) bool { return v != nil && v.Message != "" }); err != nil {
		return err
	}
	s.site.put(repoPath+"slow.pjpd.json", file{body: map3, hold: slow})
	s.site.take()
	if err := p.script("preview.open(); preview.back(); preview.open()", nil); err != nil {
		return err
	}
	if v, err = p.look(); err != nil {
		return err
	}
	s.eq("While the file is on its way, the full view says so", v.Message, "Loading the diagram…")
	close(slow)
	if _, err := p.untilReady(); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	if v, err = p.look(); err != nil {
		return err
	}
	s.eq("Spreading it twice meanwhile reads the file once and shows it once", []any{v.Message, len(p.frames()), len(s.rawHits())}, []any{"", 1, 1})

	for _, c := range []struct{ name, says string }{{"broken.pjpd.json", "nowhere"}, {"cut.json", "JSON"}} {
		if err := p.load(blobPage + c.name); err != nil {
			return err
		}
		if _, err = p.untilReady(); err != nil {
			return err
		}
		var text string
		if err := p.frame("(document.getElementById('load-error') || { textContent: 'no errors' }).textContent", &text); err != nil {
			return err
		}
		s.ok("pJPD says what is wrong with "+c.name, strings.Contains(text, "This diagram cannot be shown") && strings.Contains(text, c.says), text)
	}
	return nil
}

// testEdits: the editor can be used, and says and does what it promises: nothing is saved.
func (s *suite) testEdits() error {
	s.site.put(repoPath+"docs/map.pjpd.json", file{body: map3})
	page := blobPage + "docs/map.pjpd.json"
	p, err := s.open(page)
	if err != nil {
		return err
	}
	defer p.close()
	if _, err := p.untilReady(); err != nil {
		return err
	}
	if err := p.press(".expand"); err != nil {
		return err
	}
	if err := p.inEditor(); err != nil {
		return err
	}
	s.site.take()

	// Moves the node b with the mouse
	if err := p.hold(p.frame, "cv", func() ([2]float64, error) { return p.spot("b") }); err != nil {
		return err
	}
	if err := p.drag(90, 140); err != nil {
		return err
	}
	where := "(n => [n.x, n.y])(nodeById('b'))"
	var moved [2]float64
	if err := p.frame(where, &moved); err != nil {
		return err
	}
	s.ok("A box can be dragged in the full view", moved != [2]float64{300, 0}, moved)
	var storage string
	if err := p.frame("(() => { try { return String(localStorage.length); } catch (e) { return e.name; } })()", &storage); err != nil {
		return err
	}
	s.eq("There is no storage for it to be kept in", storage, "SecurityError")
	if err := p.key("Escape"); err != nil { // the selection
		return err
	}
	if err := p.key("Escape"); err != nil {
		return err
	}
	v, err := p.until(func(v *shown) bool { return v != nil && v.State == "window" })
	if err != nil {
		return err
	}
	s.eq("The small window says that the diagram was edited and is not saved", v.Edited, "Edited here, not saved")
	// "Reload frame" in the browser's menu
	if err := p.script("preview.ready = false", nil); err != nil {
		return err
	}
	if err := p.frame("setTimeout(() => location.reload(), 50), 1", nil); err != nil {
		return err
	}
	if v, err = p.untilReady(); err != nil {
		return err
	}
	var anew [2]float64
	if err := p.frame(where, &anew); err != nil {
		return err
	}
	d, err := p.pjpd()
	if err != nil {
		return err
	}
	s.eq("Loading only the frame again shows the file again, not the sample, and without the edits and the mark",
		[]any{d.ID, d.View, anew, v.Edited}, []any{"map", "diagram", []float64{300, 0}, ""})
	if err := p.frame("(n => { push(); n.x = "+js(moved[0])+"; n.y = "+js(moved[1])+"; renderAll(); })(nodeById('b'))", nil); err != nil {
		return err
	}

	if err := p.press(".expand"); err != nil {
		return err
	}
	if err := p.inEditor(); err != nil {
		return err
	}
	var again [2]float64
	if err := p.frame(where, &again); err != nil {
		return err
	}
	s.eq("The edit is still there in the full view", again, moved)
	if err := p.frame("undo()", nil); err != nil {
		return err
	}
	if err := p.press(".back"); err != nil {
		return err
	}
	if v, err = p.until(func(v *shown) bool { return v != nil && v.State == "window" }); err != nil {
		return err
	}
	s.eq("Without the edit the mark is gone", v.Edited, "")
	s.eq("Nothing went to GitHub or anywhere else meanwhile", asked(s.site.take()), []hit{})

	// What Copy, Download and the links need of the sandbox
	if err := p.press(".expand"); err != nil {
		return err
	}
	if err := p.inEditor(); err != nil {
		return err
	}
	var json1, json2 string
	if err := p.frame(`(async () => { document.getElementById('bJson').click(); const text = mText.value; document.getElementById('mOk').click(); await new Promise(r => setTimeout(r, 200));
	  mText.value = ''; mText.focus(); return text; })()`, &json1); err != nil {
		return err
	}
	if err := p.paste(); err != nil {
		return err
	}
	if err := p.frame("mText.value", &json2); err != nil {
		return err
	}
	s.ok("What Export JSON copies is in the clipboard", strings.Contains(json1, `"id": "map"`) && json2 == json1, json2)
	mark := s.b.Mark()
	if _, err := s.b.Send("Browser.setDownloadBehavior", map[string]any{"behavior": "deny", "eventsEnabled": true}, "", replyTimeout); err != nil {
		return err
	}
	if err := p.frame("document.getElementById('mDownload').click()", nil); err != nil {
		return err
	}
	name := s.downloadSince(mark)
	s.eq("…and downloaded, under a name of its own", name, "map.pjpd.json")

	if err := p.load(page); err != nil {
		return err
	}
	if v, err = p.untilReady(); err != nil {
		return err
	}
	if err := p.frame(where, &again); err != nil {
		return err
	}
	s.eq("Loading the page again shows the version on GitHub", []any{again, v.Edited}, []any{[2]float64{300, 0}, ""})
	return nil
}

// testNavigation: GitHub moves between pages without loading them.
func (s *suite) testNavigation() error {
	late := make(chan struct{})
	s.site.put(repoPath+"one.pjpd.json", file{body: strings.Replace(map3, `"id": "map"`, `"id": "one"`, 1)})
	s.site.put(repoPath+"two.pjpd.json", file{body: strings.Replace(map3, `"id": "map"`, `"id": "two"`, 1)})
	s.site.put(repoPath+"late.pjpd.json", file{body: strings.Replace(map3, `"id": "map"`, `"id": "late"`, 1), hold: late})
	s.site.put(repoPath+"late.json", file{body: map3, hold: late})
	const base = "/example/diagrams/"
	p, err := s.open("https://" + siteHost + "/example/diagrams")
	if err != nil {
		return err
	}
	defer p.close()
	if err := p.staysEmpty("The page of a repository shows nothing"); err != nil {
		return err
	}
	to := func(how, path string) error { return s.evaluate(p.session, 0, how+"("+js(path)+")", nil) }
	shows := func(why, id string) error {
		v, err := p.until(func(v *shown) bool { return v != nil && v.Ready && v.Name == id+".pjpd.json" })
		if err != nil {
			return fmt.Errorf("%s: %w", why, err)
		}
		d, err := p.pjpd()
		if err != nil {
			return err
		}
		s.eq(why, []any{d.ID, v.State, len(p.frames())}, []any{id, "window", 1})
		return nil
	}

	if err := to("softNav", base+"blob/main/one.pjpd.json"); err != nil {
		return err
	}
	if err := shows("A file opened without loading the page shows its diagram", "one"); err != nil {
		return err
	}
	if err := to("softNav", base+"blob/main/two.pjpd.json"); err != nil {
		return err
	}
	if err := shows("Another file takes its place", "two"); err != nil {
		return err
	}
	if err := s.evaluate(p.session, 0, "history.back()", nil); err != nil {
		return err
	}
	if err := shows("Back shows the first one again", "one"); err != nil {
		return err
	}

	// What GitHub's raw host lets a browser keep for five minutes
	s.site.put(repoPath+"one.pjpd.json", file{body: strings.Replace(map3, `"id": "map"`, `"id": "one, changed"`, 1)})
	if err := to("softNav", base+"blob/main/two.pjpd.json"); err != nil {
		return err
	}
	if err := shows("On to the second file again", "two"); err != nil {
		return err
	}
	if err := to("softNav", base+"blob/main/one.pjpd.json"); err != nil {
		return err
	}
	if _, err := p.until(func(v *shown) bool { return v != nil && v.Ready && v.Name == "one.pjpd.json" }); err != nil {
		return err
	}
	fresh, err := p.pjpd()
	if err != nil {
		return err
	}
	s.eq("A file that has changed since shows the new version, not the one in the browser's cache", fresh.ID, "one, changed")
	s.site.put(repoPath+"one.pjpd.json", file{body: strings.Replace(map3, `"id": "map"`, `"id": "one"`, 1)})

	// The same page again: other lines, another way to show it, GitHub's own changes of the entry
	s.site.take()
	if err := p.script("preview.mine = 1", nil); err != nil {
		return err
	}
	if err := s.evaluate(p.session, 0, `history.replaceState({}, '', location.pathname); history.replaceState({}, '', location.pathname + '?plain=1#L10'); history.pushState({}, '', '#L20'); location.hash = 'L30'; 1`, nil); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	var same any
	if err := p.script("preview && preview.mine", &same); err != nil {
		return err
	}
	s.eq("Other lines of the same file leave the window as it is", []any{same, s.rawHits()}, []any{1, []string{}})

	if err := to("turboNav", base+"issues"); err != nil {
		return err
	}
	if err := p.staysEmpty("A page that is no file page takes the window away"); err != nil {
		return err
	}
	var under []string
	if err := s.evaluate(p.session, 0, "[...document.documentElement.children].map(e => e.tagName)", &under); err != nil {
		return err
	}
	s.eq("…and leaves nothing of it on the page", under, []string{"HEAD", "BODY"})
	if err := to("turboNav", base+"blob/main/two.pjpd.json"); err != nil {
		return err
	}
	if err := shows("It comes back after GitHub has put in a new <body>", "two"); err != nil {
		return err
	}

	// An answer that comes when the page has moved on
	for _, name := range []string{"late.pjpd.json", "late.json"} {
		if err := to("softNav", base+"blob/main/"+name); err != nil {
			return err
		}
		v, err := p.look()
		if err != nil {
			return err
		}
		s.eq("While "+name+" is on its way, the diagram of the page before is gone", v, nil)
	}
	if err := to("softNav", base+"blob/main/one.pjpd.json"); err != nil {
		return err
	}
	close(late)
	if err := shows("The page that is open shows its own diagram", "one"); err != nil {
		return err
	}
	time.Sleep(500 * time.Millisecond)
	if err := shows("A late answer for a page that was left changes nothing", "one"); err != nil {
		return err
	}

	// While it covers the window
	if err := p.press(".expand"); err != nil {
		return err
	}
	if _, err := p.until(func(v *shown) bool { return v != nil && v.State == "full" }); err != nil {
		return err
	}
	if err := s.evaluate(p.session, 0, "history.back()", nil); err != nil {
		return err
	}
	v, err := p.until(func(v *shown) bool { return v != nil && v.Ready && v.Name == "late.json" })
	if err != nil {
		return err
	}
	var free string
	if err := s.evaluate(p.session, 0, "document.documentElement.style.overflow", &free); err != nil {
		return err
	}
	s.eq("The browser's Back leaves the full view, and the page that it goes to shows its own diagram and can be scrolled", []any{v.State, free}, []any{"window", ""})
	return nil
}
