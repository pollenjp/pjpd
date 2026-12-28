package extension

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

// A visitor sees the description in one language only, and the store compares the languages. So they have the same headings and
// items, line by line, and each has the disclosure that the store asks for, with the policy in the same language at its end.
func TestStoreDescriptionsSayTheSame(t *testing.T) {
	listing := readText(t, "extension/store/listing.md")
	words := regexp.MustCompile(`(?m)^(- |).+$`)
	outline := ""
	for _, c := range []struct{ language, disclosure, policy string }{
		{"English", "WHAT IT READS, SENDS AND KEEPS", "PRIVACY.md"},
		{"Japanese", "読むもの・送るもの・保存するもの", "PRIVACY.ja.md"},
	} {
		_, rest, _ := strings.Cut(listing, "\n### Description in "+c.language+" (")
		_, rest, _ = strings.Cut(rest, "\n```text\n")
		text, _, _ := strings.Cut(rest, "\n```\n")
		_, disclosure, _ := strings.Cut(text, "\n\n"+c.disclosure+"\n")
		disclosure, _, _ = strings.Cut(disclosure, "\n\n")
		if strings.Count("\n"+disclosure, "\n- ") < 6 || !strings.HasSuffix(disclosure, "/extension/"+c.policy) { // the policy alone does not count
			t.Errorf("the description in %s has no part %q with what it reads, sends and keeps, and %s: %q", c.language, c.disclosure, c.policy, disclosure)
		}
		own := words.ReplaceAllString(text, "${1}…")
		if outline == "" {
			outline = own
		}
		if own != outline {
			t.Errorf("the description in %s has other headings or items than the first:\n%s\n\nthe first:\n%s", c.language, own, outline)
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

// A picture that listing.md does not name does not get into the store, and one that it names has to be there.
func TestStoreListingNamesEveryPicture(t *testing.T) {
	links := regexp.MustCompile(`\]\(([\w./-]+\.png)\)`).FindAllStringSubmatch(readText(t, "extension/store/listing.md"), -1)
	named := make([]string, 0, len(links))
	for _, m := range links {
		named = append(named, m[1])
	}
	slices.Sort(named)
	have := slices.DeleteFunc(files(t, filepath.Join(repoRoot(t), "extension", "store")), func(name string) bool { return filepath.Ext(name) != ".png" })
	if !slices.Equal(slices.Compact(named), have) {
		t.Errorf("listing.md names the pictures %v\nin extension/store are %v", named, have)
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
	screenshots := func(lang string) []string { return files(t, filepath.Join(repoRoot(t), "extension", "store", lang)) }
	for _, lang := range languages {
		names := screenshots(lang)
		if want := screenshots(languages[0]); len(names) < 1 || len(names) > 5 || !slices.Equal(names, want) {
			t.Errorf("the screenshots in %s are %v, want 1 to 5, the same as in %s: %v", lang, names, languages[0], want)
		}
		for _, name := range names {
			opaque(lang+"/"+name, 1280, 800)
			if lang != languages[0] && readText(t, "extension/store/"+lang+"/"+name) == readText(t, "extension/store/"+languages[0]+"/"+name) {
				t.Errorf("%s is the same picture in %s and in %s", name, lang, languages[0])
			}
		}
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
