package extension

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// languages are those of the extension, the default first.
var languages = []string{"en", "ja"}

type manifest struct {
	ManifestVersion int               `json:"manifest_version"`
	Name            string            `json:"name"`
	Version         string            `json:"version"`
	Description     string            `json:"description"`
	DefaultLocale   string            `json:"default_locale"`
	Icons           map[string]string `json:"icons"`
	Permissions     []string          `json:"permissions"`
	ContentScripts  []struct {
		Matches   []string `json:"matches"`
		JS        []string `json:"js"`
		CSS       []string `json:"css"`
		AllFrames bool     `json:"all_frames"`
	} `json:"content_scripts"`
	WebAccessibleResources []struct {
		Resources []string `json:"resources"`
		Matches   []string `json:"matches"`
	} `json:"web_accessible_resources"`
	Sandbox struct {
		Pages []string `json:"pages"`
	} `json:"sandbox"`
	ContentSecurityPolicy struct {
		ExtensionPages string `json:"extension_pages"`
		Sandbox        string `json:"sandbox"`
	} `json:"content_security_policy"`
	OptionsUI struct {
		Page string `json:"page"`
	} `json:"options_ui"`
	Action struct {
		DefaultPopup string `json:"default_popup"`
	} `json:"action"`
}

func build(t *testing.T) (string, manifest, map[string]json.RawMessage) {
	t.Helper()
	out, err := Build(repoRoot(t), filepath.Join(t.TempDir(), "ext"))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("manifest.json: %v", err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	return out, m, keys
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		out = append(out, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func TestBuildHoldsEveryFileItNames(t *testing.T) {
	out, m, _ := build(t)
	have := files(t, out)

	named := []string{"manifest.json", "LICENSE", m.OptionsUI.Page, m.Action.DefaultPopup}
	for _, icon := range m.Icons {
		named = append(named, icon)
	}
	for _, cs := range m.ContentScripts {
		named = append(named, cs.JS...)
		named = append(named, cs.CSS...)
	}
	for _, war := range m.WebAccessibleResources {
		named = append(named, war.Resources...)
	}
	named = append(named, m.Sandbox.Pages...)
	for _, lang := range languages {
		named = append(named, "_locales/"+lang+"/messages.json")
	}
	options, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(m.OptionsUI.Page)))
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range regexp.MustCompile(`(?:src|href)="([^"]+)"`).FindAllSubmatch(options, -1) {
		named = append(named, string(ref[1]))
	}

	slices.Sort(named)
	named = slices.Compact(named)
	if !slices.Equal(have, named) {
		t.Fatalf("files in the folder = %v\nfiles that something names = %v", have, named)
	}
}

func TestBuildCarriesTheEditorUnchanged(t *testing.T) {
	out, m, _ := build(t)
	if len(m.Sandbox.Pages) != 1 {
		t.Fatalf("sandbox.pages = %v, want one page", m.Sandbox.Pages)
	}
	got, err := os.ReadFile(filepath.Join(out, m.Sandbox.Pages[0]))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(repoRoot(t), "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from index.html", m.Sandbox.Pages[0])
	}
}

func TestBuildTakesTheVersionOfTheDesktopApp(t *testing.T) {
	_, m, _ := build(t)
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "app", "crates", "pjpd-app", "tauri.conf.json"))
	if err != nil {
		t.Fatal(err)
	}
	var app struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &app); err != nil {
		t.Fatal(err)
	}
	if m.Version != app.Version {
		t.Fatalf("version = %q, want %q", m.Version, app.Version)
	}
}

// Loading extension/ itself would give an extension without the page. Chrome refuses a manifest whose version is no version.
func TestSourceManifestDoesNotLoad(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "extension", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != versionMark {
		t.Fatalf("version in extension/manifest.json = %q, want the placeholder %q", m.Version, versionMark)
	}
}

