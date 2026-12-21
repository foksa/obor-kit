package kind

import (
	"database/sql"
	"maps"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// opencodeBytes sums session_message, part and session_part per session; a store at 2.2.0's schema (no session_part)
// reads the tables it has, as before.
func TestOpencodeBytesSessionPart(t *testing.T) {
	withPart := filepath.Join(t.TempDir(), "with.db")
	db := opencodeTestDB(t, withPart, true)
	if _, err := db.Exec(`INSERT INTO session_message VALUES ('ses-1', 'message'), ('ses-2', 'other')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO part VALUES ('ses-1', 'part')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO session_part VALUES ('ses-1', 'replies'), ('ses-1', 'tool!'), ('ses-2', 'two')`); err != nil {
		t.Fatal(err)
	}
	got := opencodeBytes(db)
	want := map[string]int64{
		"ses-1": int64(len("message") + len("part") + len("replies") + len("tool!")),
		"ses-2": int64(len("other") + len("two")),
	}
	if !maps.Equal(got, want) {
		t.Errorf("opencodeBytes with session_part = %v, want %v", got, want)
	}
	db.Close()

	withoutPart := filepath.Join(t.TempDir(), "old.db")
	old := opencodeTestDB(t, withoutPart, false)
	if _, err := old.Exec(`INSERT INTO session_message VALUES ('ses-1', 'message')`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO part VALUES ('ses-1', 'part')`); err != nil {
		t.Fatal(err)
	}
	got = opencodeBytes(old)
	want = map[string]int64{"ses-1": int64(len("message") + len("part"))}
	if !maps.Equal(got, want) {
		t.Errorf("opencodeBytes without session_part = %v, want %v", got, want)
	}
	old.Close()
}

// opencodeTestDB is a temp opencode database with session_message and part, plus session_part when part is true.
func opencodeTestDB(t *testing.T, path string, part bool) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	tables := []string{
		`CREATE TABLE session_message (session_id TEXT, data TEXT)`,
		`CREATE TABLE part (session_id TEXT, data TEXT)`,
	}
	if part {
		tables = append(tables, `CREATE TABLE session_part (session_id TEXT, data TEXT)`)
	}
	for _, q := range tables {
		if _, err := db.Exec(q); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	return db
}
