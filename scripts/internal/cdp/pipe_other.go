//go:build !unix

package cdp

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
)

// PipeSupported reports whether --remote-debugging-pipe (fd 3/4) is available on this OS.
const PipeSupported = false

func startChromiumPipe(_ context.Context, _, _ string, _ io.Writer, _ []string) (*exec.Cmd, *os.File, *os.File, error) {
	return nil, nil, nil, errors.New("--remote-debugging-pipe (fd 3/4) is only supported on Unix systems")
}
