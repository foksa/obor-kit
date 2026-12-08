package main

// CC-S2's check. This file carries no build tag, so its tests run in `go test ./...`; the static tier that feeds it the
// installed binary is behind the conformance tag.

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ccS2: every event hooksFile names is a hook event of the installed claude. The hooks doc is online; the binary's
// strings are the offline proxy for its event list. An event name is a plain byte string in the bundle — packed
// unquoted in a table, or quoted — so the row matches each bare name as a substring.
func ccS2(r *run, hooksFile, path, where string) {
	b, err := os.ReadFile(hooksFile)
	if err != nil {
		r.report("FAIL", "CC-S2", hooksFile+": "+err.Error(), where)
		return
	}
	var f struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(b, &f); err != nil || len(f.Hooks) == 0 {
		r.report("FAIL", "CC-S2", hooksFile+" names no hook events", where)
		return
	}
	events := names(f.Hooks)
	if fi, err := os.Stat(path); err != nil || fi.Size() < 1<<20 {
		r.report("SKIP", "CC-S2", "claude at "+path+" is no single binary to read the event names from", where)
		return
	}
	found, err := binaryHas(path, events)
	if err != nil {
		r.report("FAIL", "CC-S2", "reading the claude binary: "+err.Error(), where)
		return
	}
	if gone := missing(events, found); len(gone) > 0 {
		r.report("FAIL", "CC-S2", "hook events "+hooksFile+" names but the claude binary does not: "+strings.Join(gone, ", "), where)
		return
	}
	r.report("PASS", "CC-S2", "the claude binary names every hook event "+hooksFile+" uses: "+strings.Join(events, ", ")+
		" (a substring match, not the online hooks doc)", where)
}

// binaryHas reports which needles occur in the file at path (symlinks followed), read in chunks.
func binaryHas(path string, needles []string) (map[string]bool, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(real)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	found := map[string]bool{}
	longest := 0
	for _, n := range needles {
		longest = max(longest, len(n))
	}
	buf := make([]byte, 0, 4<<20)
	chunk := make([]byte, 4<<20)
	for {
		n, err := f.Read(chunk)
		buf = append(buf, chunk[:n]...)
		for _, needle := range needles {
			if !found[needle] && bytes.Contains(buf, []byte(needle)) {
				found[needle] = true
			}
		}
		if err == io.EOF {
			return found, nil
		}
		if err != nil {
			return found, err
		}
		if keep := longest - 1; len(buf) > keep {
			buf = append(buf[:0], buf[len(buf)-keep:]...)
		}
	}
}

// missing is the needles not in found, in their order.
func missing(needles []string, found map[string]bool) []string {
	var out []string
	for _, n := range needles {
		if !found[n] {
			out = append(out, n)
		}
	}
	return out
}
