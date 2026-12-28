package exttest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/pollenjp/pjpd/scripts/internal/cdp"
)

const (
	replyTimeout = 15 * time.Second
	waitTimeout  = 8 * time.Second
)

// suite is one run: a browser with the extension in it, the stand-in for GitHub, and the results so far.
type suite struct {
	b    *cdp.Browser
	site *standIn
	id   string // of the extension, as in chrome-extension://<id>/
	out  io.Writer
}

func (s *suite) ok(name string, cond bool, detail any) {
	if cond {
		_, _ = fmt.Fprintln(s.out, "ok - "+name)
		return
	}
	_, _ = fmt.Fprintf(s.out, "not ok - %s :: %v\n", name, detail)
}

// eq compares got and want as JSON, so that a value from the browser and one written here compare as they look.
func (s *suite) eq(name string, got, want any) {
	g, w := compact(got), compact(want)
	s.ok(name, g == w, "got "+g+", want "+w)
}

func compact(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	var plain any
	if err := json.Unmarshal(raw, &plain); err != nil {
		return err.Error()
	}
	raw, err = json.Marshal(plain)
	if err != nil {
		return err.Error()
	}
	return string(raw)
}

// page is a tab.
type page struct {
	s               *suite
	target, session string
	at              [2]float64 // where the pointer is, while the mouse button is held
}

// open opens url in a new tab and waits until it has loaded.
func (s *suite) open(url string) (*page, error) {
	raw, err := s.b.Send("Target.createTarget", map[string]any{"url": "about:blank"}, "", replyTimeout)
	if err != nil {
		return nil, err
	}
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := json.Unmarshal(raw, &target); err != nil {
		return nil, err
	}
	raw, err = s.b.Send("Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, "", replyTimeout)
	if err != nil {
		return nil, err
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &attached); err != nil {
		return nil, err
	}
	p := &page{s: s, target: target.TargetID, session: attached.SessionID}
	if err := p.speak("en-US"); err != nil {
		return nil, err
	}
	for _, method := range []string{"Page.enable", "Runtime.enable", "Log.enable"} {
		if _, err := s.b.Send(method, nil, p.session, replyTimeout); err != nil {
			return nil, err
		}
	}
	if _, err := s.b.Send("Target.setAutoAttach", map[string]any{
		"autoAttach": true, "waitForDebuggerOnStart": false, "flatten": true,
	}, p.session, replyTimeout); err != nil {
		return nil, err
	}
	return p, p.load(url)
}

// speak makes lang the language of the browser for this tab, from the next page on.
func (p *page) speak(lang string) error {
	var agent string
	if err := p.s.evaluate(p.session, 0, "navigator.userAgent", &agent); err != nil {
		return err
	}
	_, err := p.s.b.Send("Emulation.setUserAgentOverride", map[string]any{"userAgent": agent, "acceptLanguage": lang}, p.session, replyTimeout)
	return err
}

// load goes to url the ordinary way, with a new document.
func (p *page) load(url string) error {
	since := p.s.b.Mark()
	if _, err := p.s.b.Send("Page.navigate", map[string]any{"url": url}, p.session, replyTimeout); err != nil {
		return err
	}
	if p.s.b.WaitEvent(func(m cdp.Msg) bool {
		return m.Method == "Page.loadEventFired" && m.SessionID == p.session
	}, replyTimeout, since) == nil {
		return errors.New("page did not load: " + url)
	}
	return nil
}

func (p *page) close() {
	_, _ = p.s.b.Send("Target.closeTarget", map[string]any{"targetId": p.target}, "", replyTimeout)
}

// front makes it the tab that the viewer has in front.
func (p *page) front() error {
	_, err := p.s.b.Send("Page.bringToFront", nil, p.session, replyTimeout)
	return err
}

// evaluate runs expr in a session (a promise is awaited) and puts its value into out. world: the context, or 0 for the page's own.
func (s *suite) evaluate(session string, world int, expr string, out any) error {
	params := map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true, "userGesture": true}
	if world != 0 {
		params["contextId"] = world
	}
	raw, err := s.b.Send("Runtime.evaluate", params, session, replyTimeout)
	if err != nil {
		return err
	}
	var reply struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return err
	}
	if e := reply.ExceptionDetails; e != nil {
		return fmt.Errorf("%s %s", e.Text, e.Exception.Description)
	}
	if out == nil {
		return nil
	}
	if len(reply.Result.Value) == 0 {
		return fmt.Errorf("no value from %.80s", expr)
	}
	return json.Unmarshal(reply.Result.Value, out)
}

