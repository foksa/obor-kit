package kind

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// model is one row of `pi --list-models`: the id a start's model ref names, provider/model.
type model struct{ id string }

// ModelsDir is where a start keeps its cached `pi --list-models` output, relative to HOME: one file per key
// (`models-<hash>`, ModelsCache), since a list made with another configuration's args or model or in another dir is no
// answer for this start.
const ModelsDir = ".obor/pi"

// modelsLimit bounds `pi --list-models`: the list is local (the form runs no agent) and answers well under a second,
// and the cap keeps a hung pi under the start call's own 5 s.
const modelsLimit = 4 * time.Second

// piModels is `pi --approve --list-models` on the agent's PATH with args (the type's and the start's model, minus the
// effort) and in dir (the start's), in its own process group (a wrapper that leaves a child behind is killed with it):
// its table, or an error naming the failure (a non-zero exit with its stderr's last line, a timeout, no `pi` on PATH).
// The error holds no arg value: the CLI's line may echo one (--api-key's key) and is redacted. --approve is the
// launch's own trust: without it a project extension's provider is not listed, and the start warns about a model its
// launch runs.
func piModels(args []string, dir string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), modelsLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, Name, append(append(slices.Clone(fixedArgs), "--list-models"), args...)...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			if errors.Is(err, syscall.ESRCH) {
				return os.ErrProcessDone
			}
			return err
		}
		return nil
	}
	cmd.WaitDelay = time.Second // a group that held the pipes: gone well within the start's 5 s
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, errors.New("no reply within " + modelsLimit.String())
	case errors.As(err, &ee):
		why := lastLine(stderr.String())
		if why == "" {
			why = "no stderr"
		}
		return nil, fmt.Errorf("exit %d: %s", ee.ExitCode(), noArgValues(why, args))
	case err != nil:
		return nil, err
	}
	return stdout.Bytes(), nil
}

// lastLine is text's last non-blank line, trimmed ("" none): pi's list may follow a notice, and a failure's own line
// may follow one too.
func lastLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			return s
		}
	}
	return ""
}

// parseModels is `pi --list-models`'s table as the models it lists: one line per model, its provider and its model id
// first, then the row's columns (context, max-out, thinking, images). The header line, a blank line and a notice are no
// model: a row's third and fourth words are token counts (formatTokenCount: 1M, 200K, 128K).
func parseModels(out []byte) []model {
	var list []model
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || !sizeRE.MatchString(f[2]) || !sizeRE.MatchString(f[3]) {
			continue
		}
		list = append(list, model{id: f[0] + "/" + f[1]})
	}
	return list
}

