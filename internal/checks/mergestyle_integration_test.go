//go:build integration

package checks

import (
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/testkit"
)

// merge.style on real git, switched between two tasks: T-05 lands in the first style; the config switches; T-20, whose
// lane forked before that land, is sent back (lane.sync merges the target into its branch) and lands in the second
// style. Each candidate has its style's shape (a merge of the submitted sha, or one commit on the target with the
// merge's changes), the second task's own diff leaves the first's out, both tasks read as merged (Landed), a replay
// of the first publish after the second lands nothing twice, and once the lanes move on both task branches prune.
func TestMergeStyleLandsAndSwitches(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ name, first, second string }{
		{"merge, then squash", config.MergeStyleMerge, config.MergeStyleSquash},
		{"squash, then merge", config.MergeStyleSquash, config.MergeStyleMerge},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			y := newSx(t, testkit.Set("merge.style", row.first))
			lane2 := y.lane2()
			y.Write(filepath.Join(lane2, "other.txt"), "other\n")
			y.Git(lane2, "add", "other.txt")
			y.Git(lane2, "commit", "-qm", "T-20: other")

			sha := y.submit()
			first := y.green(lane(sha))
			y.landedAs(first, sha, row.first, "T-05: feature", "feature.txt")
			if o, err := y.s.Publish(ctx, first); err != nil || o.Kind != port.PublishMerged {
				t.Fatalf("publish T-05: %+v %v", o, err)
			}

			y.Config(fxConfig(testkit.Set("merge.style", row.second))...) // a commit on main: the config switches
			y.s = Scratch{Options: y.opts()}
			target := y.head(y.Root)
			synced, err := Lane{Cfg: y.s.Cfg}.Sync(ctx, port.SyncInput{Task: "T-20", Attempt: 2, Lane: "L-02", Dir: lane2,
				Branch: "task/T-20", Target: target})
			if err != nil || synced.Kind != port.SyncMerged {
				t.Fatalf("lane.sync of T-20 after the land: %+v %v; want merged", synced, err)
			}
			sha2, err := y.s.Submit(ctx, "T-20", "1", "L-02", "other")
			if err != nil {
				t.Fatalf("submit T-20: %v", err)
			}
			second := y.green(port.GateInput{Task: "T-20", Lane: "L-02", Kind: port.InputLane, Input: sha2, Summary: "other"})
			y.eq(second.Target, target, "T-20 gated onto the target holding T-05")
			y.contains(second.Stat, "other.txt", "T-20's own diff")
			y.lacks(second.Stat, "feature.txt", "T-20's own diff leaves T-05's land out")
			y.landedAs(second, sha2, row.second, "T-20: other", "other.txt")
			if o, err := y.s.Publish(ctx, second); err != nil || o.Kind != port.PublishMerged {
				t.Fatalf("publish T-20: %+v %v", o, err)
			}

			for _, task := range []string{"T-05", "T-20"} {
				if landed, err := y.s.Landed(ctx, task); err != nil || !landed {
					t.Errorf("Landed %s: %v %v; want true", task, landed, err)
				}
			}
			if o, err := y.s.Publish(ctx, first); err != nil || o.Kind != port.PublishAlready {
				t.Errorf("a replay of T-05's publish: %+v %v; want already", o, err)
			}
			y.eq(y.head(y.Root), second.SHA, "the replay landed nothing")

			for _, l := range []struct{ name, dir, branch, next string }{
				{"L-01", y.lane, "task/T-05", "T-30"}, {"L-02", lane2, "task/T-20", "T-31"},
			} {
				d := port.Dispatch{Lane: l.name, Dir: l.dir, Branch: "task/" + l.next, Target: second.SHA}
				if _, err := (Lane{Cfg: y.s.Cfg}).Prepare(ctx, port.PrepareInput{Task: l.next, Dispatch: d}); err != nil {
					t.Fatalf("prepare %s for its next task: %v", l.name, err)
				}
				tip := y.Git(y.Root, "rev-parse", "refs/heads/"+l.branch)
				if err := (GitPruner{Cfg: y.s.Cfg}).DeleteBranch(ctx, port.PruneBranch{Name: l.branch, SHA: tip}); err != nil {
					t.Errorf("prune %s: %v", l.branch, err)
				}
			}
		})
	}
}

// landedAs checks candidate c of the submitted sha in style: a merge's parents are its target and sha, its subject
// "Merge <subject>"; a squash is one commit on the target, its subject subject. Either changes file on the target.
func (y *sx) landedAs(c port.Candidate, sha, style, subject, file string) {
	y.t.Helper()
	parents, subj := c.Target+" "+sha, "Merge "+subject
	if style == config.MergeStyleSquash {
		parents, subj = c.Target, subject
	}
	y.eq(y.Git(y.Root, "log", "-1", "--format=%P", c.SHA), parents, style+": the candidate's parents")
	y.eq(y.Git(y.Root, "log", "-1", "--format=%s", c.SHA), subj, style+": the candidate's subject")
	y.eq(strings.TrimSpace(y.Git(y.Root, "diff", "--name-only", c.Target, c.SHA)), file, style+": what it lands")
}
