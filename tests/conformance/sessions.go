package main

// The live probes' session teardown: every session a probe starts is disposable, so a probe deletes the
// sessions it started when its throwaway dir closes, whatever the outcome was. This file carries no build
// tag, so the argv and guard tests (sessions_test.go) run in `go test ./...`; the labs and probes that call
// deleteProbeSessions are behind the conformance tag.
//
// The per-kind delete verbs live here alone: when the kinds gain their own session deletion (T-2051),
// deleteProbeSessions calls that instead and this file's runners go away. Until then: claude has no
// per-session verb, so its sessions go by `claude purge <cwd> -y` — fit here because every cwd is under
// the probe's own temp root, never a project's worktree, so no main-checkout entry is touched (the guard
// in claudePurge refuses any path outside the root); codex, opencode and agy delete one session by id;
// pi's session is its file, removed directly.
//
// Discovery is by the probe's temp root: a session is this probe's when its own record names a cwd (codex
// rollout, opencode session row, pi session header), a workspace under the root (agy's summaries), a
// transcript naming the root (agy's fallback), or a pi file under the root. The owner's sessions name
// other cwds and stay. A failure is a deleteWarning for the caller to print as WARN, never a probe
// failure; a kind whose CLI is not installed, or whose store does not exist, is skipped silently.

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"obor/internal/store"
)

// deleteWarning is one teardown delete that failed: kind's session id (a path for claude and pi), and why.
type deleteWarning struct {
	Kind, ID, Why string
}

// sessionDeleteArgv is kind's delete command for the session id: codex by uuid, opencode standalone, agy
// by conversation id. Claude (purged by cwd, claudePurgeArgv) and pi (its file is removed) have none.
func sessionDeleteArgv(kind, id string) []string {
	switch kind {
	case "codex":
		return []string{"codex", "delete", id, "--force"}
	case "opencode":
		return []string{"opencode", "--standalone", "session", "delete", id}
	case "agy":
		return []string{"agy", "conversations", "clean", id, "--yes"}
	}
	return nil
}

// claudePurgeArgv is the purge of one probe cwd.
func claudePurgeArgv(path string) []string { return []string{"claude", "purge", path, "-y"} }

// claudePurge is claudePurgeArgv(path) when path is strictly under root, else an error naming the refusal:
// purge deletes a project's entry in ~/.claude.json, so it runs only on the probe's own temp dirs.
func claudePurge(root, path string) ([]string, error) {
	if !underRoot(root, path) {
		return nil, fmt.Errorf("claude purge refused: %s is not under the probe temp root %s", path, root)
	}
	return claudePurgeArgv(path), nil
}

