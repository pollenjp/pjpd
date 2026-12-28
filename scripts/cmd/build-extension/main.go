// Command build-extension puts together the browser extension that shows pJPD diagrams on the file pages of GitHub, as a
// folder for "Load unpacked" in chrome://extensions.
//
//	go tool build-extension [<output folder>]
//
// Without <output folder> it writes extension/dist and prints where that is.
package main

import (
	"os"

	"github.com/pollenjp/pjpd/scripts/internal/extension"
)

func main() {
	os.Exit(extension.Run(os.Args[1:], "", os.Stdout, os.Stderr))
}
