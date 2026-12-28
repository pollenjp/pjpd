package exttest

import (
	"errors"
	"strings"
	"time"
)

// formState is what the settings page shows.
const formState = `(() => {
  const form = document.forms[0], data = Object.fromEntries(new FormData(form));
  return { ...data, legend: document.querySelector('legend').textContent, lang2: document.documentElement.lang,
    unnamed: [...form.elements].filter(e => e.matches('input, select') && ![...e.labels].some(l => l.textContent.trim())).map(e => e.name + '=' + e.value) };
})()`

// testSettings: the settings page, and what the settings do on GitHub's pages.
func (s *suite) testSettings() error {
	s.site.put(repoPath+"docs/map.pjpd.json", file{body: map3})
	s.site.put(repoPath+"named.json", file{body: map3})
	s.site.put(repoPath+"graph.json", file{body: `{"nodes":[{"id":"x"},{"id":"y"}],"edges":[["x","y"]]}`})
	github, err := s.open(blobPage + "docs/map.pjpd.json")
	if err != nil {
		return err
	}
	defer github.close()
	if _, err := github.untilReady(); err != nil {
		return err
	}
	options, err := s.open("chrome-extension://" + s.id + "/options.html")
	if err != nil {
		return err
	}
	defer options.close()
	read := func() (map[string]any, error) {
		var v map[string]any
		time.Sleep(150 * time.Millisecond)
		err := s.evaluate(options.session, 0, formState, &v)
		return v, err
	}
	// choose sets a field the way a viewer does: the browser tells the page of a change.
	choose := func(name, value string) error {
		return s.evaluate(options.session, 0, `(() => { const name = `+js(name)+`, value = `+js(value)+`, all = [...document.forms[0].elements].filter(e => e.name === name);
		  const e = all.find(x => x.type === 'radio' && x.value === value) || all[0];
		  if (e.type === 'radio') { e.click(); return; }
		  e.value = value; e.dispatchEvent(new Event('change', { bubbles: true })); })()`, nil)
	}
	stored := func() (any, error) {
		var v any
		err := github.script("chrome.storage.sync.get(null)", &v)
		return v, err
	}

	form, err := read()
	if err != nil {
		return err
	}
	s.eq("The settings page starts with the defaults, and every field has a name", form, map[string]any{
		"show": "window", "corner": "top-right", "width": "480", "height": "320", "lang": "auto", "theme": "github",
		"legend": "When you open a diagram on GitHub", "lang2": "en", "unnamed": []string{},
	})
	kept, err := stored()
	if err != nil {
		return err
	}
	s.eq("Nothing is stored before something is changed", kept, map[string]any{})

	// Place and size: at once, on the page that is open, without loading the diagram again
	if err := github.script("preview.mine = 1", nil); err != nil {
		return err
	}
	for _, c := range [][2]string{{"corner", "bottom-left"}, {"width", "600"}, {"height", "240"}} {
		if err := choose(c[0], c[1]); err != nil {
			return err
		}
	}
	v, err := github.until(func(v *shown) bool { return v != nil && v.Box[2] == 600 && v.Box[3] == 240 })
	if err != nil {
		return err
	}
	var room struct {
		Height int  `json:"height"`
		Mine   bool `json:"mine"`
	}
	if err := github.script("({ height: innerHeight, mine: preview.mine === 1 })", &room); err != nil {
		return err
	}
	s.eq("A page that is open takes a new corner and size at once, with the same window", []any{v.Box, room.Mine}, []any{[4]int{16, room.Height - 16 - 240, 600, 240}, true})
	fitted := within(func() bool { d, err := github.pjpd(); return err == nil && d.Whole })
	s.ok("The diagram is fitted into the new size", fitted, "")
	if err := choose("width", "20"); err != nil {
		return err
	}
	if err := choose("height", ""); err != nil {
		return err
	}
	if form, err = read(); err != nil {
		return err
	}
	s.eq("A size that is too small becomes the least one, and an empty one the default", []any{form["width"], form["height"]}, []any{"240", "320"})

	// Language and theme
	if err := choose("lang", "ja"); err != nil {
		return err
	}
	if err := choose("theme", "dark"); err != nil {
		return err
	}
	if form, err = read(); err != nil {
		return err
	}
	s.eq("The settings page changes its language with the setting", []any{form["legend"], form["lang2"], form["unnamed"]}, []any{"GitHub で図を開いたとき", "ja", []string{}})
	var d inPJPD
	within(func() bool { d, err = github.pjpd(); return err == nil && d.Lang == "ja" && d.Theme == "dark" })
	s.eq("Language and theme reach the diagram that is open", []any{d.Lang, d.Theme}, []any{"ja", "dark"})
	var tip string
	if err := github.script("preview.part('expand').title", &tip); err != nil {
		return err
	}
	s.eq("…and the window around it", tip, "画面いっぱいに広げる")
	if kept, err = stored(); err != nil {
		return err
	}
	s.eq("All of it is stored under one key", kept, map[string]any{"settings": map[string]any{
		"show": "window", "corner": "bottom-left", "width": 240, "height": 320, "lang": "ja", "theme": "dark"}})

	// What was edited stays, also when it is not spread out
	if _, err := github.untilReady(); err != nil {
		return err
	}
	if err := github.frame("push(); nodeById('b').x = 500; renderAll(); 1", nil); err != nil {
		return err
	}
	if v, err = github.until(func(v *shown) bool { return v != nil && v.Edited != "" }); err != nil {
		return err
	}
	if err := github.script("preview.mine = 2", nil); err != nil {
		return err
	}
	for _, c := range [][2]string{{"theme", "light"}, {"theme", "dark"}} {
		if err := choose(c[0], c[1]); err != nil {
			return err
		}
	}
	time.Sleep(400 * time.Millisecond)
	var mine any
	if err := github.script("preview && preview.mine", &mine); err != nil {
		return err
	}
	s.eq("A new theme does not take away a small window with edits in it", []any{v.State, mine}, []any{"window", 2})
	if err := github.frame("undo()", nil); err != nil {
		return err
	}
	if _, err := github.until(func(v *shown) bool { return v != nil && v.Edited == "" }); err != nil {
		return err
	}

	// Only a button
	s.site.take()
	if err := choose("show", "button"); err != nil {
		return err
	}
	if _, err := github.until(func(v *shown) bool { return v != nil && v.State == "button" }); err != nil {
		return err
	}
	if err := github.load(blobPage + "docs/map.pjpd.json"); err != nil {
		return err
	}
	if v, err = github.until(isShown); err != nil {
		return err
	}
	time.Sleep(400 * time.Millisecond)
	s.eq("With only a button, a diagram's page reads nothing and loads nothing", []any{v.State, v.Buttons, s.rawHits(), len(github.frames())}, []any{"button", []string{"open", "close"}, []string{}, 0})
	if err := github.front(); err != nil {
		return err
	}
	if err := github.press(".open"); err != nil {
		return err
	}
	if v, err = github.until(func(v *shown) bool { return v != nil && v.State == "full" && v.Ready }); err != nil {
		return err
	}
	if err := github.inEditor(); err != nil {
		return err
	}
	s.eq("The button reads the file and opens it over the whole window", []any{v.Name, s.rawHits()}, []any{"map.pjpd.json", []string{"/example/diagrams/main/docs/map.pjpd.json"}})
	if err := choose("theme", "light"); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	if v, err = github.look(); err != nil {
		return err
	}
	s.eq("A change of the settings does not take away what is spread out", []any{v != nil && v.State == "full" && v.Ready, s.rawHits()}, []any{true, []string{}})
	if err := github.load(blobPage + "named.json"); err != nil {
		return err
	}
	if v, err = github.until(isShown); err != nil {
		return err
	}
	s.eq("A .json file that turns out to be a diagram gets the button too", []any{v.State, len(github.frames())}, []any{"button", 0})

	// Nothing
	if err := choose("show", "nothing"); err != nil {
		return err
	}
	if !within(func() bool { v, err = github.look(); return err == nil && v == nil }) {
		s.ok("The button goes away with the setting", false, compact(v))
	}
	s.site.take()
	for _, name := range []string{"docs/map.pjpd.json", "graph.json"} {
		if err := github.load(blobPage + name); err != nil {
			return err
		}
		if err := github.staysEmpty("Set to nothing, the page of " + name + " shows nothing"); err != nil {
			return err
		}
	}
	s.eq("…and no file is read", s.rawHits(), []string{})

	// Back to the defaults; what is no setting does not get in the way
	if err := github.script("chrome.storage.sync.set({ settings: { show: 'loudly', corner: 7, width: '9' } })", nil); err != nil {
		return err
	}
	if v, err = github.until(isShown); err != nil {
		return err
	}
	s.eq("Stored values that do not exist count as the defaults", v.State, "button") // graph.json: a window by default, but for its content
	if err := github.script("chrome.storage.sync.clear()", nil); err != nil {
		return err
	}
	if err := github.load(blobPage + "docs/map.pjpd.json"); err != nil {
		return err
	}
	if v, err = github.untilReady(); err != nil {
		return err
	}
	s.eq("Without any settings the small window is back", []any{v.State, v.Box[2:]}, []any{"window", []int{480, 320}})

	// The toolbar button opens the same page
	popup, err := s.open("chrome-extension://" + s.id + "/options.html")
	if err != nil {
		return err
	}
	defer popup.close()
	var size struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if !within(func() bool {
		var there bool
		return s.evaluate(popup.session, 0, "!!settings", &there) == nil && there
	}) {
		return errors.New("the settings page did not read the settings")
	}
	for _, lang := range []string{"en", "ja"} {
		if err := s.evaluate(popup.session, 0, "settings.lang = "+js(lang)+"; render(); ({ width: document.body.offsetWidth, height: document.body.offsetHeight })", &size); err != nil {
			return err
		}
		s.ok("The settings page fits into a popup, which is 600px high at most, with room for other fonts ("+lang+")",
			size.Width >= 300 && size.Width <= 480 && size.Height <= 580, compact(size))
	}

	// The Chrome Web Store wants the extension itself to say what it looks at.
	for _, c := range []struct{ lang, address, policy string }{
		{"en", "address of each page you open on github.com", "https://github.com/pollenjp/pjpd/blob/main/extension/PRIVACY.md"},
		{"ja", "github.com で開いた各ページのアドレス", "https://github.com/pollenjp/pjpd/blob/main/extension/PRIVACY.ja.md"},
	} {
		var note string
		if err := s.evaluate(popup.session, 0, "settings.lang = "+js(c.lang)+"; render(); document.querySelector('.note a')?.click(); document.querySelector('.note').textContent", &note); err != nil {
			return err
		}
		s.ok("The settings page says that it looks at the addresses of pages ("+c.lang+")", strings.Contains(note, c.address), note)
		var tabs string
		s.ok("…and its link opens the privacy policy in a new tab ("+c.lang+")", within(func() bool {
			raw, err := s.b.Send("Target.getTargets", nil, "", replyTimeout)
			tabs = string(raw)
			return err == nil && strings.Contains(tabs, js(c.policy))
		}), tabs)
	}
	s.eq("The settings page has no errors, and its policy has nothing to block", append(options.complaints(), popup.complaints()...), []string{})
	return nil
}