// world is the context of the content script in the document that the tab shows, or 0.
func (p *page) world() int {
	type created struct {
		Context struct {
			ID      int    `json:"id"`
			Origin  string `json:"origin"`
			AuxData struct {
				FrameID string `json:"frameId"`
				Type    string `json:"type"`
			} `json:"auxData"`
		} `json:"context"`
	}
	id := 0
	for _, m := range p.s.b.Events(p.session) {
		switch m.Method {
		case "Runtime.executionContextsCleared":
			id = 0
		case "Runtime.executionContextCreated":
			var c created
			if json.Unmarshal(m.Params, &c) == nil && c.Context.AuxData.FrameID == p.target &&
				c.Context.AuxData.Type == "isolated" && strings.HasPrefix(c.Context.Origin, "chrome-extension://"+p.s.id) {
				id = c.Context.ID
			}
		}
	}
	return id
}

// script evaluates expr where the content script runs, with its variables and functions in reach.
func (p *page) script(expr string, out any) error {
	world := 0
	if !within(func() bool { world = p.world(); return world != 0 }) {
		return errors.New("the content script did not run")
	}
	return p.s.evaluate(p.session, world, expr, out)
}

// frames are the sessions of the frames of the tab that run in a process of their own, the latest last.
func (p *page) frames() []string {
	var open []string
	for _, m := range p.s.b.Events(p.session) {
		var e struct {
			SessionID  string `json:"sessionId"`
			TargetInfo struct {
				Type string `json:"type"`
			} `json:"targetInfo"`
		}
		if json.Unmarshal(m.Params, &e) != nil {
			continue
		}
		switch m.Method {
		case "Target.attachedToTarget":
			if e.TargetInfo.Type == "iframe" {
				open = append(open, e.SessionID)
			}
		case "Target.detachedFromTarget":
			open = slices.DeleteFunc(open, func(s string) bool { return s == e.SessionID })
		}
	}
	return open
}

// frame evaluates expr in the frame with pJPD.
func (p *page) frame(expr string, out any) error {
	open := p.frames()
	if len(open) == 0 {
		return errors.New("no frame")
	}
	return p.s.evaluate(open[len(open)-1], 0, expr, out)
}

