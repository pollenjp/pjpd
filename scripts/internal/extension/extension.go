// Package extension puts together the browser extension that shows pJPD diagrams on the file pages of GitHub: the sources
// in extension/, index.html as the page of its sandbox, and the icons and the version of the desktop app.
package extension

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pollenjp/pjpd/scripts/internal/repo"
)

// versionMark stands for the version in extension/manifest.json. Chrome does not load a manifest with it, so nobody runs
// the sources, which lack the page, by mistake.
const versionMark = "__PJPD_VERSION__"

// versionRe matches the versions that Chrome takes in a manifest.
var versionRe = regexp.MustCompile(`^\d+(\.\d+){0,3}$`)

// parts are the files of the extension and where each comes from in the repository.
var parts = []struct{ name, source string }{
	{"manifest.json", "extension/manifest.json"},
	{"lib.js", "extension/lib.js"},
	{"content.js", "extension/content.js"},
	{"options.html", "extension/options.html"},
	{"options.css", "extension/options.css"},
	{"options.js", "extension/options.js"},
	{"pjpd.html", "index.html"},
	{"icons/32.png", "app/crates/pjpd-app/icons/32x32.png"},
	{"icons/128.png", "app/crates/pjpd-app/icons/128x128.png"},
	{"LICENSE", "LICENSE"},
}

// DefaultOutDir is the folder that Build writes when it is given none.
func DefaultOutDir(repoRoot string) string {
	return filepath.Join(repoRoot, "extension", "dist")
}

// Build writes the extension, ready for "Load unpacked", into outDir (DefaultOutDir when empty) and returns that folder.
// It overwrites what an earlier build wrote and stops, with nothing changed, at a folder that holds any other file.
func Build(repoRoot, outDir string) (string, error) {
	if outDir == "" {
		outDir = DefaultOutDir(repoRoot)
	}
	others, err := otherFiles(outDir)
	if err != nil {
		return "", err
	}
	if len(others) > 0 {
		return "", fmt.Errorf("%s holds files that are not part of the extension (%s): empty it, or choose another folder", outDir, strings.Join(others, ", "))
	}

	cargo, err := os.ReadFile(filepath.Join(repoRoot, "app", "Cargo.toml"))
	if err != nil {
		return "", fmt.Errorf("read the version: %w", err)
	}
	version, err := cargoVersion(cargo)
	if err != nil {
		return "", err
	}

	contents := make([][]byte, len(parts))
	for i, p := range parts {
		raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(p.source)))
		if err != nil {
			return "", fmt.Errorf("read a part of the extension: %w", err)
		}
		if p.name == "manifest.json" {
			if bytes.Count(raw, []byte(versionMark)) != 1 {
				return "", fmt.Errorf("%s must have exactly one %s", p.source, versionMark)
			}
			raw = bytes.Replace(raw, []byte(versionMark), []byte(version), 1)
		}
		contents[i] = raw
	}
	for i, p := range parts {
		path := filepath.Join(outDir, filepath.FromSlash(p.name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, contents[i], 0o600); err != nil {
			return "", err
		}
	}
	return outDir, nil
}

// otherFiles lists the files in dir that Build does not write.
func otherFiles(dir string) ([]string, error) {
	var others []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if !slices.ContainsFunc(parts, func(p struct{ name, source string }) bool { return p.name == name }) {
			others = append(others, name)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return others, err
}

// cargoVersion returns the version in the [workspace.package] table of app/Cargo.toml.
func cargoVersion(toml []byte) (string, error) {
	table := ""
	for line := range strings.Lines(string(toml)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			table = line
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || table != "[workspace.package]" || strings.TrimSpace(key) != "version" {
			continue
		}
		version := strings.Trim(strings.TrimSpace(value), `"`)
		if !versionRe.MatchString(version) {
			return "", fmt.Errorf("the version %q in app/Cargo.toml is not one that Chrome takes", version)
		}
		return version, nil
	}
	return "", errors.New("app/Cargo.toml has no version in its [workspace.package] table")
}

// Run executes the CLI entrypoint for `go tool build-extension`.
func Run(args []string, repoRoot string, stdout, stderr io.Writer) int {
	if len(args) > 1 || (len(args) == 1 && strings.HasPrefix(args[0], "-")) {
		_, _ = fmt.Fprintln(stderr, "Usage: go tool build-extension [<output folder>]")
		return 2
	}
	if repoRoot == "" {
		var err error
		if repoRoot, err = repo.FindRoot(); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
	}
	outDir := ""
	if len(args) == 1 {
		outDir = args[0]
	}
	written, err := Build(repoRoot, outDir)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, written)
	return 0
}
