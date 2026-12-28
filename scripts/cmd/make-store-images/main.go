// Command make-store-images takes the pictures for the page of the browser extension in the Chrome Web Store and writes them
// into extension/store: screenshots of the extension on the file pages of this repository on GitHub, seen by a browser that is
// not signed in, in English (en) and in Japanese (ja), the icon and the small promotional picture. It needs the network, so
// nothing runs it by itself.
//
//	go tool make-store-images [--browser <path>]
package main

import (
	"context"
	"os"

	"github.com/pollenjp/pjpd/scripts/internal/exttest"
)

func main() {
	os.Exit(exttest.RunPictures(context.Background(), os.Args[1:], "", os.Stdout, os.Stderr))
}