// underRoot reports path is strictly inside root, both cleaned: the root itself is not under it, and a
// sibling sharing a name prefix ("<root>-evil") is outside.
func underRoot(root, path string) bool {
	if root == "" || path == "" || !filepath.IsAbs(root) || !filepath.IsAbs(path) {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolvePath is path with symlinks resolved when it exists (the probe roots are), else its clean form.
func resolvePath(path string) string {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		return p
	}
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(path)
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func isFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// sortedUnique is list sorted with duplicates removed.
func sortedUnique(list []string) []string {
	sort.Strings(list)
	var out []string
	for _, s := range list {
		if len(out) == 0 || s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}

// deleteProbeSessions deletes every session the probes under root started, in each kind's store. It never
// fails the caller: each failure comes back as a deleteWarning.
func deleteProbeSessions(root string) []deleteWarning {
	root = resolvePath(root)
	var warns []deleteWarning
	warns = append(warns, purgeClaude(root)...)
	warns = append(warns, deleteCodex(root)...)
	warns = append(warns, deleteOpencode(root)...)
	warns = append(warns, deleteAgy(root)...)
	warns = append(warns, deletePi(root)...)
	return warns
}

// deleteRun runs argv with env's overrides (nil: the inherited environment) under d, its combined output.
func deleteRun(argv []string, env map[string]string, d time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if len(env) > 0 {
		cmd.Env = withEnv(os.Environ(), env)
	}
	b, err := cmd.CombinedOutput()
	return string(b), err
}

// withEnv is base with over's pairs replacing the entries of the same name.
func withEnv(base []string, over map[string]string) []string {
	out := make([]string, 0, len(base)+len(over))
	seen := map[string]bool{}
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if v, ok := over[k]; ok {
			out, seen[k] = append(out, k+"="+v), true
		} else {
			out = append(out, kv)
		}
	}
	for k, v := range over {
		if !seen[k] {
			out = append(out, k+"="+v)
		}
	}
	return out
}

// warnWhy is a failed delete's one line: the command's first output line, else the error's.
func warnWhy(out string, err error) string {
	if line := firstLineText(out); line != "" {
		return line
	}
	if err != nil {
		return firstLineText(err.Error())
	}
	return "no output"
}

func firstLineText(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

// readFirstLine is path's first line (bounded), false when it cannot be read.
func readFirstLine(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, _ := bufio.NewReader(io.LimitReader(f, 1<<20)).ReadBytes('\n')
	if len(b) == 0 {
		return "", false
	}
	return string(b), true
}

// freshDirs are the scratch dirs the dialog and answer probes start agents in: a "w" dir's children under
// root, at most four levels down (w/<kind>-<n>, answer/w/<kind>-n). The kit and .git trees are not walked.
func freshDirs(root string) []string {
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil || rel == "." {
			return nil
		}
		if d.Name() == ".git" || (rel == "kit" && d.Name() == "kit") {
			return filepath.SkipDir
		}
		if strings.Count(rel, string(filepath.Separator))+1 > 4 {
			return filepath.SkipDir
		}
		if filepath.Base(filepath.Dir(p)) == "w" {
			dirs = append(dirs, p)
		}
		return nil
	})
	return sortedUnique(dirs)
}

// probeCwds are the dirs under root a probe's agents ran in: the lab's main checkout and lane (when the
// root is a lab's), and every fresh dialog dir.
func probeCwds(root string) []string {
	var cwds []string
	for _, p := range []string{filepath.Join(root, "proj"), filepath.Join(root, "proj-wt", "L-01")} {
		if isDir(p) {
			cwds = append(cwds, p)
		}
	}
	return sortedUnique(append(cwds, freshDirs(root)...))
}

// purgeClaude purges each cwd claude may have run in under root: the lab's main and lane, and the dialogs'
// fresh claude dirs. A purge with no data exits 0, so a lab that never ran claude purges harmlessly.
func purgeClaude(root string) []deleteWarning {
	if _, err := exec.LookPath("claude"); err != nil {
		return nil
	}
	var warns []deleteWarning
	for _, dir := range claudeDirs(root) {
		argv, err := claudePurge(root, dir)
		if err != nil {
			warns = append(warns, deleteWarning{"claude", dir, err.Error()})
			continue
		}
		if out, err := deleteRun(argv, nil, time.Minute); err != nil {
			warns = append(warns, deleteWarning{"claude", dir, warnWhy(out, err)})
		}
	}
	return warns
}

func claudeDirs(root string) []string {
	var dirs []string
	for _, p := range []string{filepath.Join(root, "proj"), filepath.Join(root, "proj-wt", "L-01")} {
		if isDir(p) {
			dirs = append(dirs, p)
		}
	}
	for _, p := range freshDirs(root) {
		if strings.HasPrefix(filepath.Base(p), "claude-") {
			dirs = append(dirs, p)
		}
	}
	return sortedUnique(dirs)
}

// deleteCodex deletes, in each candidate CODEX_HOME (the lab's scratch home when it has one, and the
// user's), every session whose rollout names a cwd under root.
func deleteCodex(root string) []deleteWarning {
	if _, err := exec.LookPath("codex"); err != nil {
		return nil
	}
	homes := codexHomes(root)
	var warns []deleteWarning
	for _, home := range homes {
		for _, id := range codexIDs(home, root) {
			argv := sessionDeleteArgv("codex", id)
			if out, err := deleteRun(argv, map[string]string{"CODEX_HOME": home}, 30*time.Second); err != nil {
				warns = append(warns, deleteWarning{"codex", id, warnWhy(out, err)})
			}
		}
	}
	return warns
}

func codexHomes(root string) []string {
	var homes []string
	if p := filepath.Join(root, "codex-home"); isDir(p) {
		homes = append(homes, resolvePath(p))
	}
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(h, ".codex")
		}
	}
	if home != "" && isDir(home) {
		homes = append(homes, resolvePath(home))
	}
	return sortedUnique(homes)
}

