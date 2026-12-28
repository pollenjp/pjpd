package exttest

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/pollenjp/pjpd/scripts/internal/cdp"
	"github.com/pollenjp/pjpd/scripts/internal/extension"
)

// The screenshots show the extension at work, in the order in which the store shows them. They are what the browser draws:
// nothing is painted over or put together afterwards. The page in the store has them in each of its languages: the same
// views, of the examples in that language, in a browser of that language.
const screenshotWidth, screenshotHeight = 1280, 800

var screenshotLanguages = []struct {
	folder  string
	browser string
	example string // what the names of the examples in this language end in
}{
	{folder: "en", browser: "en-US"},
	{folder: "ja", browser: "ja", example: ".ja"},
}

var screenshots = []struct {
	file     string
	example  string         // whose page on GitHub is open, or "" for the settings of the extension
	settings map[string]any // what the viewer has chosen there
	dark     bool           // the theme of the system
	act      func(*page) error
}{
	{file: "screenshot-1-window.png", example: "uml-state-deployment"},
	{file: "screenshot-2-editor.png", example: "ecommerce-layers", act: func(p *page) error {
		if err := p.spread(); err != nil {
			return err
		}
		if err := p.hold(p.frame, "cv", func() ([2]float64, error) { return p.spot("order") }); err != nil {
			return err
		}
		return errors.Join(p.release(), p.pressInPJPD("foldEdit", "bFit"))
	}},
	{file: "screenshot-3-dark.png", example: "k8s-platform", dark: true, settings: map[string]any{"theme": "dark", "width": 640, "height": 420}},
	{file: "screenshot-4-steps.png", example: "uml-swimlane-order", act: func(p *page) error {
		return errors.Join(p.spread(), p.pressInPJPD("legendClose", "foldEdit", "stepNext", "stepNext", "stepNext", "stepNext", "bFit"))
	}},
	{file: "screenshot-5-settings.png"},
}

// Pictures writes the pictures for the page of the extension in the Chrome Web Store into dir: the screenshots, taken on the
// real GitHub by browsers that are not signed in, and the icon and the small promotional picture, drawn from their sources.
// Each has a browser of its own, so that the settings of one do not reach another.
func Pictures(ctx context.Context, browserBin, work, repoRoot, dir string, log io.Writer) error {
	folder, err := extension.Build(repoRoot, filepath.Join(work, "extension"))
	if err != nil {
		return err
	}
	icon, err := os.ReadFile(filepath.Join(repoRoot, "app", "crates", "pjpd-app", "icons", "icon.png"))
	if err != nil {
		return err
	}
	promo, err := os.ReadFile(filepath.Join(dir, "promo-small.svg"))
	if err != nil {
		return err
	}

	type job struct {
		file string
		take func(*suite) (image.Image, error)
	}
	jobs := make([]job, 0, len(screenshotLanguages)*len(screenshots)+2)
	for _, lang := range screenshotLanguages {
		for _, shot := range screenshots {
			jobs = append(jobs, job{filepath.Join(lang.folder, shot.file), func(s *suite) (image.Image, error) {
				if shot.example == "" {
					return s.settingsPage(lang.browser)
				}
				return s.filePage(shot.example+lang.example, lang.browser, shot.settings, shot.dark, shot.act)
			}})
		}
	}
	jobs = append(jobs,
		// The store wants the drawing of a square icon 96 pixels wide in the middle of 128. In icon.png it is 450 of 512 wide.
		job{"icon-128.png", func(s *suite) (image.Image, error) { return s.drawing("image/png", icon, 110, 128, 128) }},
		job{"promo-small.png", func(s *suite) (image.Image, error) { return s.drawing("image/svg+xml", promo, 440, 440, 280) }},
	)

	take := func(j job) error {
		s := &suite{out: io.Discard}
		if err := s.start(ctx, browserBin, folder, filepath.Join(work, j.file), log); err != nil {
			return err
		}
		defer s.b.Close()
		img, err := j.take(s)
		if err != nil {
			return err
		}
		return writePNG(filepath.Join(dir, j.file), img)
	}
	failed := make([]error, len(jobs))
	var all sync.WaitGroup
	turns := make(chan struct{}, 2) // so many browsers at a time: each draws with all of the processor
	for i, j := range jobs {
		all.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			if err := take(j); err != nil {
				failed[i] = fmt.Errorf("%s: %w", j.file, err)
			}
		})
	}
	all.Wait()
	return errors.Join(failed...)
}

