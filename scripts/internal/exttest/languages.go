package exttest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// introduction is what a browser itself shows of the extension: in its list of extensions and at the button in its toolbar.
type introduction struct {
	Browser     string `json:"browser"` // the language of its own menus
	Name        string `json:"name"`
	Description string `json:"description"`
	Tooltip     string `json:"tooltip"`
}

// testLanguages: a browser introduces the extension in its own language, or in English if the extension does not have that one.
// It takes the texts once, when it loads the extension. So there is a browser for each language, one after the other.
func testLanguages(ctx context.Context, browserBin, folder, work string, out, log io.Writer) {
	_, _ = fmt.Fprintln(out, "# language of the browser")
	if runtime.GOOS != "linux" { // where cdp.Start can set it
		_, _ = fmt.Fprintln(out, "# skipped: the browser takes its language from the settings of the system")
		return
	}
	for _, c := range []struct{ browser, texts string }{{"ja", "ja"}, {"en-US", "en"}, {"fr", "en"}} {
		s := &suite{out: out}
		name := "A browser in " + c.browser + " shows the name, the description and the tooltip of the extension, the last two in " + c.texts
		want, err := introductionIn(folder, c.texts)
		want.Browser = c.browser
		var got introduction
		if err == nil {
			got, err = s.introductionBy(ctx, browserBin, folder, filepath.Join(work, "profile-"+c.browser), log, "--lang="+c.browser)
		}
		if err != nil {
			s.ok(name, false, err)
			continue
		}
		s.eq(name, got, want)
	}
}

// introductionBy is what a browser that is started with flags shows.
func (s *suite) introductionBy(ctx context.Context, browserBin, folder, profile string, log io.Writer, flags ...string) (introduction, error) {
	var got introduction
	if err := s.start(ctx, browserBin, folder, profile, log, flags...); err != nil {
		return got, err
	}
	defer s.b.Close()
	p, err := s.open("chrome-extension://" + s.id + "/options.html")
	if err != nil {
		return got, err
	}
	err = s.evaluate(p.session, 0, `(async ({ name, description }) => ({ name, description, browser: chrome.i18n.getUILanguage(), tooltip: await chrome.action.getTitle({}) }))(chrome.runtime.getManifest())`, &got)
	return got, err
}

// introductionIn is what the files of the extension say in the language lang.
func introductionIn(folder, lang string) (introduction, error) {
	want := introduction{Name: "pJPD for GitHub"} // the same in every language
	raw, err := os.ReadFile(filepath.Join(folder, "_locales", lang, "messages.json"))
	if err != nil {
		return want, err
	}
	var texts struct {
		Description struct {
			Message string `json:"message"`
		} `json:"description"`
		ActionTitle struct {
			Message string `json:"message"`
		} `json:"actionTitle"`
	}
	err = json.Unmarshal(raw, &texts)
	want.Description, want.Tooltip = texts.Description.Message, texts.ActionTitle.Message
	return want, err
}
