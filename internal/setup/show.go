package setup

// `obor setup show`: the project's models, effort and lanes as obor init left them, and whether the owner
// confirmed them. The lead prints it at its first session and asks the owner about it.

import (
	"context"
	"strconv"
	"strings"
	"time"

	"obor/internal/app/event"
	"obor/internal/config"
	"obor/internal/store"
)

// show is `obor setup show`: read-only, the setup table (per difficulty level each of its models with its kind,
// model id and effort, the lanes, the roles' models), whether the owner confirmed it, then the terminal's note on a
// version obor does not know.
func (s *Setup) show(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return errUsage
	}
	if err := s.load(); err != nil {
		return err
	}
	s.printTable()
	if s.Note != nil {
		if note, err := s.Note(ctx); err == nil && note != "" { // a terminal that cannot say (not running) says nothing
			s.say("terminal: %s", note)
		}
	}
	return nil
}

// printTable is the setup table: one line per difficulty level, the lanes, the roles, and the owner's answer so far.
// A project with no merge.check says so: the first task sets the stack up.
func (s *Setup) printTable() {
	paused := s.modelPauses()
	s.say("models and effort per difficulty (config difficulty; a spec's Difficulty: line picks the level, dispatch its first free model):")
	for _, level := range []string{"hard", "medium", "simple"} {
		s.say("  %-6s → %s", level, s.levelLine(level, paused))
	}
	s.say("models (config agents.models: name → kind, model id):")
	for _, line := range s.modelLines() {
		s.say("  %s", line)
	}
	s.say("lanes: %s", s.lanesLine())
	s.say("roles: %s", s.rolesLine())
	for _, line := range s.reviewLines() {
		s.say("%s", line)
	}
	if s.cfg.Data.Merge.Check.Cmd == "" {
		s.say("merge.check: not set (the first task sets the stack up: merge.check, lanes.setup, lanes.ready; until then every gate stops on \"missing command\")")
	}
	if s.cfg.SetupConfirmed() {
		s.say("confirmed: yes")
	} else {
		s.say("confirmed: no")
		s.say("starting point: the lead goes through it with you at its first session")
	}
}

// modelLines are the setup table's models, one line per agents.models entry in config order: "opus → claude, opus", the
// model id "kind's choice" when the entry names none, "no kind" for an entry without one; "none" for a config with
// none.
func (s *Setup) modelLines() []string {
	var out []string
	for _, name := range s.cfg.ModelNames() {
		e := s.cfg.Data.Agents.Models.M[name]
		kind, id := e.Kind, e.ID
		if kind == "" {
			kind = "no kind"
		}
		if id == "" {
			id = "kind's choice"
		}
		out = append(out, name+" → "+kind+", "+id)
	}
	if len(out) == 0 {
		return []string{"none: a model ref names no model"}
	}
	return out
}

// modelPauses is the model pauses in force now (obor pause --model), by model: the table marks them.
// No store yet, or one that cannot be read, marks none: the table is still worth printing.
func (s *Setup) modelPauses() map[string]*event.Pause {
	db, err := store.OpenAt(s.root)
	if err != nil || db == nil {
		return nil
	}
	defer db.Close()
	paused, err := event.ModelPauses(db, time.Now())
	if err != nil {
		return nil
	}
	return paused
}

