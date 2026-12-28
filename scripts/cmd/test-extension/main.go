// Command test-extension loads the browser extension for GitHub into headless Chromium or Chrome and checks it on file
// pages of a stand-in for GitHub on this computer. `go tool test` runs the same checks.
//
//	go tool test-extension [--browser <path>]
package main

import (
	"context"
	"os"

	"github.com/pollenjp/pjpd/scripts/internal/exttest"
)

func main() {
	os.Exit(exttest.Run(context.Background(), os.Args[1:], "", os.Stdout, os.Stderr))
}
