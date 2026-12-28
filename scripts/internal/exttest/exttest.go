// Package exttest tests the browser extension for GitHub the way a viewer meets it: it loads the folder that
// `go tool build-extension` makes into headless Chromium or Chrome and opens file pages of a stand-in for GitHub that runs
// on this computer. No test reaches the real GitHub. Only the pictures for the Chrome Web Store (pictures.go) are taken there.
package exttest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pollenjp/pjpd/scripts/internal/browser"
	"github.com/pollenjp/pjpd/scripts/internal/cdp"
	"github.com/pollenjp/pjpd/scripts/internal/extension"
	"github.com/pollenjp/pjpd/scripts/internal/repo"
)

// part is a group of checks that belong together.
type part struct {
	name string
	run  func(*suite) error
}

// Suite runs all checks in browserBin with its files in work and prints a line for each, then "# done". Half of the parts run
// in one browser and half in another, side by side: each has settings of its own and a stand-in for GitHub of its own. After
// them come browsers in other languages.
func Suite(ctx context.Context, browserBin, work, repoRoot string, out, log io.Writer) {
	halves := [][]part{
		{
			{"recognition and settings", (*suite).testLib},
			{"window and full view", func(s *suite) error { return s.testWindow(repoRoot) }},
			{"content of .json files, and failures", (*suite).testContent},
			{"edits", (*suite).testEdits},
			{"network", (*suite).testHosts},
		},
		{
			{"navigation inside GitHub", (*suite).testNavigation},
			{"settings page", (*suite).testSettings},
			{"versions, names, small windows and scrolling", (*suite).testEdges},
			{"isolation", (*suite).testIsolation},
			{"removal", (*suite).testRemoval},
			{"network", (*suite).testHosts},
		},
	}
	folder, err := extension.Build(repoRoot, filepath.Join(work, "extension"))
	if err != nil {
		_, _ = fmt.Fprintf(out, "not ok - The extension can be built :: %v\n# done\n", err)
		return
	}
	said := make([]bytes.Buffer, len(halves))
	var both sync.WaitGroup
	for i, parts := range halves {
		both.Go(func() {
			s := &suite{out: &said[i]}
			if err := s.run(ctx, browserBin, folder, filepath.Join(work, fmt.Sprintf("profile-%d", i)), log, parts); err != nil {
				s.ok("The test of the extension ran to the end", false, err)
			}
		})
	}
	both.Wait()
	for i := range said {
		_, _ = said[i].WriteTo(out)
	}
	testLanguages(ctx, browserBin, folder, work, out, log)
	_, _ = fmt.Fprintln(out, "# done")
}

func (s *suite) run(ctx context.Context, browserBin, folder, profile string, log io.Writer, parts []part) error {
	s.site = newStandIn()
	defer s.site.srv.Close()
	if err := s.start(ctx, browserBin, folder, profile, log,
		"--ignore-certificate-errors-spki-list="+s.site.key(),
		// Every host is the stand-in, also those that nothing should ask: a request to one shows up among its hits.
		"--host-resolver-rules=MAP * "+s.site.addr()+", EXCLUDE 127.0.0.1",
	); err != nil {
		return err
	}
	defer s.b.Close()

	for _, p := range parts {
		_, _ = fmt.Fprintln(s.out, "# "+p.name)
		if err := p.run(s); err != nil {
			s.ok("All of \""+p.name+"\" ran", false, err)
		}
	}
	return nil
}

// start opens the browser, with the extension that is in folder.
func (s *suite) start(ctx context.Context, browserBin, folder, profile string, log io.Writer, flags ...string) error {
	var err error
	if s.b, err = cdp.Start(ctx, browserBin, profile, log, append(flags, "--enable-unsafe-extension-debugging")...); err != nil {
		return err
	}
	raw, err := s.b.Send("Extensions.loadUnpacked", map[string]any{"path": folder}, "", replyTimeout)
	if err == nil {
		var loaded struct {
			ID string `json:"id"`
		}
		err = json.Unmarshal(raw, &loaded)
		s.id = loaded.ID
	}
	if err != nil {
		s.b.Close()
	}
	return err
}

// Run executes the CLI entrypoint for `go tool test-extension`.
func Run(ctx context.Context, args []string, repoRoot string, stdout, stderr io.Writer) int {
	return withBrowser(ctx, "test-extension", args, repoRoot, stdout, stderr, func(browserBin, work, repoRoot string) int {
		var said bytes.Buffer
		Suite(ctx, browserBin, work, repoRoot, &said, io.Discard)
		_, _ = stdout.Write(said.Bytes())
		if failed := strings.Count("\n"+said.String(), "\nnot ok"); failed > 0 {
			_, _ = fmt.Fprintf(stdout, "# failed: %d\n", failed)
			return 1
		}
		return 0
	})
}

// withBrowser runs do for a command that takes only --browser: with a browser, on Linux from the devShell in nix/ if it has
// to, a folder for its files that is gone afterwards, and the root of the repository.
func withBrowser(ctx context.Context, command string, args []string, repoRoot string, stdout, stderr io.Writer, do func(browserBin, work, repoRoot string) int) int {
	explicit := ""
	switch {
	case len(args) == 0:
	case len(args) == 2 && args[0] == "--browser":
		explicit = args[1]
	case len(args) == 1 && strings.HasPrefix(args[0], "--browser="):
		explicit = strings.TrimPrefix(args[0], "--browser=")
	default:
		_, _ = fmt.Fprintf(stderr, "Usage: go tool %s [--browser <path>]\n", command)
		return 2
	}
	if !cdp.PipeSupported {
		_, _ = fmt.Fprintf(stdout, "# %s skipped (--remote-debugging-pipe requires unix fd 3/4)\n", command)
		return 0
	}
	if repoRoot == "" {
		var err error
		if repoRoot, err = repo.FindRoot(); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
	}
	browserBin, err := browser.Resolve(explicit)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if browserBin == "" {
		if code, reexeced := browser.MaybeReexecNix(ctx, repoRoot, "PJPD_TEST_REEXEC", args, os.Stdin, stdout, stderr); reexeced {
			return code
		}
		_, _ = fmt.Fprintln(stderr, "Chromium/Edge/Chrome not found. Pass --browser <path> or set PJPD_BROWSER.")
		return 1
	}
	work, err := os.MkdirTemp("", "pjpd-ext-test.*")
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(work) }()
	return do(browserBin, work, repoRoot)
}
