// Command build embeds a diagram JSON and every examples/*.pjpd.json into index.html
// to create a standalone offline pJPD HTML file.
//
//	go tool build <diagram>.json [<output>.html]
//
// The diagram can also end in .pjpd.json or .pjpdjson; without <output>.html the file is <diagram>.html next to it.
package main

import (
	"os"

	"github.com/pollenjp/pjpd/scripts/internal/build"
)

func main() {
	os.Exit(build.Run(os.Args[1:], "", os.Stdout, os.Stderr))
}
