package exttest

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	repoPath = "example/diagrams/main/"
	blobPage = "https://" + siteHost + "/example/diagrams/blob/main/"
)

// map3 is a small diagram: three nodes in a row, written the way pJPD writes one.
const map3 = `{
  "editor": { "name": "pJPD", "url": "https://github.com/pollenjp/pjpd", "license": "MIT" },
  "id": "map",
  "title": "Service map",
  "nodes": [
    { "id": "a", "label": "Shop", "x": 0, "y": 0 },
    { "id": "b", "label": "Orders", "x": 300, "y": 0 },
    { "id": "c", "label": "Stock", "x": 600, "y": 120 }
  ],
  "edges": [["a", "b", "places"], ["b", "c"]]
}
`

// inPJPD is what pJPD's frame says of itself.
type inPJPD struct {
	ID      string `json:"id"`
	View    string `json:"view"`
	Whole   bool   `json:"whole"`
	Header  bool   `json:"header"`
	Lang    string `json:"lang"`
	Theme   string `json:"theme"`
	Focused bool   `json:"focused"`
}

const inPJPDScript = `({ id: META.id, view: document.documentElement.dataset.embed, whole: wholeInView(),
  header: document.querySelector('header').checkVisibility(), lang: LANG, theme: THEME, focused: document.hasFocus() })`

func (p *page) pjpd() (inPJPD, error) {
	var v inPJPD
	err := p.frame(inPJPDScript, &v)
	return v, err
}