// sizeRE is a token count of pi's table: a number, with K or M for thousands or millions.
var sizeRE = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?[KM]?$`)

// modelList is the list a start's check reads: `pi --list-models` with args (the type's, minus the effort) and the
// start's model, in dir (the start's), kept as this key's cached list when store is set, else that key's last good
// list. The model is in the run because pi binds an inline --api-key to the provider it names, and a list without it
// holds no model that key makes available; it is in the key so a list made for another model is never read. from names
// where the list came from (checkModel's warning says so). warn is the line the start logs: a live check that gave no
// list at all and no cached one (the model goes unchecked), or one that falls back to the cache. A live answer with no
// model in it is no list and replaces no cache.
func modelList(home, dir string, args []string, model string, models func([]string, string) ([]byte, error), store bool) (list []model, from, warn string) {
	p := ModelsCache(home, dir, args, model)
	run := args
	if model != "" {
		run = append(slices.Clone(args), "--model", model)
	}
	out, err := models(run, dir)
	if err == nil {
		if list = parseModels(out); len(list) > 0 {
			if store {
				keepModels(p, out)
			}
			return list, "the live list", ""
		}
		err = errors.New("no model listed")
	}
	if cached, ok := cachedModels(p); ok {
		from = "the cached list in " + p
		return parseModels(cached), from, fmt.Sprintf("WARN pi --list-models: %v: the start checks %s", err, from)
	}
	where := "no cached list: the start names no HOME"
	if p != "" {
		where = "no cached list in " + p
	}
	return nil, "", fmt.Sprintf("WARN pi --list-models: %v and %s: the start's model is unchecked", err, where)
}

// ModelsCache is the file of home's cached model list for a start with dir whose list runs with args and model ("" : no
// HOME, so no cache). The name holds the key's hash alone, so no arg value, dir or model reaches a file name or a
// message: a list another configuration made is never read.
func ModelsCache(home, dir string, args []string, model string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(home, filepath.FromSlash(ModelsDir), "models-"+modelsKey(dir, args, model))
}

// modelsKey is a start's cache key: a hash of dir, the args the list runs with and its model.
func modelsKey(dir string, args []string, model string) string {
	h := sha256.New()
	h.Write([]byte("dir\x00" + dir + "\x00"))
	for _, a := range args {
		h.Write([]byte("arg\x00" + a + "\x00"))
	}
	h.Write([]byte("model\x00" + model + "\x00"))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// noArgValues is text with every value args gives a pi option replaced by "…": the CLI may echo an argument
// (--api-key's key) in its own error line, and a warning names no arg value.
func noArgValues(text string, args []string) string {
	for i := 0; i < len(args); i++ {
		if i+1 < len(args) && slices.Contains(headlessValueOpts, args[i]) {
			if args[i+1] != "" {
				text = strings.ReplaceAll(text, args[i+1], "…")
			}
			i++
			continue
		}
		for _, opt := range headlessValueOpts {
			if v, ok := strings.CutPrefix(args[i], opt+"="); ok && v != "" {
				text = strings.ReplaceAll(text, v, "…")
			}
		}
	}
	return text
}

// cachedModels is the cached model list at p and whether there is one (no path, no file, or a file that names no
// model: none).
func cachedModels(p string) ([]byte, bool) {
	if p == "" {
		return nil, false
	}
	b, err := os.ReadFile(p)
	if err != nil || len(parseModels(b)) == 0 {
		return nil, false
	}
	return b, true
}

// keepModels writes out as p's cached model list: best effort (a cache obor cannot write is no start's failure),
// through a temp file and a rename, so a start reading it at the same time reads a whole list or none. The unkeyed
// `models` in its dir names no key's list and is removed with the write: no start reads it.
func keepModels(p string, out []byte) {
	if p == "" {
		return
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.CreateTemp(dir, "models-*")
	if err != nil {
		return
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.Write(out); err != nil {
		f.Close()
		return
	}
	if err := f.Close(); err != nil {
		return
	}
	if err := os.Chmod(name, 0o644); err != nil {
		return
	}
	os.Rename(name, p)
	os.Remove(filepath.Join(dir, "models"))
}

// idsMax bounds the ids a start's warning names: pi's own list fits, and a list that outgrows it is cut rather than
// making an unbounded line.
const idsMax = 600

// idLine is list's ids on one line, cut after idsMax bytes at an id's end with "…".
func idLine(list []model) string {
	ids := make([]string, len(list))
	for i, m := range list {
		ids[i] = m.id
	}
	line := strings.Join(ids, ", ")
	if len(line) <= idsMax {
		return line
	}
	line = line[:idsMax]
	if i := strings.LastIndex(line, ", "); i > 0 {
		line = line[:i]
	}
	return line + ", …"
}

// checkModel is why a start warns about id: the list (from) does not hold it. "" : the id is in the list. The warning
// names the list and the ids it held on one line, so a start shows what the check read; the start goes on, since pi
// itself is the authority on the models it can run.
func checkModel(list []model, id, from string) string {
	if slices.ContainsFunc(list, func(m model) bool { return m.id == id }) {
		return ""
	}
	return fmt.Sprintf("model %s is not in pi --list-models (%s: %s; models.<name>.id names a provider/id the list shows)",
		id, from, idLine(list))
}
