package shown

// The shown store: <root>/.obor/state/shown/ holds <id>.json (the record), <id>.<rev> (the content; a page of several
// images has <id>.<rev>.<n>, n from 1) and <id>.seen (the last revision the owner opened). obor show writes the first two
// under the folder's lock, the content first and the record's rename last (the commit), so a reader never sees a record
// without its content. No part asks serve or obor web.
//
// A reader trusts no record: the id is the file's name and matches its alphabet, the kind is one of the five, the
// size is the content's file, and a record that does not parse (or names missing content) is left out of the list.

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

// Shown is one shown page: its content's kind (image, images, markdown, text or html), an image's type (absent for the
// other kinds), title, resolved path, the agent and task it was shown for, when it was first shown and last updated
// (epoch seconds), its revision, the last revision the owner opened (0: never) and the content's size in bytes. A page of
// several images (kind images) has them in Images, in the order given; its Path is "" and its Bytes are theirs together.
// Stays is List's alone, computed and never stored: how many of its originals a delete would leave where they are.
type Shown struct {
	ID        string  `json:"id"`
	Kind      string  `json:"kind"`
	ImageType string  `json:"image_type,omitempty"`
	Images    []Image `json:"images,omitempty"`
	Title     string  `json:"title"`
	Path      string  `json:"path"`
	Agent     string  `json:"agent"`
	Task      string  `json:"task"`
	Shown     int64   `json:"shown"`
	Updated   int64   `json:"updated"`
	Rev       int     `json:"rev"`
	SeenRev   int     `json:"seen_rev"`
	Bytes     int64   `json:"bytes"`
	Stays     int     `json:"stays"`
}

// Image is one image of a page of several: its type, its file's resolved path and its size in bytes.
type Image struct {
	Type  string `json:"type"`
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// Show is a Put's input: the file to show, the further images of a page of several (More; none: a page of File alone),
// and the title, agent and task given for it.
type Show struct {
	File  string
	More  []string
	Title string
	Agent string
	Task  string
}

// record is the on-disk <id>.json: the Shown record without seen_rev (the <id>.seen file holds that), and with
// title_given (whether the title was given with --title).
type record struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	ImageType  string  `json:"image_type,omitempty"`
	Images     []Image `json:"images,omitempty"`
	Title      string  `json:"title"`
	TitleGiven bool    `json:"title_given"`
	Path       string  `json:"path"`
	Agent      string  `json:"agent"`
	Task       string  `json:"task"`
	Shown      int64   `json:"shown"`
	Updated    int64   `json:"updated"`
	Rev        int     `json:"rev"`
	Bytes      int64   `json:"bytes"`
}

// page is the record as the Shown its readers get, last opened at revision seen.
func (r record) page(seen int) Shown {
	return Shown{ID: r.ID, Kind: r.Kind, ImageType: r.ImageType, Images: r.Images, Title: r.Title, Path: r.Path, Agent: r.Agent,
		Task: r.Task, Shown: r.Shown, Updated: r.Updated, Rev: r.Rev, SeenRev: seen, Bytes: r.Bytes}
}

// contents are the record's content files in dir's naming, <id>.<rev> or, one per image, <id>.<rev>.<n>.
func (r record) contents() []string {
	name := fmt.Sprintf("%s.%d", r.ID, r.Rev)
	if r.Kind != kindImages {
		return []string{name}
	}
	names := make([]string, len(r.Images))
	for i := range names {
		names[i] = fmt.Sprintf("%s.%d", name, i+1)
	}
	return names
}

// commit writes the record's contents, then the record, each to a temp name that is renamed: the record's rename is
// the commit.
func (r record) commit(dir string, contents [][]byte) error {
	for i, name := range r.contents() {
		if err := project.WriteAtomic(filepath.Join(dir, name), contents[i]); err != nil {
			return err
		}
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return project.WriteAtomic(filepath.Join(dir, r.ID+".json"), b)
}

// Dir is the shown folder of the project at root: <root>/.obor/state/shown.
func Dir(root string) string { return filepath.Join(project.StateDir(root), "shown") }

// Put keeps a copy of s.File and its record in root's shown folder, under the folder's lock. The file is admitted
// (admit), its title cleaned or derived, the page of the same resolved path and task updated (rev + 1, keeping
// the old title only when it was given) or a new page created. The old content goes after the commit. With s.More it is
// putImages.
func Put(root string, s Show, now time.Time) (Shown, error) {
	if len(s.More) > 0 {
		return putImages(root, s, now)
	}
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
		if err := rec.commit(dir, [][]byte{data}); err != nil {
			return err
		}
		if oldContent != "" {
			_ = os.Remove(oldContent)
		}
		out = rec.page(seen)
		return nil
	})
	if err != nil {
		return Shown{}, err
	}
	return out, nil
}

// putImages is Put of several images: always a new page. Every image is admitted before anything is written, so one
// refusal stores nothing. With no title it is named after the first file and how many more there are.
func putImages(root string, s Show, now time.Time) (Shown, error) {
	contents, images, total, err := admitImages(append([]string{s.File}, s.More...))
	if err != nil {
		return Shown{}, err
	}
	title := cleanTitle(s.Title)
	rec := record{Kind: kindImages, Images: images, Title: title, TitleGiven: title != "", Agent: s.Agent, Task: s.Task,
		Shown: now.Unix(), Updated: now.Unix(), Rev: 1, Bytes: total}
	if title == "" {
		rec.Title = cleanTitle(fmt.Sprintf("%s and %d more", filepath.Base(s.File), len(s.More)))
	}
	if err := withLock(root, func() error {
		dir := Dir(root)
		id, err := newID(dir)
		if err != nil {
			return err
		}
		rec.ID = id
		return rec.commit(dir, contents)
	}); err != nil {
		return Shown{}, err
	}
	return rec.page(0), nil
}

