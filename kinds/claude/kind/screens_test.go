package kind_test

import (
	"os"
	"path/filepath"
	"testing"
)

// screens are the page's screen samples (SC-L1, Q9), from this package's directory.
var screens = filepath.Join("..", "..", "..", "web", "src", "lib", "testdata", "screens")

// questions are Claude's tabbed question's screens, shared with the page's tests (web/src/lib/testdata/questions).
var questions = filepath.Join("..", "..", "..", "web", "src", "lib", "testdata", "questions")

// sample is the screen sample name's text.
func sample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(screens, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
