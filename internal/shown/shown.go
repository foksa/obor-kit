package shown

// The shown store: <root>/.obor/state/shown/ holds <id>.json (the record), <id>.<rev> (the content) and <id>.seen (the
// last revision the owner opened). obor show writes the first two under the folder's lock, the content first and
// the record's rename last (the commit), so a reader never sees a record without its content. No part asks serve or
// obor web.
//
// A reader trusts no record: the id is the file's name and matches its alphabet, the kind is one of the four, the
// size is the content's file, and a record that does not parse (or names no content) is left out of the list.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"obor/internal/project"
)

// ErrNone is returned by Open (and Seen for an unknown page) when there is no such page or revision.
var ErrNone = errors.New("no such shown page")

// The id's alphabet: 4 characters without look-alikes (no i, l, o, u or their digits), 32 in all.
const (
	idLen      = 4
	idAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"
	lockWait   = 30 * time.Second
	loadTries  = 5
)

// Shown is one shown page: its content's kind (image, markdown, text or html), an image's type (absent for the
// other kinds), title, resolved path, the agent and task it was shown for, when it was first shown and last updated
// (epoch seconds), its revision, the last revision the owner opened (0: never) and the content's size in bytes.
type Shown struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	ImageType string `json:"image_type,omitempty"`
	Title     string `json:"title"`
	Path      string `json:"path"`
	Agent     string `json:"agent"`
	Task      string `json:"task"`
	Shown     int64  `json:"shown"`
	Updated   int64  `json:"updated"`
	Rev       int    `json:"rev"`
	SeenRev   int    `json:"seen_rev"`
	Bytes     int64  `json:"bytes"`
}

// Show is a Put's input: the file to show and the title, agent and task given for it.
type Show struct {
	File  string
	Title string
	Agent string
	Task  string
}

// record is the on-disk <id>.json: the Shown record without seen_rev (the <id>.seen file holds that), and with
// title_given (whether the title was given with --title).
type record struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	ImageType  string `json:"image_type,omitempty"`
	Title      string `json:"title"`
	TitleGiven bool   `json:"title_given"`
	Path       string `json:"path"`
	Agent      string `json:"agent"`
	Task       string `json:"task"`
	Shown      int64  `json:"shown"`
	Updated    int64  `json:"updated"`
	Rev        int    `json:"rev"`
	Bytes      int64  `json:"bytes"`
}

// Dir is the shown folder of the project at root: <root>/.obor/state/shown.
func Dir(root string) string { return filepath.Join(project.StateDir(root), "shown") }

// Put keeps a copy of s.File and its record in root's shown folder, under the folder's lock. The file is admitted
// (admit), its title cleaned or derived, the page of the same resolved path and task updated (rev + 1, keeping
// the old title only when it was given) or a new page created. The content is written to a temp name and renamed to
// <id>.<rev>, the record to a temp name and renamed to <id>.json (the commit), then the old content goes.
func Put(root string, s Show, now time.Time) (Shown, error) {
	data, kind, imageType, path, err := admit(s.File)
	if err != nil {
		return Shown{}, err
	}
	var out Shown
	err = withLock(root, func() error {
		dir := Dir(root)
		pages, err := list(dir)
		if err != nil {
			return err
		}
		var existing *Shown
		for i := range pages {
			if pages[i].Path == path && pages[i].Task == s.Task {
				existing = &pages[i]
				break
			}
		}
		title := cleanTitle(s.Title)
		titleGiven := title != ""
		if existing != nil && !titleGiven {
			if rec, ok := readRecord(dir, existing.ID); ok && rec.TitleGiven {
				title = existing.Title
				titleGiven = true
			}
		}
		if title == "" {
			title = deriveTitle(kind, data, filepath.Base(s.File))
		}
		if title == "" {
			title = cleanTitle(filepath.Base(path))
		}
		rec := record{Kind: kind, ImageType: imageType, Title: title, TitleGiven: titleGiven, Path: path, Agent: s.Agent, Task: s.Task,
			Shown: now.Unix(), Updated: now.Unix(), Rev: 1, Bytes: int64(len(data))}
		seen := 0
		oldContent := ""
		if existing != nil {
			rec.ID = existing.ID
			rec.Rev = existing.Rev + 1
			rec.Shown = existing.Shown
			seen = existing.SeenRev
			oldContent = filepath.Join(dir, fmt.Sprintf("%s.%d", rec.ID, existing.Rev))
		} else {
			id, err := newID(dir)
			if err != nil {
				return err
			}
			rec.ID = id
		}
		if err := project.WriteAtomic(filepath.Join(dir, fmt.Sprintf("%s.%d", rec.ID, rec.Rev)), data); err != nil {
			return err
		}
		b, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		if err := project.WriteAtomic(filepath.Join(dir, rec.ID+".json"), b); err != nil {
			return err
		}
		if oldContent != "" {
			_ = os.Remove(oldContent)
		}
		out = Shown{ID: rec.ID, Kind: rec.Kind, ImageType: rec.ImageType, Title: rec.Title, Path: rec.Path, Agent: rec.Agent, Task: rec.Task,
			Shown: rec.Shown, Updated: rec.Updated, Rev: rec.Rev, SeenRev: seen, Bytes: rec.Bytes}
		return nil
	})
	if err != nil {
		return Shown{}, err
	}
	return out, nil
}

// List is the pages in root's shown folder, last shown first. A record that does not parse or names no content is
// left out.
func List(root string) ([]Shown, error) { return list(Dir(root)) }

