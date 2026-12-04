package kind

import (
	"errors"
	"slices"
	"testing"
)

// memoCatalog is a one-model `codex debug models` answer.
const memoCatalog = `{"models":[{"slug":"m","supported_reasoning_levels":[{"effort":"low"}]}]}`

// A failed catalog read is not memoed: the next call reads again. A success is memoed per binary.
func TestCatalogMemoKeepsSuccessOnly(t *testing.T) {
	var m catalogMemo
	bin := binary{path: "/codex", size: 1, mtime: 1}
	calls := 0
	fail := true
	read := func(bool) ([]byte, error) {
		calls++
		if fail {
			return nil, errors.New("no network")
		}
		return []byte(memoCatalog), nil
	}

	if cat, _, err := m.read(bin, read); err == nil || cat != nil {
		t.Fatalf("a failed read = %v, %v; want an error and no catalog", cat, err)
	}
	if calls != 2 {
		t.Fatalf("a failed read ran %d times, want the fetched and the bundled run", calls)
	}

	fail = false
	cat, source, err := m.read(bin, read)
	if err != nil || !slices.Equal(cat["m"], []string{"low"}) || source != "codex debug models" || calls != 3 {
		t.Fatalf("the next call = %v, %q, %v after %d calls; want the catalog read again", cat, source, err, calls)
	}
	if _, _, err := m.read(bin, read); err != nil || calls != 3 {
		t.Errorf("the same binary after a success: %d calls, %v; want the memo's catalog, no read", calls, err)
	}

	other := binary{path: "/codex", size: 2, mtime: 2}
	if _, _, err := m.read(other, read); err != nil || calls != 4 {
		t.Errorf("another binary: %d calls, %v; want the catalog read again", calls, err)
	}
}
