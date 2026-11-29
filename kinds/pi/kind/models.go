package kind

import (
	"bytes"
	"context"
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

// ModelsFile is a start's cached `pi --list-models` output, relative to HOME: pi's own model list, one file for every
// project and lane (~/.obor/pi/models).
const ModelsFile = ".obor/pi/models"

// modelsLimit bounds `pi --list-models`: the list is local (the form runs no agent) and answers well under a second,
// and the cap keeps a hung pi under the start call's own 5 s.
const modelsLimit = 4 * time.Second

// piModels is `pi --list-models` on the agent's PATH, in its own process group (a wrapper that leaves a child behind is
// killed with it): its table, or an error naming the failure (a non-zero exit with its stderr's last line, a timeout,
// no `pi` on PATH).
func piModels() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), modelsLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, Name, "--list-models")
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
		return nil, fmt.Errorf("exit %d: %s", ee.ExitCode(), why)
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

// modelList is the list a start's check reads: `pi --list-models`'s live answer (kept as the cached list when store is
// set), else the last good list. from names where the list came from (checkModel's refusal says so). warn is the line
// the start logs: a live check that gave no list at all and no cached one (the model goes unchecked), or one that falls
// back to the cache. A live answer with no model in it is no list and replaces no cache.
func modelList(home string, models func() ([]byte, error), store bool) (list []model, from, warn string) {
	out, err := models()
	if err == nil {
		if list = parseModels(out); len(list) > 0 {
			if store {
				keepModels(home, out)
			}
			return list, "the live list", ""
		}
		err = errors.New("no model listed")
	}
	if cached, ok := cachedModels(home); ok {
		from = "the cached list in " + modelsCache(home)
		return parseModels(cached), from, fmt.Sprintf("WARN pi --list-models: %v: the start checks %s", err, from)
	}
	where := "no cached list: the start names no HOME"
	if p := modelsCache(home); p != "" {
		where = "no cached list in " + p
	}
	return nil, "", fmt.Sprintf("WARN pi --list-models: %v and %s: the start's model is unchecked", err, where)
}

// modelsCache is the file of home's cached model list ("" : no HOME, so no cache).
func modelsCache(home string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(home, filepath.FromSlash(ModelsFile))
}

// cachedModels is the cached model list under home and whether there is one (no HOME, no file, or a file that names no
// model: none).
func cachedModels(home string) ([]byte, bool) {
	p := modelsCache(home)
	if p == "" {
		return nil, false
	}
	b, err := os.ReadFile(p)
	if err != nil || len(parseModels(b)) == 0 {
		return nil, false
	}
	return b, true
}

// keepModels writes out as home's cached model list: best effort (a cache obor cannot write is no start's failure),
// through a temp file and a rename, so a start reading it at the same time reads a whole list or none.
func keepModels(home string, out []byte) {
	p := modelsCache(home)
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
}

// idsMax bounds the ids a start's refusal names: pi's own list fits, and a list that outgrows it is cut rather than
// making an unbounded error line.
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

// checkModel is why a start cannot name id: the list (from) does not hold it. "" : the id is in the list. The refusal
// names the list and the ids it held on one line, so a failed start shows what the check read.
func checkModel(list []model, id, from string) string {
	if slices.ContainsFunc(list, func(m model) bool { return m.id == id }) {
		return ""
	}
	return fmt.Sprintf("model %s is not in pi --list-models (%s: %s; models.<name>.id names a provider/id the list shows)",
		id, from, idLine(list))
}