// What the extension may do. A new permission, another site or a looser policy has to be put here on purpose.
func TestManifestAllowsNoMoreThanItNeeds(t *testing.T) {
	_, m, keys := build(t)
	if m.ManifestVersion != 3 {
		t.Errorf("manifest_version = %d, want 3", m.ManifestVersion)
	}
	if !slices.Equal(m.Permissions, []string{"storage"}) {
		t.Errorf("permissions = %v, want only storage", m.Permissions)
	}
	github := []string{"https://github.com/*"}
	if len(m.ContentScripts) != 1 || !slices.Equal(m.ContentScripts[0].Matches, github) || m.ContentScripts[0].AllFrames {
		t.Errorf("content_scripts = %+v, want one, in the top frame of %v", m.ContentScripts, github)
	}
	if len(m.WebAccessibleResources) != 1 || !slices.Equal(m.WebAccessibleResources[0].Matches, github) ||
		!slices.Equal(m.WebAccessibleResources[0].Resources, m.Sandbox.Pages) {
		t.Errorf("web_accessible_resources = %+v, want the sandboxed page %v for %v", m.WebAccessibleResources, m.Sandbox.Pages, github)
	}

	wantKeys := []string{
		"action", "content_scripts", "content_security_policy", "default_locale", "description", "homepage_url", "icons",
		"manifest_version", "minimum_chrome_version", "name", "options_ui", "permissions", "sandbox", "version",
		"web_accessible_resources",
	}
	got := make([]string, 0, len(keys))
	for k := range keys {
		got = append(got, k)
	}
	slices.Sort(got)
	if !slices.Equal(got, wantKeys) {
		t.Errorf("manifest keys = %v, want %v (no host_permissions, background, externally_connectable, …)", got, wantKeys)
	}

	wantSandbox := "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox allow-modals allow-downloads; " +
		"default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; " +
		"connect-src https://raw.githubusercontent.com; base-uri 'none'; form-action 'none'"
	if m.ContentSecurityPolicy.Sandbox != wantSandbox {
		t.Errorf("sandbox policy = %q, want %q", m.ContentSecurityPolicy.Sandbox, wantSandbox)
	}
	wantPages := "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'"
	if m.ContentSecurityPolicy.ExtensionPages != wantPages {
		t.Errorf("policy of the settings page = %q, want %q", m.ContentSecurityPolicy.ExtensionPages, wantPages)
	}
}

// messages are the texts of a language in the folder of the extension, by their names.
func messages(t *testing.T, dir, lang string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "_locales", lang, "messages.json"))
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatalf("_locales/%s/messages.json: %v", lang, err)
	}
	out := map[string]string{}
	for name, m := range all {
		out[name] = m.Message
	}
	return out
}

// mark stands for a text in the manifest: Chrome puts the one of its own language there.
var mark = regexp.MustCompile(`__MSG_(\w+)__`)

// Where a language lacks a text, Chrome shows that of the default language without a word, and where that one lacks it too,
// Chrome does not load the extension.
func TestEveryLanguageHasTheTextsOfTheManifest(t *testing.T) {
	out, m, keys := build(t)
	if m.DefaultLocale != languages[0] {
		t.Errorf("default_locale = %q, want %q", m.DefaultLocale, languages[0])
	}
	var used []string
	for _, value := range keys {
		for _, m := range mark.FindAllSubmatch(value, -1) {
			used = append(used, string(m[1]))
		}
	}
	slices.Sort(used)
	if !slices.Contains(used, "description") {
		t.Errorf("the manifest takes the texts %v from _locales, and its description is not among them", used)
	}

	seen := map[string]string{}
	for _, lang := range languages {
		all := messages(t, out, lang)
		if names := slices.Sorted(maps.Keys(all)); !slices.Equal(names, used) {
			t.Errorf("%s has the texts %v, the manifest uses %v", lang, names, used)
		}
		for name, text := range all {
			if text != strings.TrimSpace(text) || text == "" || strings.Contains(text, "$") { // $ starts a placeholder
				t.Errorf("%s: %s = %q", lang, name, text)
			}
			if other, twice := seen[text]; twice {
				t.Errorf("%s: %s is the text of %s", lang, name, other)
			}
			seen[text] = lang + ": " + name
		}
	}
	if m.Name != "pJPD for GitHub" {
		t.Errorf("name = %q, want the same in every language", m.Name)
	}
}

