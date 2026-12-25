package project

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The machine's obor projects by name: ${OBOR_STATE_HOME:-$HOME/.obor}/projects.json, {"<name>": "<root>"},
// written by obor serve at its start and by obor init, so obor send and obor projects can name a project instead of
// spelling a path into it. A stopped project keeps its entry (obor stop leaves it): Projects leaves it out, Listed
// marks it; obor uninstall removes the entry (Unregister).

// Project is an obor project this machine knows: its config name and its main checkout.
type Project struct{ Name, Root string }

// ProjectsFile is the machine's list of obor projects.
func ProjectsFile(env Env) string { return filepath.Join(StateHome(env), "projects.json") }

// ConfigFile is the obor config of the project at root (not read: callers check it is there).
func ConfigFile(root string) string { return filepath.Join(root, ".obor", "config.json") }

// Configured is whether root holds an obor config file, whatever its shape: a project this binary cannot load is still
// a project. obor send needs nothing more of its target; obor serve and obor init load it (config.Load).
func Configured(root string) bool {
	_, err := os.Stat(ConfigFile(root))
	return err == nil
}

// NameAt is the name the project at root answers to: project.name in its .obor/config.json, else the directory's base
// name (the name obor send posts as the sender). ok false only when root holds no config file: a config this binary
// cannot load (a newer shape, a broken key) still names its project through project.name, so one machine's projects
// on different obor versions stay listed.
func NameAt(root string) (string, bool) {
	b, err := os.ReadFile(ConfigFile(root))
	if err != nil {
		return "", false
	}
	var doc struct {
		Project struct{ Name string } `json:"project"`
	}
	if json.Unmarshal(b, &doc) == nil && doc.Project.Name != "" {
		return doc.Project.Name, true
	}
	return filepath.Base(root), true
}

// Projects lists the running projects this machine knows, in name order: an entry whose root does not hold a config
// file, or whose config names another project, is left out (the entry stays in the file: a stale entry costs
// nothing), and so is a stopped project's (Stopped: obor stop keeps its entry; obor start's starting marker counts as
// running). obor projects, obor send and obor events --all read it.
func Projects(env Env) []Project {
	out := []Project{}
	for _, p := range Listed(env) {
		if !p.Stopped {
			out = append(out, p.Project)
		}
	}
	return out
}

// UnknownProject is the refusal of a name this machine knows no running project by: the names it does know. obor
// send and obor mcp --desktop name their target this way.
func UnknownProject(name string, env Env) error {
	var known []string
	for _, p := range Projects(env) {
		known = append(known, p.Name)
	}
	if len(known) == 0 {
		return fmt.Errorf("no obor project named %s (known: none: obor serve and obor init register a project)", name)
	}
	return fmt.Errorf("no obor project named %s (known: %s)", name, strings.Join(known, ", "))
}

// ListedProject is one project of the machine's list and whether it is stopped (Stopped(Root)).
type ListedProject struct {
	Project
	Stopped bool
}

// Listed is every project the machine's list holds, stopped ones too (each marked), in name order, the stale entries
// left out as Projects leaves them: obor sessions prune reads it, so a stopped project's sessions are pruned too.
func Listed(env Env) []ListedProject {
	var out []ListedProject
	for _, p := range live(readProjects(env)) {
		out = append(out, ListedProject{Project: p, Stopped: Stopped(p.Root)})
	}
	return out
}

// live is the entries of list whose project is there under that name, in name order.
func live(list map[string]string) []Project {
	out := []Project{}
	for name, root := range list {
		if n, ok := NameAt(root); ok && n == name {
			out = append(out, Project{Name: name, Root: root})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// RootOf is the root of the project this machine knows as name: ok false when it knows none, or the entry is stale.
func RootOf(name string, env Env) (string, bool) {
	for _, p := range Projects(env) {
		if p.Name == name {
			return p.Root, true
		}
	}
	return "", false
}

// Register adds the project at root to the machine's list under its own name, or replaces its entry: obor serve at its
// start and obor init write it. It never drops another entry: a project unloadable or missing for a moment keeps its
// entry, and Projects/RootOf leave a stale one out when they read. It reports whether the list changed (the
// entry was absent, or named another root). The read-modify-write holds projects.lock and the file is replaced by a
// rename, so two registers at once both land.
func Register(root string, env Env) (changed bool, err error) {
	name, ok := NameAt(root)
	if !ok {
		return false, fmt.Errorf("%s holds no obor config to register", root)
	}
	lock := NewLock(filepath.Join(StateHome(env), "projects.lock"))
	ctx, cancel := context.WithTimeout(context.Background(), registerWait)
	defer cancel()
	if err := lock.Wait(ctx, registerWait); err != nil {
		return false, fmt.Errorf("the project list: %v", err)
	}
	defer lock.Unlock()
	before := readProjects(env)
	list := maps.Clone(before)
	list[name] = Physical(root)
	if maps.Equal(before, list) {
		return false, nil
	}
	return true, writeProjects(env, list)
}

// registerWait bounds a register's wait for the list's lock: a start-up step, never a wait for minutes.
const registerWait = 10 * time.Second

// readProjects is the list as the file has it: empty when there is none, or it does not parse (the next write
// replaces it).
func readProjects(env Env) map[string]string {
	b, err := os.ReadFile(ProjectsFile(env))
	if err != nil {
		return map[string]string{}
	}
	list := map[string]string{}
	if json.Unmarshal(b, &list) != nil {
		return map[string]string{}
	}
	return list
}

// writeProjects replaces the list, atomically: a reader sees the old file or the new one, never a part.
func writeProjects(env Env, list map[string]string) error {
	path := ProjectsFile(env)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return WriteAtomic(path, append(b, '\n'))
}