// codexIDs are home's session ids whose rollout's cwd is under root, from each rollout's first line
// (only an agent's own cli session names one; a subagent's names none, and the parent's delete removes
// its children).
func codexIDs(home, root string) []string {
	files, _ := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*.jsonl"))
	var ids []string
	for _, f := range files {
		first, ok := readFirstLine(f)
		if !ok {
			continue
		}
		id, cwd, ok := codexFirstLine(first)
		if !ok || !underRoot(root, resolvePath(cwd)) {
			continue
		}
		ids = append(ids, id)
	}
	return sortedUnique(ids)
}

// codexFirstLine is a rollout first line's session id and cwd, for an agent's own session only: the
// session_meta payload's id/cwd with source "cli" and no parent thread (kinds/codex/kind Session reads
// the same line; this file stays untagged, and a tool may not import a kind).
func codexFirstLine(first string) (id, cwd string, ok bool) {
	var l struct {
		Type    string `json:"type"`
		Payload struct {
			ID             string          `json:"id"`
			Cwd            string          `json:"cwd"`
			Source         json.RawMessage `json:"source"`
			ParentThreadID string          `json:"parent_thread_id"`
		} `json:"payload"`
	}
	if json.Unmarshal([]byte(first), &l) != nil || l.Type != "session_meta" || l.Payload.ID == "" ||
		l.Payload.ParentThreadID != "" {
		return "", "", false
	}
	var source string
	if json.Unmarshal(l.Payload.Source, &source) != nil || source != "cli" {
		return "", "", false
	}
	return l.Payload.ID, l.Payload.Cwd, true
}

// piFirstLine is a pi session file first line's cwd: the {"type":"session", id, cwd} header
// (kinds/pi/kind Session reads the same line).
func piFirstLine(first string) (cwd string, ok bool) {
	var l struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Cwd  string `json:"cwd"`
	}
	if json.Unmarshal([]byte(first), &l) != nil || l.Type != "session" || l.ID == "" {
		return "", false
	}
	return l.Cwd, true
}

// opencodeCand is one session store to clean: its db file, and the XDG overrides its delete commands need
// (nil for the user's own store, which the inherited environment already names).
type opencodeCand struct {
	db  string
	env map[string]string
}

// deleteOpencode deletes, in each candidate store (the lab's scratch XDG data dir when it has one, and
// the user's), every session whose directory is under root.
func deleteOpencode(root string) []deleteWarning {
	if _, err := exec.LookPath("opencode"); err != nil {
		return nil
	}
	var warns []deleteWarning
	for _, cand := range opencodeCands(root) {
		ids, err := opencodeIDs(cand.db, root)
		if err != nil {
			warns = append(warns, deleteWarning{"opencode", cand.db, err.Error()})
			continue
		}
		for _, id := range ids {
			argv := sessionDeleteArgv("opencode", id)
			if out, err := deleteRun(argv, cand.env, 2*time.Minute); err != nil {
				warns = append(warns, deleteWarning{"opencode", id, warnWhy(out, err)})
			}
		}
	}
	return warns
}

func opencodeCands(root string) []opencodeCand {
	var cands []opencodeCand
	seen := map[string]bool{}
	add := func(c opencodeCand) {
		if p := resolvePath(c.db); !seen[p] && isFile(c.db) {
			seen[p] = true
			cands = append(cands, c)
		}
	}
	for _, db := range mustGlob(filepath.Join(root, "xdg", "data", "opencode", "*.db")) {
		add(opencodeCand{db: db, env: map[string]string{
			"XDG_DATA_HOME":   filepath.Join(root, "xdg", "data"),
			"XDG_CONFIG_HOME": filepath.Join(root, "xdg", "config"),
			"XDG_STATE_HOME":  filepath.Join(root, "xdg", "state"),
			"XDG_CACHE_HOME":  filepath.Join(root, "xdg", "cache"),
		}})
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		if h, err := os.UserHomeDir(); err == nil {
			data = filepath.Join(h, ".local", "share")
		}
	}
	if data != "" {
		add(opencodeCand{db: filepath.Join(data, "opencode", "opencode.db")})
	}
	return cands
}

func mustGlob(pattern string) []string {
	files, _ := filepath.Glob(pattern)
	sort.Strings(files)
	return files
}

