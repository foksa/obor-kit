package kind

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"obor/internal/agents"
)

// Catalog is the efforts `codex debug models` lists for each model, by slug, in the catalog's order.
type Catalog map[string][]string

// ParseCatalog is out, a `codex debug models` answer, as the efforts each model lists. A model with no slug and a
// level with no effort are left out: they name nothing a start can match.
func ParseCatalog(out []byte) (Catalog, error) {
	var r struct {
		Models []struct {
			Slug   string `json:"slug"`
			Levels []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, err
	}
	cat := Catalog{}
	for _, m := range r.Models {
		if m.Slug == "" {
			continue
		}
		list := make([]string, 0, len(m.Levels))
		for _, l := range m.Levels {
			if l.Effort != "" {
				list = append(list, l.Effort)
			}
		}
		cat[m.Slug] = list
	}
	return cat, nil
}

// catalogLimit bounds one `codex debug models` run: the answer is local (the bundled catalog is a few milliseconds),
// and a first run that fetches it is capped well under the efforts call's own 10 s, twice for a retry.
const catalogLimit = 4 * time.Second

// readCatalog is the catalog run states: run false (the fetched catalog), else run true (`--bundled`, the catalog of the
// installed package) when the first run fails or its answer does not parse. source names the command that answered.
func readCatalog(run func(bundled bool) ([]byte, error)) (cat Catalog, source string, err error) {
	for _, attempt := range []struct {
		bundled bool
		source  string
	}{
		{false, "codex debug models"},
		{true, "codex debug models --bundled"},
	} {
		var out []byte
		if out, err = run(attempt.bundled); err != nil {
			err = fmt.Errorf("%s: %w", attempt.source, err)
			continue
		}
		if cat, err = ParseCatalog(out); err == nil && len(cat) > 0 {
			return cat, attempt.source, nil
		}
		if err == nil {
			err = errors.New("lists no model")
		}
		err = fmt.Errorf("%s: %w", attempt.source, err)
	}
	return nil, "", err
}

// binary is the codex executable a catalog was read from: its resolved path, size and mtime.
type binary struct {
	path        string
	size, mtime int64
}

// catalogMemo is the catalog this process read from one codex binary: a CLI update (another binary) reads it again.
// The catalog changes without a binary change, so it has no file cache; a process's checks share one read. A read
// that fails is not kept: the next call tries again.
type catalogMemo struct {
	sync.Mutex
	bin    binary
	cat    Catalog
	source string
	ok     bool
}

// read is the catalog from bin, read through read: the memo's success for that binary, else a read, kept only when it
// succeeds.
func (m *catalogMemo) read(bin binary, read func(bundled bool) ([]byte, error)) (Catalog, string, error) {
	m.Lock()
	defer m.Unlock()
	if m.ok && m.bin == bin {
		return m.cat, m.source, nil
	}
	cat, source, err := readCatalog(read)
	if err != nil {
		return nil, "", err
	}
	m.bin, m.cat, m.source, m.ok = bin, cat, source, true
	return cat, source, nil
}

// catalogCache is this process's catalog read.
var catalogCache catalogMemo

// catalog is the catalog the codex on PATH states, read once per process and binary: the model's efforts, where it
// came from, or the read's error (retried by the next call).
func catalog() (Catalog, string, error) {
	bin, err := codexBinary()
	if err != nil {
		return nil, "", err
	}
	return catalogCache.read(bin, func(bundled bool) ([]byte, error) {
		return runCatalog(bin.path, bundled)
	})
}

// codexBinary is codex's binary on PATH, symlinks followed, with its size and mtime.
func codexBinary() (binary, error) {
	path, err := exec.LookPath(Name)
	if err == nil {
		path, err = filepath.EvalSymlinks(path)
	}
	if err != nil {
		return binary{}, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return binary{}, err
	}
	return binary{path: path, size: fi.Size(), mtime: fi.ModTime().UnixNano()}, nil
}

// runCatalog is `codex debug models` at path (`--bundled` for the catalog of the installed package), in its own
// process group (a wrapper that leaves a child behind is killed with it), under catalogLimit: its answer, or an error
// naming the failure (a timeout, a non-zero exit with its stderr's last line, no binary).
func runCatalog(path string, bundled bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), catalogLimit)
	defer cancel()
	args := []string{"debug", "models"}
	if bundled {
		args = append(args, "--bundled")
	}
	cmd := exec.CommandContext(ctx, path, args...)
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
	cmd.WaitDelay = time.Second // a group that held the pipes: gone well within the efforts call's 10 s
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, errors.New("no reply within " + catalogLimit.String())
	case errors.As(err, &ee):
		why := agents.LastLine(stderr.String())
		if why == "" {
			why = "no stderr"
		}
		return nil, fmt.Errorf("exit %d: %s", ee.ExitCode(), why)
	case err != nil:
		return nil, err
	}
	return stdout.Bytes(), nil
}

// efforts is the efforts call: the efforts codex's catalog lists for the start's model (in.Model, else the one its
// args name), where the catalog came from, and a warning when the catalog lacks the model (its effort passes
// unchecked).
func efforts(in request, cat func() (Catalog, string, error)) map[string]any {
	c, source, err := cat()
	if err != nil {
		return map[string]any{"warning": fmt.Sprintf("could not read the efforts codex takes (%v)", err)}
	}
	model := in.Model
	if model == "" {
		model = modelOf(in.Args)
	}
	if model == "" {
		return map[string]any{"source": source,
			"warning": fmt.Sprintf("the start names no model (%s): its effort goes unchecked", source)}
	}
	list, ok := c[model]
	if !ok {
		return map[string]any{"source": source,
			"warning": fmt.Sprintf("the model catalog lists no model %q (%s): its effort goes unchecked", model, source)}
	}
	return map[string]any{"efforts": list, "source": source}
}

// modelOf is the model the type's args name (-m <id>, --model <id>, or either with =), "" for none.
func modelOf(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-m" || a == "--model":
			if i+1 < len(args) {
				return args[i+1]
			}
		case strings.HasPrefix(a, "--model="):
			return strings.TrimPrefix(a, "--model=")
		case strings.HasPrefix(a, "-m="):
			return strings.TrimPrefix(a, "-m=")
		}
	}
	return ""
}