// testWindow: a file that is a diagram by its name, from the small window to the full view and back.
func (s *suite) testWindow(repoRoot string) error {
	s.site.put(repoPath+"docs/map.pjpd.json", file{body: map3})
	s.site.put(repoPath+"README.md", file{body: "# Diagrams"})

	plain, err := s.open(blobPage + "README.md")
	if err != nil {
		return err
	}
	var before struct {
		History int      `json:"history"`
		Under   []string `json:"under"`
	}
	const pageState = `({ history: history.length, under: [...document.documentElement.children].map(e => e.tagName + (e.id ? '#' + e.id : '')) })`
	if err := s.evaluate(plain.session, 0, pageState, &before); err != nil {
		return err
	}
	if err := plain.staysEmpty("A file that is no diagram shows nothing"); err != nil {
		return err
	}
	plain.close()

	s.site.take()
	p, err := s.open(blobPage + "docs/map.pjpd.json")
	if err != nil {
		return err
	}
	defer p.close()
	v, err := p.untilReady()
	if err != nil {
		return err
	}
	s.eq("A diagram's page shows it in a small window, with its name and two buttons",
		[]any{v.State, v.Box[2:], v.Name, v.Buttons, v.Message, v.Edited, v.Saving, v.Frame},
		[]any{"window", []int{480, 320}, "map.pjpd.json", []string{"expand", "close", "cover"}, "", "", "", true})
	var place struct {
		Right int `json:"right"`
		Below int `json:"below"`
	}
	if err := p.script(`(() => { const r = preview.dialog.getBoundingClientRect(), raw = document.querySelector('[data-testid="raw-button"]').getBoundingClientRect();
	  return { right: Math.round(innerWidth - r.right) - (innerWidth - document.documentElement.clientWidth), below: Math.round(r.top - raw.bottom) }; })()`, &place); err != nil {
		return err
	}
	s.eq("It sits in the top right corner, right below GitHub's file buttons", place, map[string]int{"right": 16, "below": 12})
	d, err := p.pjpd()
	if err != nil {
		return err
	}
	s.eq("The window holds only the diagram of the file, all of it",
		[]any{d.ID, d.View, d.Whole, d.Header, d.Lang, d.Theme}, []any{"map", "diagram", true, false, "en", "system"})

	var after struct {
		History int      `json:"history"`
		Under   []string `json:"under"`
	}
	if err := s.evaluate(p.session, 0, pageState, &after); err != nil {
		return err
	}
	s.eq("On GitHub's page there is one more element, next to <body>, and no step more in the tab's history",
		[]any{after.History, after.Under[:len(after.Under)-1], len(after.Under)}, []any{before.History, before.Under, len(before.Under) + 1})
	var focus string
	if err := s.evaluate(p.session, 0, "document.activeElement.tagName", &focus); err != nil {
		return err
	}
	s.eq("The window does not take the focus from the page", focus, "BODY")
	if err := p.script("preview.part('close').focus()", nil); err != nil {
		return err
	}
	if err := p.key("Tab"); err != nil {
		return err
	}
	var on string
	if err := p.script("preview.root.activeElement ? preview.root.activeElement.tagName : ''", &on); err != nil {
		return err
	}
	if d, err = p.pjpd(); err != nil {
		return err
	}
	s.eq("Tab goes past the small diagram, not into it", []any{on, d.Focused}, []any{"", false})

	var raws []hit
	for _, h := range s.site.take() {
		if strings.Contains(h.Path, "map.pjpd.json") && !strings.Contains(h.Path, "/blob/") {
			raws = append(raws, h)
		}
	}
	s.eq("The file is read once, from GitHub's own Raw address with the session of the browser, which goes no further than github.com",
		raws, []hit{
			{"GET", siteHost, "/example/diagrams/raw/main/docs/map.pjpd.json", "user_session=fake-session", "", "https://github.com/example/diagrams/blob/main/docs/map.pjpd.json"},
			{"GET", rawHost, "/example/diagrams/main/docs/map.pjpd.json", "", "https://github.com", "https://github.com/"},
		})

	// The full view, by a click on the diagram, and back with Esc
	if err := p.press(".cover"); err != nil {
		return err
	}
	if v, err = p.until(func(v *shown) bool { return v != nil && v.State == "full" }); err != nil {
		return err
	}
	var inner [2]int
	if err := s.evaluate(p.session, 0, "[innerWidth, innerHeight]", &inner); err != nil {
		return err
	}
	s.eq("A click on the diagram spreads it over the whole window, with the name, the way back and what is not saved",
		[]any{v.Box, v.Repo, v.Name, v.Buttons, v.Saving, v.Frame},
		[]any{[4]int{0, 0, inner[0], inner[1]}, "example/diagrams", "map.pjpd.json", []string{"back"}, "Edits here are not saved, neither in this browser nor on GitHub. To keep them, use Export JSON.", true})
	isEditor := func() bool { d, err = p.pjpd(); return err == nil && d.View == "editor" && d.Focused && d.Whole }
	within(isEditor)
	s.eq("That is the whole editor, with the keyboard, and the diagram fitted into it",
		[]any{d.ID, d.View, d.Header, d.Focused, d.Whole}, []any{"map", "editor", true, true, true})
	if err := s.evaluate(p.session, 0, "window.keysOnPage = ''", nil); err != nil {
		return err
	}
	if err := p.key("t"); err != nil {
		return err
	}
	var keys any
	if err := s.evaluate(p.session, 0, "window.keysOnPage || ''", &keys); err != nil {
		return err
	}
	s.eq("Keys go to pJPD and not to GitHub's shortcuts", keys, "")
	// A click on the bar, where there is nothing to press, and then E, which draws a line in pJPD and edits the file on GitHub
	if err := p.press(".name"); err != nil {
		return err
	}
	if err := p.key("e"); err != nil {
		return err
	}
	var drawing bool
	if err := p.frame("connectMode", &drawing); err != nil {
		return err
	}
	if err := p.script("preview.part('back').focus()", nil); err != nil {
		return err
	}
	if err := p.key("e"); err != nil {
		return err
	}
	if err := s.evaluate(p.session, 0, "window.keysOnPage || ''", &keys); err != nil {
		return err
	}
	s.eq("A click on the bar leaves the keyboard with pJPD, and keys on a button of the bar do not reach GitHub either", []any{drawing, keys}, []any{true, ""})
	if err := p.frame("connectMode = false; render(); 1", nil); err != nil {
		return err
	}
	if err := p.script("preview.frame.focus()", nil); err != nil {
		return err
	}
	if err := p.key("Escape"); err != nil {
		return err
	}
	if v, err = p.until(func(v *shown) bool { return v != nil && v.State == "window" }); err != nil {
		return err
	}
	within(func() bool { d, err = p.pjpd(); return err == nil && d.View == "diagram" && d.Whole })
	s.eq("Esc brings the small window back, with only the diagram", []any{v.Box[2:], v.Buttons, d.View, d.Header, d.Whole},
		[]any{[]int{480, 320}, []string{"expand", "close", "cover"}, "diagram", false, true})
	var inShadow string
	if err := p.script("preview.root.activeElement ? preview.root.activeElement.className : ''", &inShadow); err != nil {
		return err
	}
	s.eq("The focus is back on the button that spreads it", inShadow, "expand")

	// By the buttons, and Esc one thing after the other
	if err := p.press(".expand"); err != nil {
		return err
	}
	if !within(isEditor) {
		s.ok("The button spreads it too", false, compact(d))
	}
	if err := p.frame("document.getElementById('bLangMenu').click()", nil); err != nil {
		return err
	}
	if err := p.key("Escape"); err != nil {
		return err
	}
	var menu bool
	if err := p.frame("document.getElementById('langMenu').hidden", &menu); err != nil {
		return err
	}
	time.Sleep(100 * time.Millisecond)
	if v, err = p.look(); err != nil {
		return err
	}
	s.eq("Esc closes a menu of pJPD first and leaves the full view", []any{menu, v.State}, []any{true, "full"})
	if err := p.script("preview.root.querySelector('.back').focus()", nil); err != nil {
		return err
	}
	if err := p.key("Escape"); err != nil {
		return err
	}
	if v, err = p.until(func(v *shown) bool { return v != nil && v.State != "full" }); err != nil {
		return err
	}
	s.eq("Esc with the focus on the bar goes back as well", v.State, "window")
	if err := p.press(".expand"); err != nil {
		return err
	}
	if _, err = p.until(func(v *shown) bool { return v != nil && v.State == "full" }); err != nil {
		return err
	}
	if err := p.press(".back"); err != nil {
		return err
	}
	if v, err = p.until(func(v *shown) bool { return v != nil && v.State != "full" }); err != nil {
		return err
	}
	s.eq("So does the button", v.State, "window")
	s.eq("All of this was one frame", len(p.frames()), 1)

	// Closing it
	if err := p.press(".close"); err != nil {
		return err
	}
	gone := within(func() bool { v, err = p.look(); return err == nil && v == nil && len(p.frames()) == 0 })
	if err := s.evaluate(p.session, 0, pageState, &after); err != nil {
		return err
	}
	s.eq("The small window can be closed, and leaves nothing behind", []any{gone, after.Under}, []any{true, before.Under})
	return s.testExamples(repoRoot)
}

// testExamples: pJPD's own examples open too, a layered one, one with steps and one with a legend.
func (s *suite) testExamples(repoRoot string) error {
	for _, id := range []string{"webapp-layers", "webapp-steps", "aws-iam.ja"} {
		raw, err := os.ReadFile(filepath.Join(repoRoot, "examples", id+".pjpd.json"))
		if err != nil {
			return err
		}
		s.site.put(repoPath+id+".pjpd.json", file{body: string(raw)})
		p, err := s.open(blobPage + id + ".pjpd.json")
		if err != nil {
			return err
		}
		if _, err := p.untilReady(); err != nil {
			return err
		}
		var got []any
		if err := p.frame(`[META.id, wholeInView(), document.getElementById('load-error') === null]`, &got); err != nil {
			return err
		}
		s.eq("The example "+id+" shows as a whole", got, []any{"example-" + strings.TrimSuffix(id, ".ja"), true, true})
		p.close()
	}
	return nil
}
