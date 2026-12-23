package main

// `obor show <file> [--title "<text>"]`: keep a copy of file in the project's shown folder and print one line, its
// page link in obor web (always at web.DefaultListen). It asks neither serve nor obor web: it runs in Codex's
// sandbox and works with either down. Every refusal is one line and exit 1.

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"obor/internal/help"
	"obor/internal/project"
	"obor/internal/shown"
	"obor/internal/store"
	"obor/internal/web"
)

// showCmd is `obor show`: the file and --title, then Put as this session (its derived agent and its lane's task,
// read-only) and the link: http://<DefaultListen>/#/x/<project>/<id>.
func showCmd(args []string) int {
	file, title, ok := showArgs(args)
	if !ok {
		fmt.Fprintln(out, "FAIL "+help.Usage("show"))
		return 2
	}
	repo, cfg, rc := load()
	if rc != 0 {
		return rc
	}
	role := project.DetectRole(repo, cfg, project.OSEnv)
	task := ""
	if role.Lane != "" {
		row, ok, err := store.ReadLaneAt(cfg.Root, role.Lane)
		if err != nil {
			fmt.Fprintf(out, "FAIL lane %s: %v\n", role.Lane, err)
			return 1
		}
		if ok {
			task = row.Task
		}
	}
	sh, err := shown.Put(cfg.Root, shown.Show{File: file, Title: title, Agent: project.SelfAgent(cfg, role), Task: task}, time.Now())
	if err != nil {
		fmt.Fprintf(out, "FAIL %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "http://%s/#/x/%s/%s\n", web.DefaultListen, url.PathEscape(cfg.ProjectName()), sh.ID)
	return 0
}

// showArgs is showCmd's arguments: one file and an optional --title "<text>" (or --title=<text>).
func showArgs(args []string) (file, title string, ok bool) {
	titled := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			i++
			for ; i < len(args); i++ {
				if file != "" {
					return "", "", false
				}
				file = args[i]
			}
		case a == "--title":
			if titled || i+1 >= len(args) {
				return "", "", false
			}
			i++
			title, titled = args[i], true
		case strings.HasPrefix(a, "--title="):
			if titled {
				return "", "", false
			}
			title, titled = strings.TrimPrefix(a, "--title="), true
		case strings.HasPrefix(a, "-") && a != "-":
			return "", "", false
		case file == "":
			file = a
		default:
			return "", "", false
		}
	}
	if file == "" {
		return "", "", false
	}
	return file, title, true
}