// list is List on dir.
func list(dir string) ([]Shown, error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Shown
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if !validID(id) {
			continue
		}
		if sh, ok := load(dir, id); ok {
			out = append(out, sh)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Updated != out[j].Updated {
			return out[i].Updated > out[j].Updated
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// readRecord reads dir's record of id: a parsed record with a valid kind and revision, and an image type of the
// table for an image. ok false: unreadable, unparsable or invalid.
func readRecord(dir, id string) (record, bool) {
	b, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		return record{}, false
	}
	var rec record
	if err := json.Unmarshal(b, &rec); err != nil {
		return record{}, false
	}
	if !validKind(rec.Kind) || rec.Rev < 1 {
		return record{}, false
	}
	if rec.Kind == kindImage && !validImageType(rec.ImageType) {
		return record{}, false
	}
	return rec, true
}

// load reads one page of dir by id: its record and current content's size; the id is the file's name. When the
// content the record names is missing, the record is read again: a concurrent Put may have committed a new revision
// and removed the old content, so the read retries while the revision changes (bounded). ok false only when the
// record does not parse or still names missing content.
func load(dir, id string) (Shown, bool) {
	for tries := 0; tries < loadTries; tries++ {
		rec, ok := readRecord(dir, id)
		if !ok {
			return Shown{}, false
		}
		fi, err := os.Stat(filepath.Join(dir, fmt.Sprintf("%s.%d", id, rec.Rev)))
		if err == nil && fi.Mode().IsRegular() {
			return Shown{ID: id, Kind: rec.Kind, ImageType: rec.ImageType, Title: rec.Title, Path: rec.Path, Agent: rec.Agent, Task: rec.Task,
				Shown: rec.Shown, Updated: rec.Updated, Rev: rec.Rev, SeenRev: readSeen(dir, id), Bytes: fi.Size()}, true
		}
		next, ok := readRecord(dir, id)
		if !ok || next.Rev == rec.Rev {
			return Shown{}, false
		}
	}
	return Shown{}, false
}

// Open opens the content of id at rev in root's shown folder: ErrNone when there is no such page or revision.
func Open(root, id string, rev int) (*os.File, Shown, error) {
	if !validID(id) || rev < 1 {
		return nil, Shown{}, ErrNone
	}
	dir := Dir(root)
	sh, ok := load(dir, id)
	if !ok || sh.Rev != rev {
		return nil, Shown{}, ErrNone
	}
	f, err := os.Open(filepath.Join(dir, fmt.Sprintf("%s.%d", id, rev)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, Shown{}, ErrNone
	}
	if err != nil {
		return nil, Shown{}, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, Shown{}, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, Shown{}, ErrNone
	}
	sh.Bytes = fi.Size()
	return f, sh, nil
}

// Seen records that the owner opened revision rev of id (the last revision opened stays the highest): ErrNone when
// there is no such page or rev is beyond the page's current revision.
func Seen(root, id string, rev int) error {
	if !validID(id) || rev < 1 {
		return ErrNone
	}
	return withLock(root, func() error {
		dir := Dir(root)
		sh, ok := load(dir, id)
		if !ok || rev > sh.Rev {
			return ErrNone
		}
		if rev <= readSeen(dir, id) {
			return nil
		}
		return project.WriteAtomic(filepath.Join(dir, id+".seen"), []byte(strconv.Itoa(rev)+"\n"))
	})
}

// Delete removes id's record first, then its content files and its seen file. An unknown id (or no record) is a
// no-op; an id not in the alphabet is ErrNone.
func Delete(root, id string) error {
	if !validID(id) {
		return ErrNone
	}
	return withLock(root, func() error {
		dir := Dir(root)
		if err := os.Remove(filepath.Join(dir, id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		ents, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, e := range ents {
			name := e.Name()
			rest, ok := strings.CutPrefix(name, id+".")
			if !ok {
				continue
			}
			if rest != "seen" {
				if n, err := strconv.Atoi(rest); err != nil || n < 1 {
					continue
				}
			}
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return nil
	})
}

// withLock runs fn under root's shown folder lock, making the folder first.
func withLock(root string, fn func() error) error {
	l := project.NewLock(filepath.Join(Dir(root), "lock"))
	l.Output = io.Discard
	ctx, cancel := context.WithTimeout(context.Background(), lockWait)
	defer cancel()
	if err := l.Wait(ctx, lockWait); err != nil {
		return fmt.Errorf("shown: lock %s: %w", Dir(root), err)
	}
	defer l.Unlock()
	return fn()
}

// readSeen is the last revision the owner opened id at: 0 when there is none or it does not parse.
func readSeen(dir, id string) int {
	b, err := os.ReadFile(filepath.Join(dir, id+".seen"))
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// validID: id is 4 characters of the alphabet.
func validID(id string) bool {
	if len(id) != idLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		if strings.IndexByte(idAlphabet, id[i]) < 0 {
			return false
		}
	}
	return true
}

// newID draws a random id no record in dir has.
func newID(dir string) (string, error) {
	var b [idLen]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		id := make([]byte, idLen)
		for i, x := range b {
			id[i] = idAlphabet[int(x)%len(idAlphabet)]
		}
		_, err := os.Lstat(filepath.Join(dir, string(id)+".json"))
		if errors.Is(err, os.ErrNotExist) {
			return string(id), nil
		}
		if err != nil {
			return "", err
		}
	}
}