// levelLine is one level of the table: each model ref of the level, in order, with what runs it — "opus:high (claude
// opus, effort high) | deepseek (opencode opencode-go/deepseek-v4.1-flash)" — a ref naming no model of the project
// marked so, and a model a pause holds marked "(paused until cleared|HH:MM)".
func (s *Setup) levelLine(level string, paused map[string]*event.Pause) string {
	refs := s.cfg.DifficultyList(level)
	if len(refs) == 0 {
		return "no model: a " + level + " task cannot dispatch"
	}
	parts := make([]string, 0, len(refs))
	for _, ref := range refs {
		line := ref + s.cfg.ModelDetail(ref)
		if name, _ := config.ParseModelRef(ref); paused[name] != nil {
			line += " (paused until " + pauseUntil(paused[name]) + ")"
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, " | ")
}

// pauseUntil is a pause's end as local HH:MM, "cleared" for none (as obor status words it).
func pauseUntil(p *event.Pause) string {
	if p.Until == 0 {
		return "cleared"
	}
	return time.Unix(p.Until, 0).Format("15:04")
}

// lanesLine is the lanes: "2 (L-01, L-02; each runs the model its dispatch picks)", "0" for none.
func (s *Setup) lanesLine() string {
	var names []string
	for _, l := range s.cfg.Lanes() {
		names = append(names, l.Name)
	}
	if len(names) == 0 {
		return "0"
	}
	return strconv.Itoa(len(names)) + " (" + strings.Join(names, ", ") + "; each runs the model its dispatch picks)"
}

// rolesLine is the lead's, the integrator's and the reviewer's model refs, then every other configured role's (deep
// dive, a custom role: config.RoleAgents): "lead opus:high (claude opus, effort high), integrator sonnet (claude
// sonnet), …". A worker's or a driver's subagents, when the config sets the key, follows as its own entry with
// no model ("worker [subagents: on]"); unset, neither is mentioned.
func (s *Setup) rolesLine() string {
	var parts []string
	names := []string{"lead", "integrator", "reviewer"}
	for _, rc := range s.cfg.RoleAgents() {
		names = append(names, rc.Role.Name)
	}
	for _, role := range config.Unique(names...) {
		rc, _ := s.cfg.Role(role)
		part := role + " - (roles." + role + " not set)"
		switch {
		case rc.Type == "" && rc.Role.Custom: // listed only when its row is set (RoleAgents)
			part = role + " - (no model named)"
		case rc.Type != "":
			ref := config.ModelRef(rc.Type, rc.Effort)
			part = role + " " + ref + s.cfg.ModelDetail(ref)
		}
		parts = append(parts, part+verbsDetail(rc.Role.Verbs)+subagentsDetail(s.cfg, role))
	}
	for _, role := range []string{"worker", "driver"} {
		if detail := subagentsDetail(s.cfg, role); detail != "" {
			parts = append(parts, role+detail)
		}
	}
	return strings.Join(parts, ", ")
}

// reviewLines names the reviews settings that differ from their defaults: reviews.hard_tasks false when a merged
// hard task asks no review by itself, reviews.due_after when it is not DefaultReviewDueAfter (0: never). None when
// both are at their defaults.
func (s *Setup) reviewLines() []string {
	var out []string
	if !s.cfg.ReviewHardTasks() {
		out = append(out, "reviews.hard_tasks: false")
	}
	if n := s.cfg.ReviewDueAfter(); n != config.DefaultReviewDueAfter {
		out = append(out, "reviews.due_after: "+strconv.Itoa(n))
	}
	return out
}

// subagentsDetail is a role's configured subagents as the roles line shows them after its model: " [subagents:
// on]" or " [subagents: off]"; "" when the config sets no subagents key for the role (the default rule applies,
// and the roles line says nothing of it).
func subagentsDetail(cfg *config.Config, role string) string {
	if e, ok := cfg.Data.Agents.Roles.M[role]; ok && e.Subagents != nil {
		if *e.Subagents {
			return " [subagents: on]"
		}
		return " [subagents: off]"
	}
	return ""
}

// verbsDetail is a custom role's verbs as the roles line shows them after its model: " [verbs spec_set
// dispatch]", "" for none.
func verbsDetail(verbs []string) string {
	if len(verbs) == 0 {
		return ""
	}
	return " [verbs " + strings.Join(verbs, " ") + "]"
}

// initConfirmed records setup.confirmed: false when the config has no such key: the lead goes through the
// setup table with the owner at its first session. A rerun keeps the answer. wrote reports whether it added the key.
func (s *Setup) initConfirmed() (wrote bool, err error) {
	if s.cfg.SetupConfirmedSet() {
		return false, nil
	}
	if err := s.editConfig(func(doc []byte) (config.Write, error) {
		return config.SetSetupConfirmed(doc, false)
	}); err != nil {
		return false, err
	}
	if err := s.load(); err != nil {
		return false, err
	}
	return true, nil
}

// confirmedLine is obor init's setup step line.
func confirmedLine(cfg *config.Config) string {
	if cfg.SetupConfirmed() {
		return "confirmed by the owner"
	}
	return "no answer yet: the lead asks the owner at its first session"
}
