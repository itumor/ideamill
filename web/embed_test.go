package web

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

// TestEveryModuleIsEmbedded compares the embedded modules with the folder: the
// page gets every module and no test.
func TestEveryModuleIsEmbedded(t *testing.T) {
	inFolder, err := fs.Glob(os.DirFS("."), "*.mjs")
	if err != nil {
		t.Fatalf("list the modules in the folder: %v", err)
	}
	if len(inFolder) == 0 {
		t.Fatal("no *.mjs in the folder web")
	}
	inFiles, err := fs.Glob(Files, "*.mjs")
	if err != nil {
		t.Fatalf("list the embedded modules: %v", err)
	}

	embedded := make(map[string]bool)
	for _, name := range inFiles {
		embedded[name] = true
		if isTest(name) {
			t.Errorf("%s is a test, but web/embed.go embeds it: the page must not get it", name)
		}
	}
	for _, name := range inFolder {
		if !isTest(name) && !embedded[name] {
			t.Errorf("%s is not embedded: add the line \"//go:embed %s\" to web/embed.go, at its place in the alphabet", name, name)
		}
	}
}

func isTest(name string) bool { return strings.HasSuffix(name, ".test.mjs") }
