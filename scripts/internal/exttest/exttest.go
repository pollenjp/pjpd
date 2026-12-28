// Package exttest tests the browser extension for GitHub the way a viewer meets it: it loads the folder that
// `go tool build-extension` makes into headless Chromium or Chrome and opens file pages of a stand-in for GitHub that runs
// on this computer. Nothing here reaches the real GitHub.
package exttest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pollenjp/pjpd/scripts/internal/browser"
	"github.com/pollenjp/pjpd/scripts/internal/cdp"
	"github.com/pollenjp/pjpd/scripts/internal/extension"
	"github.com/pollenjp/pjpd/scripts/internal/repo"
)

// Suite runs all checks in browserBin with its files in work and prints a line for each, then "# done".
func Suite(ctx context.Context, browserBin, work, repoRoot string, out, log io.Writer) {
	s := &suite{out: out}
	if err := s.run(ctx, browserBin, work, repoRoot, log); err != nil {
		s.ok("The test of the extension ran to the end", false, err)
	}
	_, _ = fmt.Fprintln(out, "# done")
}

func (s *suite) run(ctx context.Context, browserBin, work, repoRoot string, log io.Writer) error {
	folder, err := extension.Build(repoRoot, filepath.Join(work, "extension"))
	if err != nil {
		return err
	}
	s.site = newStandIn()
	defer s.site.srv.Close()

	s.b, err = cdp.Start(ctx, browserBin, filepath.Join(work, "profile"), log,
		"--enable-unsafe-extension-debugging",
		"--ignore-certificate-errors",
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

	for _, part := range []struct {
		name string
		run  func() error
	}{
		{"recognition and settings", s.testLib},
		{"window and full view", func() error { return s.testWindow(repoRoot) }},
		{"content of .json files, and failures", s.testContent},
		{"edits", s.testEdits},
		{"navigation inside GitHub", s.testNavigation},
		{"settings", s.testSettings},
	} {
		_, _ = fmt.Fprintln(s.out, "# "+part.name)
		if err := part.run(); err != nil {
			s.ok("All of \""+part.name+"\" ran", false, err)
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

	counted := &tapCounter{w: stdout}
	Suite(ctx, browserBin, work, repoRoot, counted, io.Discard)
	if counted.failed > 0 {
		_, _ = fmt.Fprintf(stdout, "# failed: %d\n", counted.failed)
		return 1
	}
	return 0
}

// tapCounter passes lines on and counts those that say "not ok".
type tapCounter struct {
	w      io.Writer
	failed int
}

func (t *tapCounter) Write(p []byte) (int, error) {
	if strings.HasPrefix(string(p), "not ok") {
		t.failed++
	}
	return t.w.Write(p)
}
