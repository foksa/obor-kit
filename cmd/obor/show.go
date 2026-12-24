package main

// `obor show <file>… [--title "<text>"]`: keep a copy of the file, or of several images as one page, in the project's
// shown folder and print one line, the page's link in obor web (always at web.DefaultListen). It asks neither serve nor
// obor web: it runs in Codex's sandbox and works with either down. Every refusal is one line and exit 1.

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"obor/internal/help"
	"obor/internal/project"
	"obor/internal/shown"
	"obor/internal/store"
	"obor/internal/web"
)

// showCmd is `obor show`: the files and --title, then Put as this session (its derived agent and its lane's task,
// read-only) and the link: http://<DefaultListen>/#/x/<project>/<id>.
func showCmd(args []string) int {
	files, title, ok := showArgs(args)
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
	sh, err := shown.Put(cfg.Root, shown.Show{File: files[0], More: files[1:], Title: title, Agent: project.SelfAgent(cfg, role), Task: task}, time.Now())
	if err != nil {
		fmt.Fprintf(out, "FAIL %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "http://%s/#/x/%s/%s\n", web.DefaultListen, url.PathEscape(cfg.ProjectName()), sh.ID)
	return 0
}

// showArgs is showCmd's arguments: one file or more and an optional --title "<text>" (or --title=<text>).
func showArgs(args []string) (files []string, title string, ok bool) {
	titled := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			files = append(files, args[i+1:]...)
			i = len(args)
		case a == "--title":
			if titled || i+1 >= len(args) {
				return nil, "", false
			}
			i++
			title, titled = args[i], true
		case strings.HasPrefix(a, "--title="):
			if titled {
				return nil, "", false
			}
			title, titled = strings.TrimPrefix(a, "--title="), true
		case strings.HasPrefix(a, "-") && a != "-":
			return nil, "", false
		default:
			files = append(files, a)
		}
	}
	return files, title, len(files) > 0 && !slices.Contains(files, "")
}