// filePage is the page of an example on GitHub in a browser of the language lang, once its diagram is there and act is done.
func (s *suite) filePage(example, lang string, settings map[string]any, dark bool, act func(*page) error) (image.Image, error) {
	p, err := s.open("chrome-extension://" + s.id + "/options.html")
	if err != nil {
		return nil, err
	}
	if err := p.speak(lang); err != nil {
		return nil, err
	}
	chosen, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	if err := s.evaluate(p.session, 0, "writeSettings(cleanSettings("+string(chosen)+"))", nil); err != nil {
		return nil, err
	}
	if dark {
		if _, err := s.b.Send("Emulation.setEmulatedMedia", map[string]any{
			"features": []map[string]string{{"name": "prefers-color-scheme", "value": "dark"}},
		}, p.session, replyTimeout); err != nil {
			return nil, err
		}
	}
	if err := p.size(screenshotWidth, screenshotHeight, 1); err != nil {
		return nil, err
	}
	// The diagram is all that has to be there. GitHub's page goes on loading things that nobody sees, at times for long.
	if _, err := s.b.Send("Page.navigate", map[string]any{"url": "https://github.com/pollenjp/pjpd/blob/main/examples/" + example + ".pjpd.json"}, p.session, replyTimeout); err != nil {
		return nil, err
	}
	for range 5 { // the real GitHub, on a busy computer, takes its time
		if _, err = p.untilReady(); err == nil {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	const inPlace = `(raw => !!raw && Math.round(preview.dialog.getBoundingClientRect().top - raw.getBoundingClientRect().bottom) === 12)(document.querySelector('[data-testid="raw-button"]'))`
	if err := p.wait(p.script, inPlace, "the window below GitHub's file buttons"); err != nil {
		return nil, err
	}
	if act != nil {
		if err := act(p); err != nil {
			return nil, err
		}
	}
	return p.picture(screenshotWidth, screenshotHeight)
}

// settingsPage is the settings of the extension in a browser of the language lang. They are as narrow as a popup, so that a
// closer look fills the picture.
func (s *suite) settingsPage(lang string) (image.Image, error) {
	const height = 600 // of a popup, at most
	p, err := s.open("about:blank")
	if err != nil {
		return nil, err
	}
	if err := p.speak(lang); err != nil {
		return nil, err
	}
	if err := p.size(height*screenshotWidth/screenshotHeight, height, screenshotHeight/float64(height)); err != nil {
		return nil, err
	}
	if err := p.load("chrome-extension://" + s.id + "/options.html"); err != nil {
		return nil, err
	}
	inPage := func(expr string, out any) error { return s.evaluate(p.session, 0, expr, out) }
	if err := p.wait(inPage, "document.querySelector('.note a').textContent !== '' && !!document.querySelector('[name=show]:checked')", "the settings"); err != nil {
		return nil, err
	}
	return p.picture(screenshotWidth, screenshotHeight)
}

// drawing is an image across pixels wide in the middle of a picture without a background.
func (s *suite) drawing(mime string, data []byte, across, width, height int) (image.Image, error) {
	p, err := s.open("about:blank")
	if err != nil {
		return nil, err
	}
	if err := p.size(width, height, 1); err != nil {
		return nil, err
	}
	if _, err := s.b.Send("Emulation.setDefaultBackgroundColorOverride", map[string]any{"color": map[string]int{"r": 0, "g": 0, "b": 0, "a": 0}}, p.session, replyTimeout); err != nil {
		return nil, err
	}
	html := fmt.Sprintf(`<!doctype html><body style="display:grid;place-items:center;height:100vh;margin:0"><img style="width:%dpx" src="data:%s;base64,%s">`,
		across, mime, base64.StdEncoding.EncodeToString(data))
	if err := p.load("data:text/html;base64," + base64.StdEncoding.EncodeToString([]byte(html))); err != nil {
		return nil, err
	}
	return p.picture(width, height)
}

func (p *page) size(width, height int, scale float64) error {
	_, err := p.s.b.Send("Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": scale, "mobile": false}, p.session, replyTimeout)
	return err
}

// spread opens the full view with a click on the diagram.
func (p *page) spread() error {
	if err := p.press(".cover"); err != nil {
		return err
	}
	return p.inEditor()
}

// pressInPJPD presses buttons of pJPD, named by their ids, one after the other.
func (p *page) pressInPJPD(buttons ...string) error {
	for _, id := range buttons {
		if err := p.frame("document.getElementById("+js(id)+").click()", nil); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
	}
	return nil
}

// wait waits until cond holds where run evaluates it. what: the thing that would be missing in the picture.
func (p *page) wait(run func(string, any) error, cond, what string) error {
	var err error
	if within(func() bool {
		var ok bool
		err = run(cond, &ok)
		return err == nil && ok
	}) {
		return nil
	}
	return errors.Join(fmt.Errorf("%s never came", what), err)
}

// still waits until nothing in the page has changed for a second and all its images and fonts are there.
const still = `new Promise(done => {
  let timer;
  const wait = () => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      if (document.fonts.status !== 'loaded' || [...document.images].some(i => !i.complete)) return wait();
      changes.disconnect();
      done();
    }, 1000);
  };
  const changes = new MutationObserver(wait);
  changes.observe(document, { subtree: true, childList: true, attributes: true, characterData: true });
  wait();
})`

// picture is what the tab shows once everything in it has been drawn.
func (p *page) picture(width, height int) (image.Image, error) {
	if err := p.s.evaluate(p.session, 0, still, nil); err != nil {
		return nil, fmt.Errorf("the page never came to rest: %w", err)
	}
	raw, err := p.s.b.Send("Page.captureScreenshot", map[string]any{"format": "png"}, p.session, replyTimeout)
	if err != nil {
		return nil, err
	}
	var shot struct {
		Data []byte `json:"data"` // base64
	}
	if err := json.Unmarshal(raw, &shot); err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(shot.Data))
	if err != nil {
		return nil, err
	}
	if got := img.Bounds().Size(); got != image.Pt(width, height) {
		return nil, fmt.Errorf("the picture is %v, want %d x %d", got, width, height)
	}
	return img, nil
}

// writePNG writes a picture as small as it gets, and without an alpha channel if nothing in it shows through.
func writePNG(file string, img image.Image) error {
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		return err
	}
	return os.WriteFile(file, out.Bytes(), 0o600)
}

// RunPictures executes the CLI entrypoint for `go tool make-store-images`.
func RunPictures(ctx context.Context, args []string, repoRoot string, stdout, stderr io.Writer) int {
	if !cdp.PipeSupported {
		_, _ = fmt.Fprintln(stderr, "make-store-images works on Linux and macOS only (--remote-debugging-pipe requires unix fd 3/4)")
		return 1
	}
	return withBrowser(ctx, "make-store-images", args, repoRoot, stdout, stderr, func(browserBin, work, repoRoot string) int {
		dir := filepath.Join(repoRoot, "extension", "store")
		if err := Pictures(ctx, browserBin, work, repoRoot, dir, io.Discard); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
		_, _ = fmt.Fprintln(stdout, dir)
		return 0
	})
}
