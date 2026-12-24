package shown

// The files a show admits: resolve symlinks, a regular file only, the size limit, the secret names and folders of
// docs/research/obor-show-advice.md §4, the kind by the name the agent gave (png, jpg, jpeg, gif, webp, avif, svg an
// image; .md markdown; .html and .htm HTML; any other file that is valid UTF-8 text), then the title.

import (
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The size limits, by kind: an image 20 MB, the rest 2 MB. A page of several images takes 12, 40 MB together.
const (
	maxImage      = 20 << 20
	maxText       = 2 << 20
	maxImages     = 12
	maxImagesSize = 40 << 20
)

// The five kinds a page names; kindImages is a page of several images.
const (
	kindImage    = "image"
	kindImages   = "images"
	kindMarkdown = "markdown"
	kindText     = "text"
	kindHTML     = "html"
)

var errTooLarge = errors.New("file over the limit")

// imageTypes is the one table of image extensions and their types, by the name the agent gave.
var imageTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".avif": "image/avif",
	".svg":  "image/svg+xml",
}

// detectImageTypes are the image extensions whose bytes http.DetectContentType knows: a file with one of these names
// must hold its table type. AVIF and SVG are not checked here.
var detectImageTypes = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
}

// imageTypeOf is the image type for the name the agent gave, "" when its extension is not an image's.
func imageTypeOf(name string) string {
	return imageTypes[strings.ToLower(filepath.Ext(name))]
}

// validImageType: a type of the image table.
func validImageType(typ string) bool {
	for _, t := range imageTypes {
		if t == typ {
			return true
		}
	}
	return false
}

// kindOf is the kind of a file by the name the agent gave: an image extension, .md, .html/.htm, else text.
func kindOf(name string) string {
	if imageTypeOf(name) != "" {
		return kindImage
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md":
		return kindMarkdown
	case ".html", ".htm":
		return kindHTML
	default:
		return kindText
	}
}

// validKind: one of the five kinds.
func validKind(kind string) bool {
	return kind == kindImage || kind == kindImages || kind == kindMarkdown || kind == kindText || kind == kindHTML
}

// admit reads the file at file for a show: the bytes, the kind and image type from the name the agent gave, and the
// resolved full path. Every refusal is one line naming the limit, the kinds or the rule.
func admit(file string) (data []byte, kind, imageType, path string, err error) {
	if file == "" {
		return nil, "", "", "", errors.New("refused: no file given")
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, "", "", "", fmt.Errorf("refused: %s: %s", oneLine(file), oneLine(err.Error()))
	}
	path, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, "", "", "", fmt.Errorf("refused: %s: %s", oneLine(file), oneLine(err.Error()))
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, "", "", "", fmt.Errorf("refused: %s: %s", oneLine(file), oneLine(err.Error()))
	}
	if !fi.Mode().IsRegular() {
		return nil, "", "", "", fmt.Errorf("refused: not a regular file: %s", oneLine(file))
	}
	kind = kindOf(file)
	if kind == kindImage {
		imageType = imageTypeOf(file)
	}
	limit := int64(maxText)
	if kind == kindImage {
		limit = maxImage
	}
	if fi.Size() > limit {
		return nil, "", "", "", refuseSize(kind, file)
	}
	if rule, secret := secretRule(path, homeDir()); secret {
		return nil, "", "", "", fmt.Errorf("refused: secret file (%s): %s", rule, oneLine(file))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", "", "", fmt.Errorf("refused: %s: %s", oneLine(file), oneLine(err.Error()))
	}
	data, err = io.ReadAll(io.LimitReader(f, limit+1))
	f.Close()
	if err != nil {
		return nil, "", "", "", fmt.Errorf("refused: %s: %s", oneLine(file), oneLine(err.Error()))
	}
	if int64(len(data)) > limit {
		return nil, "", "", "", refuseSize(kind, file)
	}
	if err := checkKind(kind, file, data); err != nil {
		return nil, "", "", "", err
	}
	return data, kind, imageType, path, nil
}