// opencodeIDs are db's session ids whose directory is under root (session_v2, else the older session
// table: both carry id and directory).
func opencodeIDs(dbPath, root string) ([]string, error) {
	db, err := store.OpenRO(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var lastErr error
	for _, table := range []string{"session_v2", "session"} {
		ids, err := opencodeIDsIn(db, table, root)
		if err == nil {
			return ids, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func opencodeIDsIn(db *sql.DB, table, root string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, "SELECT id, directory FROM "+table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id, dir string
		if err := rows.Scan(&id, &dir); err != nil {
			return nil, err
		}
		if id != "" && underRoot(root, resolvePath(dir)) {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return sortedUnique(ids), nil
}

// deleteAgy deletes every conversation whose workspace is under root, from agy's summaries store. When
// that store cannot be read, the fallback is the brain transcripts naming the root (a lab start's
// SessionStart message names the scratch kit's role text under it).
func deleteAgy(root string) []deleteWarning {
	if _, err := exec.LookPath("agy"); err != nil {
		return nil
	}
	home := os.Getenv("HOME")
	if home == "" {
		return nil
	}
	base := filepath.Join(home, ".gemini", "antigravity-cli")
	var warns []deleteWarning
	ids, err := agyIDs(filepath.Join(base, "conversation_summaries.db"), root)
	if err != nil {
		warns = append(warns, deleteWarning{"agy", filepath.Join(base, "conversation_summaries.db"), err.Error()})
		ids = agyTranscriptIDs(base, root)
	}
	for _, id := range ids {
		argv := sessionDeleteArgv("agy", id)
		if out, err := deleteRun(argv, nil, 30*time.Second); err != nil {
			warns = append(warns, deleteWarning{"agy", id, warnWhy(out, err)})
		}
	}
	return warns
}

// agyIDs are the conversation ids whose summaries workspace_uris name a dir under root. A missing store
// is no conversations (nil, nil); an unreadable one is an error.
func agyIDs(dbPath, root string) ([]string, error) {
	if !isFile(dbPath) {
		return nil, nil
	}
	db, err := store.OpenRO(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, "SELECT conversation_id, workspace_uris FROM conversation_summaries")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id, uris string
		if err := rows.Scan(&id, &uris); err != nil {
			return nil, err
		}
		var list []string
		if json.Unmarshal([]byte(uris), &list) != nil {
			continue
		}
		for _, u := range list {
			p := strings.TrimPrefix(u, "file://")
			if un, err := url.PathUnescape(p); err == nil {
				p = un
			}
			if id != "" && underRoot(root, resolvePath(p)) {
				ids = append(ids, id)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return sortedUnique(ids), nil
}

// agyTranscriptIDs are the brain conversation ids under base whose transcript names root.
func agyTranscriptIDs(base, root string) []string {
	dirs, _ := filepath.Glob(filepath.Join(base, "brain", "*"))
	var ids []string
	for _, d := range dirs {
		path := filepath.Join(d, ".system_generated", "logs", "transcript.jsonl")
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(f, 8<<20))
		f.Close()
		if strings.Contains(string(b), root) {
			ids = append(ids, filepath.Base(d))
		}
	}
	return sortedUnique(ids)
}

// deletePi removes this probe's pi session files: the ones under root (a start's --session-dir there),
// whose header names a cwd under root, and the ones in pi's default session dir for the probe's cwds.
// Root's own removal would take the first kind anyway; the default dir is the leak.
func deletePi(root string) []deleteWarning {
	files := piSessionFiles(root)
	var warns []deleteWarning
	for _, f := range files {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			warns = append(warns, deleteWarning{"pi", f, err.Error()})
		}
	}
	return warns
}

func piSessionFiles(root string) []string {
	found := map[string]bool{}
	add := func(p string) { found[p] = true }
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || (p == filepath.Join(root, "kit") && d.Name() == "kit") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".jsonl") {
			return nil
		}
		if first, ok := readFirstLine(p); ok {
			if cwd, ok := piFirstLine(first); ok && underRoot(root, resolvePath(cwd)) {
				add(p)
			}
		}
		return nil
	})
	if home, err := os.UserHomeDir(); err == nil {
		if agentDir := piAgentDir(home, os.Getenv); agentDir != "" {
			for _, cwd := range probeCwds(root) {
				enc := strings.ReplaceAll(resolvePath(cwd), "/", "-")
				for _, p := range mustGlob(filepath.Join(agentDir, "sessions", "--"+enc+"--", "*.jsonl")) {
					if first, ok := readFirstLine(p); ok {
						if fcwd, ok := piFirstLine(first); ok && resolvePath(fcwd) == resolvePath(cwd) {
							add(p)
						}
					}
				}
			}
		}
	}
	out := make([]string, 0, len(found))
	for p := range found {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