func TestBuildAgainOverwrites(t *testing.T) {
	out, _, _ := build(t)
	page := filepath.Join(out, "pjpd.html")
	if err := os.WriteFile(page, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(repoRoot(t), out); err != nil {
		t.Fatalf("second build into the same folder: %v", err)
	}
	if raw, _ := os.ReadFile(page); string(raw) == "old" {
		t.Fatal("the second build left the old page")
	}
}

func TestBuildRefusesAFolderWithOtherFiles(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "notes", "todo.txt")
	if err := os.MkdirAll(filepath.Dir(mine), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Build(repoRoot(t), dir)
	if err == nil || !strings.Contains(err.Error(), "notes/todo.txt") {
		t.Fatalf("err = %v, want one that names notes/todo.txt", err)
	}
	if got := files(t, dir); !slices.Equal(got, []string{"notes/todo.txt"}) {
		t.Fatalf("files after the refusal = %v, want the folder as it was", got)
	}
}

// unzip returns the files in a package by their names. A folder or a second file of the same name fails the test.
func unzip(t *testing.T, file string) map[string]string {
	t.Helper()
	r, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	out := map[string]string{}
	for _, f := range r.File {
		if _, twice := out[f.Name]; twice || f.FileInfo().IsDir() {
			t.Errorf("the package has %s twice, or as a folder", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(rc)
		if err := rc.Close(); err != nil {
			t.Fatal(err)
		}
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		out[f.Name] = string(raw)
	}
	return out
}

// The Chrome Web Store wants manifest.json at the top of the package, and what is tested as a folder is what goes there.
func TestZipHoldsTheFilesOfTheFolderAndNothingElse(t *testing.T) {
	folder, _, _ := build(t)
	want := map[string]string{}
	for _, name := range files(t, folder) {
		raw, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		want[name] = string(raw)
	}
	file, err := Zip(repoRoot(t), filepath.Join(t.TempDir(), "ext.zip"))
	if err != nil {
		t.Fatal(err)
	}
	got := unzip(t, file)
	if _, ok := got["manifest.json"]; !ok {
		t.Error("manifest.json is not at the top of the package")
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("the package holds %s, the folder does not", name)
		}
	}
	for name, content := range want {
		if got[name] != content {
			t.Errorf("%s is missing from the package or differs from the one in the folder", name)
		}
	}
}

func sources() []string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = p.source
	}
	return out
}

// copyOfSources is a repository with only what the extension is made of, all of it last changed at the given time.
func copyOfSources(t *testing.T, changed time.Time, perm os.FileMode) string {
	t.Helper()
	root := t.TempDir()
	for _, source := range append([]string{"app/Cargo.toml"}, sources()...) {
		raw, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(source)))
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(root, filepath.FromSlash(source))
		if err := os.MkdirAll(filepath.Dir(to), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, raw, perm); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(to, changed, changed); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestZipIsTheSameForTheSameFiles(t *testing.T) {
	early := copyOfSources(t, time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC), 0o600)
	late := copyOfSources(t, time.Date(2026, 12, 28, 9, 0, 0, 0, time.FixedZone("", 9*60*60)), 0o644)
	synctest.Test(t, func(t *testing.T) { // its clock moves only with Sleep, and then at once
		var packages [2][]byte
		for i, root := range []string{early, late} {
			file, err := Zip(root, filepath.Join(t.TempDir(), "ext.zip"))
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			packages[i] = raw
			time.Sleep(time.Hour)
		}
		if !bytes.Equal(packages[0], packages[1]) {
			t.Fatal("packages of the same files differ when the files have other times and rights, or an hour later")
		}
	})
}