// admitImages admits the files of a page of several images, in order, each as admit does: their bytes, their types,
// paths and sizes, and the size of all. The first refusal ends it.
func admitImages(files []string) (contents [][]byte, images []Image, total int64, err error) {
	if len(files) > maxImages {
		return nil, nil, 0, fmt.Errorf("refused: %d images, over the limit of %d on one page", len(files), maxImages)
	}
	for _, file := range files {
		if kindOf(file) != kindImage {
			return nil, nil, 0, fmt.Errorf("refused: several files on one page must all be images: %s", oneLine(file))
		}
		data, _, imageType, path, err := admit(file)
		if err != nil {
			return nil, nil, 0, err
		}
		if total += int64(len(data)); total > maxImagesSize {
			return nil, nil, 0, fmt.Errorf("refused: images over the 40 MB limit of one page together, at %s", oneLine(file))
		}
		contents = append(contents, data)
		images = append(images, Image{Type: imageType, Path: path, Bytes: int64(len(data))})
	}
	return contents, images, total, nil
}

// refuseSize is the refusal for a file over its kind's size limit.
func refuseSize(kind, file string) error {
	if kind == kindImage {
		return fmt.Errorf("refused: image over the 20 MB limit: %s", oneLine(file))
	}
	return fmt.Errorf("refused: %s over the 2 MB limit: %s", kind, oneLine(file))
}

// checkKind refuses an image whose known bytes are another type, and a markdown, HTML or text file that is not
// UTF-8 text.
func checkKind(kind, file string, data []byte) error {
	base := oneLine(filepath.Base(file))
	if kind == kindImage {
		ext := strings.ToLower(filepath.Ext(file))
		if !detectImageTypes[ext] {
			return nil
		}
		want := imageTypes[ext]
		if got := http.DetectContentType(data); got != want {
			return fmt.Errorf("refused: %s holds %s, but its name says %s", base, got, want)
		}
		return nil
	}
	if !utf8.Valid(data) {
		return fmt.Errorf("refused: %s is not UTF-8 text (a page is an image, markdown, HTML or UTF-8 text)", base)
	}
	return nil
}

// secretNames are the rules refused by file name, in order: each matches the lower-cased base name and prints its
// rule. The .env examples stay allowed.
var secretNames = []struct {
	rule  string
	match func(base string) bool
}{
	{"name .env", func(base string) bool { return base == ".env" }},
	{"name .env.*", func(base string) bool {
		return strings.HasPrefix(base, ".env.") && !slices.Contains([]string{".env.example", ".env.sample", ".env.template"}, base)
	}},
	{"name *.env", func(base string) bool { return strings.HasSuffix(base, ".env") }},
	{"name .envrc", func(base string) bool { return base == ".envrc" }},
	{"name .dev.vars", func(base string) bool { return base == ".dev.vars" }},
	{"name .npmrc", func(base string) bool { return base == ".npmrc" }},
	{"name .pypirc", func(base string) bool { return base == ".pypirc" }},
	{"name .git-credentials", func(base string) bool { return base == ".git-credentials" }},
	{"name .pgpass", func(base string) bool { return base == ".pgpass" }},
	{"name *.pem", func(base string) bool { return strings.HasSuffix(base, ".pem") }},
	{"name *.key", func(base string) bool { return strings.HasSuffix(base, ".key") }},
	{"name .netrc", func(base string) bool { return base == ".netrc" }},
	{"name id_rsa*", func(base string) bool { return strings.HasPrefix(base, "id_rsa") }},
	{"name id_ed25519*", func(base string) bool { return strings.HasPrefix(base, "id_ed25519") }},
	{"name id_ecdsa*", func(base string) bool { return strings.HasPrefix(base, "id_ecdsa") }},
	{"name id_dsa*", func(base string) bool { return strings.HasPrefix(base, "id_dsa") }},
	{"name *.p12", func(base string) bool { return strings.HasSuffix(base, ".p12") }},
	{"name *.pfx", func(base string) bool { return strings.HasSuffix(base, ".pfx") }},
	{"name *.tfstate", func(base string) bool { return strings.HasSuffix(base, ".tfstate") }},
	{"name auth.json", func(base string) bool { return base == "auth.json" }},
	{"name credentials*", func(base string) bool { return strings.HasPrefix(base, "credentials") }},
	{"name client_secret*", func(base string) bool { return strings.HasPrefix(base, "client_secret") }},
	{"name service-account*", func(base string) bool { return strings.HasPrefix(base, "service-account") }},
}

