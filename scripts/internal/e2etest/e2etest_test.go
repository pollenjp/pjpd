package e2etest

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pollenjp/pjpd/scripts/internal/repo"
)

// A page has to declare its encoding within its first 1024 bytes (HTML Standard), however long the injected script is.
func TestInjectKeepsCharsetInFirst1024Bytes(t *testing.T) {
	root, err := repo.FindRoot()
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"index.html", "assets/compare.html"} {
		t.Run(rel, func(t *testing.T) {
			page := filepath.Join(t.TempDir(), "page.html")
			if err := copyFile(filepath.Join(root, filepath.FromSlash(rel)), page); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			r := &runner{testJS: "window.__tests=1;", stdout: &out}
			pre := "window.__pre='" + strings.Repeat("拒否", 1024) + "';"
			r.inject(page, "suite", pre)

			got, err := os.ReadFile(page)
			if err != nil {
				t.Fatal(err)
			}
			if r.failed > 0 || !bytes.Contains(got, []byte("<script>"+pre+"</script>")) {
				t.Fatalf("the page does not hold the injected script: %s", out.String())
			}
			const declaration = `<meta charset="utf-8">`
			if !bytes.Contains(got[:1024], []byte(declaration)) {
				t.Fatalf("%s is at byte %d, not within the first 1024 bytes", declaration, bytes.Index(got, []byte(declaration)))
			}
		})
	}
}
