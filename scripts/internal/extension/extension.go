// Package extension puts together the browser extension that shows pJPD diagrams on the file pages of GitHub: the sources
// in extension/, index.html as the page of its sandbox, and the icons and the version of the desktop app.
package extension

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pollenjp/pjpd/scripts/internal/repo"
)

// versionMark stands for the version in extension/manifest.json. Chrome does not load a manifest with it, so nobody runs
// the sources, which lack the page, by mistake.
const versionMark = "__PJPD_VERSION__"

// parts are the files of the extension and where each comes from in the repository.
var parts = []struct{ name, source string }{
	{"manifest.json", "extension/manifest.json"},
	{"_locales/en/messages.json", "extension/_locales/en/messages.json"},
	{"_locales/ja/messages.json", "extension/_locales/ja/messages.json"},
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

	contents, _, err := assemble(repoRoot)
	if err != nil {
		return "", err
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

// Zip writes the package that the Chrome Web Store takes into outFile (extension/pjpd-for-github-<version>.zip when empty)
// and returns that file. It holds the files that Build puts into a folder and nothing else. Their order, times and rights are
// fixed, so that the same files give the same package, byte for byte, with the same version of Go.
func Zip(repoRoot, outFile string) (string, error) {
	contents, version, err := assemble(repoRoot)
	if err != nil {
		return "", err
	}
	if outFile == "" {
		outFile = filepath.Join(repoRoot, "extension", "pjpd-for-github-"+version+".zip")
	}
	if filepath.Ext(outFile) != ".zip" {
		return "", fmt.Errorf("%s: the name of a package ends in .zip", outFile)
	}

	var packed bytes.Buffer
	w := zip.NewWriter(&packed)
	for i, p := range parts {
		f, err := w.CreateHeader(&zip.FileHeader{
			Name: p.name, Method: zip.Deflate, Modified: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC), // the first day that a ZIP file knows
		})
		if err != nil {
			return "", err
		}
		if _, err := f.Write(contents[i]); err != nil {
			return "", err
		}
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	if err := os.WriteFile(outFile, packed.Bytes(), 0o600); err != nil {
		return "", err
	}
	return outFile, nil
}

// assemble returns what goes into each of parts, and the version that the manifest among them has.
func assemble(repoRoot string) (contents [][]byte, version string, err error) {
	cargo, err := os.ReadFile(filepath.Join(repoRoot, "app", "Cargo.toml"))
	if err != nil {
		return nil, "", fmt.Errorf("read the version: %w", err)
	}
	if version, err = cargoVersion(cargo); err != nil {
		return nil, "", err
	}
	contents = make([][]byte, len(parts))
	for i, p := range parts {
		raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(p.source)))
		if err != nil {
			return nil, "", fmt.Errorf("read a part of the extension: %w", err)
		}
		if p.name == "manifest.json" {
			if bytes.Count(raw, []byte(versionMark)) != 1 {
				return nil, "", fmt.Errorf("%s must have exactly one %s", p.source, versionMark)
			}
			raw = bytes.Replace(raw, []byte(versionMark), []byte(version), 1)
		}
		contents[i] = raw
	}
	return contents, version, nil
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
		if !takenByChrome(version) {
			return "", fmt.Errorf("the version %q in app/Cargo.toml is not one that Chrome takes", version)
		}
		return version, nil
	}
	return "", errors.New("app/Cargo.toml has no version in its [workspace.package] table")
}

// takenByChrome tells whether Chrome and its store take version in a manifest: one to four numbers up to 65535 with dots
// between them, without leading zeros and not all of them zero
// (https://developer.chrome.com/docs/extensions/reference/manifest/version).
func takenByChrome(version string) bool {
	numbers := strings.Split(version, ".")
	allZero := true
	for _, number := range numbers {
		n, err := strconv.ParseUint(number, 10, 16)
		if err != nil || strconv.FormatUint(n, 10) != number {
			return false
		}
		allZero = allZero && n == 0
	}
	return len(numbers) <= 4 && !allZero
}

// Run executes the CLI entrypoint for `go tool build-extension`.
func Run(args []string, repoRoot string, stdout, stderr io.Writer) int {
	write := Build
	if len(args) > 0 && args[0] == "--zip" {
		write, args = Zip, args[1:]
	}
	if len(args) > 1 || (len(args) == 1 && strings.HasPrefix(args[0], "-")) {
		_, _ = fmt.Fprintln(stderr, "Usage: go tool build-extension [<output folder>]\n       go tool build-extension --zip [<output file>]")
		return 2
	}
	if repoRoot == "" {
		var err error
		if repoRoot, err = repo.FindRoot(); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
	}
	out := ""
	if len(args) == 1 {
		out = args[0]
	}
	written, err := write(repoRoot, out)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, written)
	return 0
}