// secretRule is why path is refused as a secret file, by name or by folder: the accident guard of §4. path is
// resolved; a listed folder and the settings file are matched as written and with their own symlinks resolved; home
// "" skips the folder rules.
func secretRule(path, home string) (rule string, secret bool) {
	base := strings.ToLower(filepath.Base(path))
	for _, name := range secretNames {
		if name.match(base) {
			return name.rule, true
		}
	}
	if home == "" {
		return "", false
	}
	for _, dir := range []string{".ssh", ".aws", ".gnupg", ".config", ".codex", ".claude", filepath.Join(".obor", "plugins"), ".docker", ".kube", ".gemini"} {
		written := filepath.Join(home, dir)
		if under(path, written) {
			return "folder ~/" + filepath.ToSlash(dir), true
		}
		if resolved, err := filepath.EvalSymlinks(written); err == nil && resolved != written && under(path, resolved) {
			return "folder ~/" + filepath.ToSlash(dir), true
		}
	}
	for _, file := range []string{filepath.Join(".obor", "settings.json"), ".claude.json"} {
		written := filepath.Join(home, file)
		if path == written {
			return "file ~/" + filepath.ToSlash(file), true
		}
		if resolved, err := filepath.EvalSymlinks(written); err == nil && resolved != written && path == resolved {
			return "file ~/" + filepath.ToSlash(file), true
		}
	}
	return "", false
}

// under is path inside dir (both clean absolute paths).
func under(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// homeDir is the user's home with symlinks resolved; "" when it cannot be read.
func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		return resolved
	}
	return filepath.Clean(home)
}

// oneLine is s without control characters, so a refusal or a message stays one line.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// titleMax is the longest title kept, in characters.
const titleMax = 200

// cleanTitle is a title as a page keeps it: control characters out, trimmed, at most 200 characters.
func cleanTitle(s string) string {
	out := strings.TrimSpace(oneLine(s))
	if r := []rune(out); len(r) > titleMax {
		out = strings.TrimSpace(string(r[:titleMax]))
	}
	return out
}

// deriveTitle is a page's title when none was given: a markdown file's first "#" heading, an HTML file's <title>,
// else the file name the agent gave.
func deriveTitle(kind string, data []byte, name string) string {
	var title string
	switch kind {
	case kindMarkdown:
		title = markdownTitle(string(data))
	case kindHTML:
		title = htmlTitle(string(data))
	}
	if title = cleanTitle(title); title == "" {
		title = cleanTitle(name)
	}
	return title
}

// markdownTitle is the first level-1 ATX heading of markdown, outside fenced code blocks.
func markdownTitle(text string) string {
	fence := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimLeft(line, " ")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = !fence
			continue
		}
		if fence {
			continue
		}
		if strings.HasPrefix(trimmed, "# ") {
			if title := strings.TrimSpace(trimmed[2:]); title != "" {
				return title
			}
		}
	}
	return ""
}

// htmlTitle is the text of an HTML file's first <title> element.
func htmlTitle(text string) string {
	lower := strings.ToLower(text)
	i := strings.Index(lower, "<title")
	if i < 0 {
		return ""
	}
	rest := text[i+len("<title"):]
	if rest == "" {
		return ""
	}
	if c := rest[0]; c != '>' && c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '/' {
		return ""
	}
	open := strings.IndexByte(rest, '>')
	if open < 0 {
		return ""
	}
	body := rest[open+1:]
	end := strings.Index(strings.ToLower(body), "</title>")
	if end < 0 {
		return ""
	}
	return html.UnescapeString(body[:end])
}
