// Command build-extension puts together the browser extension that shows pJPD diagrams on the file pages of GitHub, as a
// folder for "Load unpacked" in chrome://extensions, or as the package for the Chrome Web Store.
//
//	go tool build-extension [<output folder>]
//	go tool build-extension --zip [<output file>]
//
// Without a name it writes extension/dist, or extension/pjpd-for-github-<version>.zip. It prints where that is.
package main

import (
	"os"

	"github.com/pollenjp/pjpd/scripts/internal/extension"
)

func main() {
	os.Exit(extension.Run(os.Args[1:], "", os.Stdout, os.Stderr))
}