// within tries cond until it holds or the time is up.
func within(cond func() bool) bool {
	for deadline := time.Now().Add(waitTimeout); ; time.Sleep(25 * time.Millisecond) {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// ---- What the viewer sees and does ----

// shown is what the extension shows on a page; nil when it shows nothing.
type shown struct {
	State   string   `json:"state"`   // window, button or full
	Box     [4]int   `json:"box"`     // left, top, width, height
	Repo    string   `json:"repo"`    // of the file, in the bar
	Name    string   `json:"name"`    // of the file, in the bar
	Buttons []string `json:"buttons"` // that can be seen
	Message string   `json:"message"` // in place of the diagram
	Edited  string   `json:"edited"`  // the mark that says so
	Saving  string   `json:"saving"`  // the sentence that says that nothing is saved
	Ready   bool     `json:"ready"`   // pJPD has said that the diagram is there
	Frame   bool     `json:"frame"`   // pJPD's frame can be seen
}

const lookScript = `(() => {
  if (!preview) return null;
  const seen = e => !!e && e.checkVisibility({ visibilityProperty: true }) && e.getBoundingClientRect().width > 0;
  const q = s => preview.root.querySelector(s), said = s => (seen(q(s)) ? q(s).textContent : ''), r = preview.dialog.getBoundingClientRect();
  return {
    state: preview.state, box: [r.left, r.top, r.width, r.height].map(Math.round), repo: said('.repo'), name: said('.name'),
    buttons: [...preview.root.querySelectorAll('button')].filter(seen).map(b => b.className),
    message: said('.message'), edited: said('.edited'), saving: said('.saving'), ready: preview.ready, frame: seen(preview.frame),
  };
})()`

func (p *page) look() (*shown, error) {
	var v *shown
	err := p.script(lookScript, &v)
	return v, err
}

// until looks again and again until cond holds and returns the last look.
func (p *page) until(cond func(*shown) bool) (*shown, error) {
	var last *shown
	var err error
	if !within(func() bool {
		last, err = p.look()
		return err == nil && cond(last)
	}) && err == nil {
		err = fmt.Errorf("it never came: %s", compact(last))
	}
	return last, err
}

func (p *page) untilReady() (*shown, error) {
	return p.until(func(v *shown) bool { return v != nil && v.Ready })
}

func (p *page) mouse(kind string, x, y float64, more map[string]any) error {
	params := map[string]any{"type": kind, "x": x, "y": y}
	for k, v := range more {
		params[k] = v
	}
	_, err := p.s.b.Send("Input.dispatchMouseEvent", params, p.session, replyTimeout)
	return err
}

// press clicks in the middle of the part of the extension that sel names, wherever it has moved to by then. If that part moves
// away while the mouse button is down, the browser makes no click of it, and press says so. While the small window still moves by
// itself (Preview.place), a test has to wait until it stands still.
func (p *page) press(sel string) error {
	part := "preview.root.querySelector(" + js(sel) + ")"
	middle := func() ([2]float64, error) {
		var at [2]float64
		err := p.script("(r => [r.left + r.width / 2, r.top + r.height / 2])("+part+".getBoundingClientRect())", &at)
		return at, err
	}
	if err := p.script("globalThis.clicked = false; "+part+".addEventListener('click', () => { globalThis.clicked = true; }, { once: true })", nil); err != nil {
		return fmt.Errorf("%s: %w", sel, err)
	}
	if err := p.hold(p.script, part, middle); err != nil {
		return fmt.Errorf("%s: %w", sel, err)
	}
	if err := p.release(); err != nil {
		return err
	}
	var clicked bool
	var err error
	within(func() bool { err = p.script("globalThis.clicked", &clicked); return err != nil || clicked })
	if clicked {
		return nil
	}
	now, gone := middle()
	return errors.Join(fmt.Errorf("%s was pressed at %v and released there, but not clicked: it is at %v now", sel, p.at, now), err, gone)
}

// hold presses the mouse button on the element that target names, where run evaluates it, at the place that where tells.
// Right after the window has changed, the browser can still send the mouse to what was there before, on a busy machine even
// between a movement and the press. So it tries again until the element has heard of the press.
func (p *page) hold(run func(string, any) error, target string, where func() ([2]float64, error)) error {
	if err := run("globalThis.held = false; "+target+".addEventListener('pointerdown', () => { globalThis.held = true; }, { once: true })", nil); err != nil {
		return err
	}
	var err error
	try := func() (held bool) {
		if p.at, err = where(); err != nil {
			return false
		}
		if err = p.mouse("mouseMoved", p.at[0], p.at[1], nil); err != nil {
			return false
		}
		if err = p.mouse("mousePressed", p.at[0], p.at[1], map[string]any{"button": "left", "buttons": 1, "clickCount": 1}); err != nil {
			return false
		}
		for range 10 {
			if err = run("globalThis.held", &held); err != nil || held {
				return held
			}
			time.Sleep(20 * time.Millisecond)
		}
		err = p.release()
		return false
	}
	if within(try) {
		return nil
	}
	return errors.Join(errors.New("the mouse never got there"), err)
}

// release lets the mouse button go where the pointer is.
func (p *page) release() error {
	return p.mouse("mouseReleased", p.at[0], p.at[1], map[string]any{"button": "left", "buttons": 0, "clickCount": 1})
}

// drag moves the pointer by dx and dy with the button held and lets it go.
func (p *page) drag(dx, dy float64) error {
	from := p.at
	for i := 1; i <= 4; i++ {
		f := float64(i) / 4
		p.at = [2]float64{from[0] + dx*f, from[1] + dy*f}
		if err := p.mouse("mouseMoved", p.at[0], p.at[1], map[string]any{"button": "left", "buttons": 1}); err != nil {
			return err
		}
	}
	return p.release()
}

// inEditor waits until the full view has settled: the editor has the keyboard and the diagram is fitted into it.
func (p *page) inEditor() error {
	var now struct {
		View   string `json:"view"`
		Focus  bool   `json:"focus"`
		Fitted bool   `json:"fitted"`
	}
	var err error
	if within(func() bool {
		err = p.frame(`(() => { const before = JSON.stringify(view); fit(); return { view: document.documentElement.dataset.embed, focus: document.hasFocus(), fitted: JSON.stringify(view) === before }; })()`, &now)
		return err == nil && now.View == "editor" && now.Focus && now.Fitted
	}) {
		return nil
	}
	return errors.Join(fmt.Errorf("the editor never settled: %s", compact(now)), err)
}

// spot is where the middle of a node is on the page, in the full view.
func (p *page) spot(node string) ([2]float64, error) {
	var in, frame [2]float64
	if err := p.frame(`(() => { const n = nodeById(`+js(node)+`), r = cv.getBoundingClientRect(); return [(n.x + n.w / 2 - view.x) * view.k + r.left, (n.y + n.h / 2 - view.y) * view.k + r.top]; })()`, &in); err != nil {
		return in, err
	}
	err := p.script("(r => [r.left, r.top])(preview.frame.getBoundingClientRect())", &frame)
	return [2]float64{in[0] + frame[0], in[1] + frame[1]}, err
}

// complaints are the errors that the browser has logged for the tab: exceptions, and what a policy has blocked.
func (p *page) complaints() []string {
	out := []string{}
	for _, m := range p.s.b.Events(p.session) {
		if m.Method == "Runtime.exceptionThrown" || (m.Method == "Log.entryAdded" && strings.Contains(string(m.Params), "Content Security Policy")) {
			out = append(out, string(m.Params))
		}
	}
	return out
}

// paste presses Ctrl+V in what has the keyboard.
func (p *page) paste() error {
	_, err := p.s.b.Send("Input.dispatchKeyEvent", map[string]any{
		"type": "keyDown", "key": "v", "code": "KeyV", "windowsVirtualKeyCode": 86, "modifiers": 2, "commands": []string{"paste"},
	}, p.session, replyTimeout)
	return err
}

var keyCodes = map[string]int{"Escape": 27, "Tab": 9, "Enter": 13}

func (p *page) key(name string) error {
	code, text := keyCodes[name], ""
	if code == 0 {
		code, text = int(strings.ToUpper(name)[0]), name
	}
	for _, kind := range []string{"keyDown", "keyUp"} {
		params := map[string]any{"type": kind, "key": name, "windowsVirtualKeyCode": code, "nativeVirtualKeyCode": code}
		if kind == "keyDown" && text != "" {
			params["text"] = text
		}
		if _, err := p.s.b.Send("Input.dispatchKeyEvent", params, p.session, replyTimeout); err != nil {
			return err
		}
	}
	return nil
}
