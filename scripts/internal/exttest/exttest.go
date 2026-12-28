// Package exttest tests the browser extension for GitHub the way a viewer meets it: it loads the folder that
// `go tool build-extension` makes into headless Chromium or Chrome and opens file pages of a stand-in for GitHub that runs
// on this computer. Nothing here reaches the real GitHub.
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
// in one browser and half in another, side by side: each has settings of its own and a stand-in for GitHub of its own.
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
	_, _ = fmt.Fprintln(out, "# done")
}

func (s *suite) run(ctx context.Context, browserBin, folder, profile string, log io.Writer, parts []part) error {
	s.site = newStandIn()
	defer s.site.srv.Close()

	var err error
	s.b, err = cdp.Start(ctx, browserBin, profile, log,
		"--enable-unsafe-extension-debugging",
		"--ignore-certificate-errors-spki-list="+s.site.key(),
		// Every host is the stand-in, also those that nothing should ask: a request to one shows up among its hits.
		"--host-resolver-rules=MAP * "+s.site.addr()+", EXCLUDE 127.0.0.1",
	)
	if err != nil {
		return err
	}
	defer s.b.Close()

	raw, err := s.b.Send("Extensions.loadUnpacked", map[string]any{"path": folder}, "", replyTimeout)
	if err != nil {
		return err
	}
	var loaded struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	s.id = loaded.ID

	for _, p := range parts {
		_, _ = fmt.Fprintln(s.out, "# "+p.name)
		if err := p.run(s); err != nil {
			s.ok("All of \""+p.name+"\" ran", false, err)
		}
	}
	return nil
}

// Run executes the CLI entrypoint for `go tool test-extension`.
func Run(ctx context.Context, args []string, repoRoot string, stdout, stderr io.Writer) int {
	const usage = "Usage: go tool test-extension [--browser <path>]"
	explicit := ""
	switch {
	case len(args) == 0:
	case len(args) == 2 && args[0] == "--browser":
		explicit = args[1]
	case len(args) == 1 && strings.HasPrefix(args[0], "--browser="):
		explicit = strings.TrimPrefix(args[0], "--browser=")
	default:
		_, _ = fmt.Fprintln(stderr, usage)
		return 2
	}
	if !cdp.PipeSupported {
		_, _ = fmt.Fprintln(stdout, "# test-extension skipped (--remote-debugging-pipe requires unix fd 3/4)")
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

	var said bytes.Buffer
	Suite(ctx, browserBin, work, repoRoot, &said, io.Discard)
	_, _ = stdout.Write(said.Bytes())
	if failed := strings.Count("\n"+said.String(), "\nnot ok"); failed > 0 {
		_, _ = fmt.Fprintf(stdout, "# failed: %d\n", failed)
		return 1
	}
	return 0
}
