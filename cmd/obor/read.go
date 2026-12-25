package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/launch"
	"obor/internal/project"
)

// readCmd is `obor read <agent> [--lines N]`: the last N lines (default 60) of the agent's pane as the project's
// terminal shows them. The agent → pane lookup is the one `obor restart` uses (launch.Launcher.PaneOf): the pane
// labelled with the agent's name that is this project's. Read-only: no key is typed and nothing is changed.
func readCmd(args []string) int {
	agent, lines, ok := readArgs(args)
	if !ok {
		fmt.Fprintln(out, "FAIL "+help.Usage("read"))
		return 1
	}
	cwd, _ := os.Getwd()
	repo, err := project.Find(cwd)
	if err != nil {
		errf("obor: not in a git repository (no .obor/config.json)")
		return 3
	}
	cfg, lerr := config.Load(repo.Root)
	switch {
	case errors.Is(lerr, config.ErrNoConfig): // no .obor/config.json: there is no config to look the agent up in
		errf("%s", strings.TrimSuffix(lerr.Error(), ": "+config.ErrNoConfig.Error()))
		return 3
	case lerr != nil:
		fmt.Fprintf(out, "FAIL the config does not load: %v (obor config validate)\n", lerr)
		return 1
	}
	t, terr := terminal(cfg, project.OSEnv)
	if terr != nil {
		fmt.Fprintln(out, "FAIL "+terr.Error())
		return 1
	}
	return readOn(context.Background(), out, cfg, t.Control, agent, lines)
}

// readArgs is readCmd's arguments: the agent and the pane lines (60 unless --lines names another). ok false: the
// usage (no agent, two agents, an unknown flag, --lines without a positive number).
func readArgs(args []string) (agent string, lines int, ok bool) {
	lines = 60
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--lines":
			if i+1 == len(args) {
				return "", 0, false
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n <= 0 {
				return "", 0, false
			}
			lines, i = n, i+1
		case strings.HasPrefix(a, "-") || agent != "":
			return "", 0, false
		default:
			agent = a
		}
	}
	if agent == "" {
		return "", 0, false
	}
	return agent, lines, true
}

// projectEnv is env with the variables of the project's installed serve definition laid over it (PATH, the
// terminal's connection variables, whatever the installer wrote): a read from the desktop app's bare environment
// uses the environment the project's serve runs with. No definition: env. Role variables (OBOR_…) are never taken
// from the definition, except OBOR_PLUGIN_ROOT, which the kit choice reads.
func projectEnv(cfg *config.Config, env project.Env) project.Env {
	def := map[string]string{}
	for _, v := range serviceOf(cfg, env).DefinitionEnv() {
		if v.Name == "" || strings.HasPrefix(v.Name, "OBOR_") && v.Name != "OBOR_PLUGIN_ROOT" {
			continue
		}
		def[v.Name] = v.Value
	}
	if len(def) == 0 {
		return env
	}
	return func(k string) (string, bool) {
		if v, ok := def[k]; ok {
			return v, true
		}
		return env(k)
	}
}

// readAt is `obor mcp --desktop`'s agent_screen for the project at root: `obor read`'s text for agent, the pane's
// last lines (the CLI's 60 by default, its --lines value bounded by the tool). A refusal is the FAIL line obor read
// prints as the error.
func readAt(ctx context.Context, root, agent string, lines int) (string, error) {
	cfg, err := config.Load(root)
	if err != nil {
		if errors.Is(err, config.ErrNoConfig) {
			return "", fmt.Errorf("FAIL %s", strings.TrimSuffix(err.Error(), ": "+config.ErrNoConfig.Error()))
		}
		return "", fmt.Errorf("FAIL the config does not load: %v (obor config validate)", err)
	}
	t, terr := terminal(cfg, projectEnv(cfg, project.OSEnv))
	if terr != nil {
		return "", errors.New("FAIL " + terr.Error())
	}
	var b bytes.Buffer
	if rc := readOn(ctx, &b, cfg, t.Control, agent, lines); rc != 0 {
		return "", errors.New(strings.TrimSuffix(b.String(), "\n"))
	}
	return b.String(), nil
}

// readOn is readCmd after its arguments: the agent's pane's recent text, printed; a FAIL line and 1 when the agent
// is unknown, no pane is labelled with it, or the terminal is unreachable.
func readOn(ctx context.Context, w io.Writer, cfg *config.Config, h port.PaneControl, agent string, lines int) int {
	l := &launch.Launcher{Cfg: cfg, H: h, Out: io.Discard}
	text, err := l.Screen(ctx, agent, lines)
	if err != nil {
		fmt.Fprintln(w, "FAIL "+err.Error())
		return 1
	}
	fmt.Fprint(w, text)
	if text != "" && !strings.HasSuffix(text, "\n") {
		fmt.Fprintln(w)
	}
	return 0
}
