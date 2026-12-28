package extension

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// readText returns a file of the repository as text.
func readText(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The fields of the dashboard cut off or refuse what is too long. In listing.md the limit stands before the text.
func TestStoreTextsFitTheirFields(t *testing.T) {
	listing := readText(t, "extension/store/listing.md")
	texts := regexp.MustCompile("(?s)\\(up to ([\\d,]+) characters\\).*?\n```text\n(.*?)\n```\n").FindAllStringSubmatch(listing, -1)
	if limits := strings.Count(listing, " characters)"); limits == 0 || len(texts) != limits {
		t.Fatalf("listing.md has %d limits, and a text after %d of them", limits, len(texts))
	}
	for _, m := range texts {
		limit, err := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
		if err != nil {
			t.Fatal(err)
		}
		if n := utf8.RuneCountInString(m[2]); n > limit {
			t.Errorf("%d characters, the field takes %d: %.60s…", n, limit, m[2])
		}
	}
	folder, m, _ := build(t)
	for _, lang := range languages {
		said := messages(t, folder, lang)
		length := func(value string) int {
			return utf8.RuneCountInString(mark.ReplaceAllStringFunc(value, func(m string) string { return said[mark.FindStringSubmatch(m)[1]] }))
		}
		if n := length(m.Name); n == 0 || n > 75 {
			t.Errorf("%s: the name in the manifest has %d characters, Chrome takes 1 to 75", lang, n)
		}
		if n := length(m.Description); n == 0 || n > 132 {
			t.Errorf("%s: the description in the manifest has %d characters, the store takes 1 to 132", lang, n)
		}
	}
}

// The store holds addresses of files of this repository, first of all that of the privacy policy. They break when a file moves.
func TestStoreLinksLeadToFiles(t *testing.T) {
	links := regexp.MustCompile(`https://github\.com/pollenjp/pjpd/(?:blob|tree|commits)/main/([\w./-]*\w)`)
	for _, page := range []string{"extension/store/listing.md", "extension/PRIVACY.md", "extension/PRIVACY.ja.md", "extension/options.js"} {
		found := links.FindAllStringSubmatch(readText(t, page), -1)
		if len(found) == 0 {
			t.Errorf("%s: found no link into the repository", page)
		}
		for _, m := range found {
			if _, err := os.Stat(filepath.Join(repoRoot(t), filepath.FromSlash(m[1]))); err != nil {
				t.Errorf("%s: %s: %v", page, m[0], err)
			}
		}
	}
}

// What the store takes: https://developer.chrome.com/docs/webstore/images
func TestStoreImages(t *testing.T) {
	picture := func(name string) image.Image {
		t.Helper()
		f, err := os.Open(filepath.Join(repoRoot(t), "extension", "store", name))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		img, err := png.Decode(f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return img
	}
	opaque := func(name string, width, height int) {
		t.Helper()
		img := picture(name)
		if got := img.Bounds().Size(); got != image.Pt(width, height) {
			t.Errorf("%s is %v, want %d x %d", name, got, width, height)
		}
		if img.ColorModel() != color.RGBAModel { // that of a PNG with 24 bits for a pixel
			t.Errorf("%s has an alpha channel or a palette", name)
		}
	}
	screenshots, err := filepath.Glob(filepath.Join(repoRoot(t), "extension", "store", "screenshot-*.png"))
	if err != nil || len(screenshots) < 1 || len(screenshots) > 5 {
		t.Errorf("%d screenshots, want 1 to 5 (%v)", len(screenshots), err)
	}
	for _, file := range screenshots {
		opaque(filepath.Base(file), 1280, 800)
	}
	opaque("promo-small.png", 440, 280)

	icon := picture("icon-128.png")
	if got := icon.Bounds().Size(); got != image.Pt(128, 128) {
		t.Errorf("icon-128.png is %v, want 128 x 128", got)
	}
	var drawn image.Rectangle
	for y := range 128 {
		for x := range 128 {
			if _, _, _, a := icon.At(x, y).RGBA(); a > 0x7fff {
				drawn = drawn.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if want := image.Rect(16, 16, 112, 112); drawn != want {
		t.Errorf("the drawing in icon-128.png fills %v, want %v", drawn, want)
	}
}