func TestZipNamesItsFileAfterTheVersion(t *testing.T) {
	root := copyOfSources(t, time.Now(), 0o600)
	if err := os.WriteFile(filepath.Join(root, "app", "Cargo.toml"), []byte("[workspace.package]\nversion = \"3.14.15\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := Zip(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "extension", "pjpd-for-github-3.14.15.zip"); file != want {
		t.Fatalf("file = %s, want %s", file, want)
	}
	if m := unzip(t, file)["manifest.json"]; !strings.Contains(m, `"version": "3.14.15"`) {
		t.Fatalf("manifest.json has another version than the name of its package: %s", m)
	}
}

// A mistyped name must not cost anybody a file.
func TestZipWritesOnlyFilesNamedZip(t *testing.T) {
	mine := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(mine, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Zip(repoRoot(t), mine); err == nil {
		t.Error("no error for a file that does not end in .zip")
	}
	if raw, _ := os.ReadFile(mine); string(raw) != "keep me" {
		t.Errorf("the file now holds %q", raw)
	}
}

func TestRunZip(t *testing.T) {
	var out, errOut bytes.Buffer
	file := filepath.Join(t.TempDir(), "ext.zip")
	if code := Run([]string{"--zip", file}, repoRoot(t), &out, &errOut); code != 0 || out.String() != file+"\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q; want 0 and the file", code, out.String(), errOut.String())
	}
	if len(unzip(t, file)) != len(parts) {
		t.Fatalf("%s is not the package", file)
	}
	if code := Run([]string{"--zip", file, file}, repoRoot(t), &out, &errOut); code != 2 {
		t.Fatalf("two files: exit %d, want 2", code)
	}
}

func TestRun(t *testing.T) {
	var out, errOut bytes.Buffer
	dir := filepath.Join(t.TempDir(), "ext")
	if code := Run([]string{dir}, repoRoot(t), &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.HasPrefix(out.String(), dir+"\n") {
		t.Fatalf("stdout = %q, want the folder first", out.String())
	}
	if code := Run([]string{"a", "b"}, repoRoot(t), &out, &errOut); code != 2 {
		t.Fatalf("two folders: exit %d, want 2", code)
	}
	if code := Run([]string{"--help"}, repoRoot(t), &out, &errOut); code != 2 {
		t.Fatalf("--help: exit %d, want 2", code)
	}
}

// The Chrome Web Store refuses a package whose version is not larger than that of the package before. All of them have the
// version of a release of pJPD.
func TestVersionsGrowWithEveryRelease(t *testing.T) {
	changelog, err := os.ReadFile(filepath.Join(repoRoot(t), "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, m, _ := build(t)
	releases := regexp.MustCompile(`(?m)^## (\d+)\.(\d+)\.(\d+) — `).FindAllSubmatch(changelog, -1)
	if len(releases) < 2 {
		t.Fatalf("found %d releases in CHANGELOG.md", len(releases))
	}
	numbers := func(release [][]byte) (n [3]int) {
		for i := range n {
			if n[i], err = strconv.Atoi(string(release[i+1])); err != nil {
				t.Fatal(err)
			}
		}
		return n
	}
	for i, older := range releases[1:] {
		if newer, older := numbers(releases[i]), numbers(older); slices.Compare(newer[:], older[:]) <= 0 {
			t.Errorf("CHANGELOG.md has the release %v after %v", newer, older)
		}
	}
	if latest := bytes.TrimPrefix(releases[0][0], []byte("## ")); !bytes.HasPrefix(latest, []byte(m.Version+" ")) {
		t.Errorf("the extension has the version %s, the latest release in CHANGELOG.md is %s", m.Version, latest)
	}
}

func TestCargoVersion(t *testing.T) {
	for _, tc := range []struct{ name, toml, want string }{
		{"workspace", "[workspace]\nmembers = []\n\n[workspace.package]\nversion = \"1.2.3\"\n\n[workspace.dependencies]\nversion = \"9\"\n", "1.2.3"},
		{"other table only", "[package]\nversion = \"1.2.3\"\n", ""},
		{"not a version that Chrome takes", "[workspace.package]\nversion = \"1.2.3-rc.1\"\n", ""},
		{"largest number that Chrome takes", "[workspace.package]\nversion = \"1.65535.0\"\n", "1.65535.0"},
		{"number that is too large", "[workspace.package]\nversion = \"1.65536.0\"\n", ""},
		{"number with a leading zero", "[workspace.package]\nversion = \"1.02.3\"\n", ""},
		{"nothing but zeros", "[workspace.package]\nversion = \"0.0.0\"\n", ""},
		{"none", "[workspace.package]\nedition = \"2021\"\n", ""},
	} {
		got, err := cargoVersion([]byte(tc.toml))
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%s: version %q, err %v; want %q", tc.name, got, err, tc.want)
		}
	}
}
