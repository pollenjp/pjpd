package extension

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

type manifest struct {
	ManifestVersion int               `json:"manifest_version"`
	Name            string            `json:"name"`
	Version         string            `json:"version"`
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
	if m.Version != app.Version || !versionRe.MatchString(m.Version) {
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
		"action", "content_scripts", "content_security_policy", "description", "homepage_url", "icons", "manifest_version",
		"minimum_chrome_version", "name", "options_ui", "permissions", "sandbox", "version", "web_accessible_resources",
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

func TestCargoVersion(t *testing.T) {
	for _, tc := range []struct{ name, toml, want string }{
		{"workspace", "[workspace]\nmembers = []\n\n[workspace.package]\nversion = \"1.2.3\"\n\n[workspace.dependencies]\nversion = \"9\"\n", "1.2.3"},
		{"other table only", "[package]\nversion = \"1.2.3\"\n", ""},
		{"not a version that Chrome takes", "[workspace.package]\nversion = \"1.2.3-rc.1\"\n", ""},
		{"none", "[workspace.package]\nedition = \"2021\"\n", ""},
	} {
		got, err := cargoVersion([]byte(tc.toml))
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%s: version %q, err %v; want %q", tc.name, got, err, tc.want)
		}
	}
}