// List is the pages in root's shown folder, last shown first. A record that does not parse or names missing content is
// left out.
func List(root string) ([]Shown, error) {
	pages, err := list(Dir(root))
	bases := tempBases()
	for i := range pages {
		pages[i].Stays = pages[i].staying(bases)
	}
	return pages, err
}

// list is List on dir, without Stays.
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

// readRecord reads dir's record of id, the file's name: a parsed record with a valid kind and revision, an image type
// of the table for an image and for each of several, and as many of those as a page takes. ok false: unreadable,
// unparsable or invalid.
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
	if rec.Kind != kindImages {
		rec.Images = nil
	} else if len(rec.Images) < 2 || len(rec.Images) > maxImages {
		return record{}, false
	}
	for _, im := range rec.Images {
		if !validImageType(im.Type) {
			return record{}, false
		}
	}
	rec.ID = id
	return rec, true
}

// measure sets the record's sizes to its content files' in dir; false when one is missing.
func (r *record) measure(dir string) bool {
	r.Bytes = 0
	for i, name := range r.contents() {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil || !fi.Mode().IsRegular() {
			return false
		}
		r.Bytes += fi.Size()
		if r.Kind == kindImages {
			r.Images[i].Bytes = fi.Size()
		}
	}
	return true
}

// load reads one page of dir by id: its record and current content's size. When the
// content the record names is missing, the record is read again: a concurrent Put may have committed a new revision
// and removed the old content, so the read retries while the revision changes (bounded). ok false only when the
// record does not parse or still names missing content.
func load(dir, id string) (Shown, bool) {
	for tries := 0; tries < loadTries; tries++ {
		rec, ok := readRecord(dir, id)
		if !ok {
			return Shown{}, false
		}
		if rec.measure(dir) {
			return rec.page(readSeen(dir, id)), true
		}
		next, ok := readRecord(dir, id)
		if !ok || next.Rev == rec.Rev {
			return Shown{}, false
		}
	}
	return Shown{}, false
}

// Open opens the content of id at rev in root's shown folder: ErrNone when there is no such page or revision, and for
// a page of several images (OpenImage opens each of those).
func Open(root, id string, rev int) (*os.File, Shown, error) {
	sh, ok := loadRev(root, id, rev)
	if !ok || sh.Kind == kindImages {
		return nil, Shown{}, ErrNone
	}
	f, size, err := openContent(root, fmt.Sprintf("%s.%d", id, rev))
	if err != nil {
		return nil, Shown{}, err
	}
	sh.Bytes = size
	return f, sh, nil
}

// OpenImage opens image n (from 1, in the order given) of the page of several images id at rev: ErrNone when there is
// no such page or revision, when the page is of another kind, and when it has no image n.
func OpenImage(root, id string, rev, n int) (*os.File, Image, error) {
	sh, ok := loadRev(root, id, rev)
	if !ok || n < 1 || n > len(sh.Images) {
		return nil, Image{}, ErrNone
	}
	f, size, err := openContent(root, fmt.Sprintf("%s.%d.%d", id, rev, n))
	if err != nil {
		return nil, Image{}, err
	}
	im := sh.Images[n-1]
	im.Bytes = size
	return f, im, nil
}

// loadRev is the page id of root when its current revision is rev.
func loadRev(root, id string, rev int) (Shown, bool) {
	if !validID(id) || rev < 1 {
		return Shown{}, false
	}
	sh, ok := load(Dir(root), id)
	return sh, ok && sh.Rev == rev
}

// openContent opens the content file name of root's shown folder and says its size: ErrNone when it is gone or no
// regular file.
func openContent(root, name string) (*os.File, int64, error) {
	f, err := os.Open(filepath.Join(Dir(root), name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, ErrNone
	}
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, 0, ErrNone
	}
	return f, fi.Size(), nil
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

// Delete removes the pages ids: the temporary ones of each page's originals (fateOf) and its record, then their content
// and seen files. Every id is checked before anything is removed: one not in the alphabet is ErrNone. An id with no page
// is a no-op. A file that cannot be removed does not stop the rest, and the errors come back together; an original that
// cannot be removed keeps its page, and a record that stays keeps its content.
func Delete(root string, ids []string) error { return deletePages(root, ids, tempBases()) }

// deletePages is Delete with the temp folders bases.
func deletePages(root string, ids, bases []string) error {
	for _, id := range ids {
		if !validID(id) {
			return fmt.Errorf("invalid id %q: %w", id, ErrNone)
		}
	}
	return withLock(root, func() error {
		dir := Dir(root)
		var errs []error
		remove := func(name string) bool {
			err := os.Remove(filepath.Join(dir, name))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
				return false
			}
			return true
		}
		gone := map[string]bool{}
		for _, id := range ids {
			if rec, ok := readRecord(dir, id); ok {
				if _, kept := rec.page(0).removeOriginals(bases); len(kept) > 0 {
					errs = append(errs, kept...)
					continue
				}
			}
			gone[id] = remove(id + ".json")
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, e := range ents {
			id, rest, _ := strings.Cut(e.Name(), ".")
			if gone[id] && (rest == "seen" || isContent(rest)) {
				remove(e.Name())
			}
		}
		return errors.Join(errs...)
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
