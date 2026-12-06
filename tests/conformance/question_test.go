package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// walkVerdict reads each outcome a question probe can see: the model's refusal or silence (inconclusive), what the
// probe itself tests (a payload, the sends landing, the steps closing the dialog, the reply naming an answer), and the
// answer it expects when its prompt names one.
func TestWalkVerdict(t *testing.T) {
	all := walkSeen{Dialog: true, Payloads: []string{"claude-keys-0-open.json"}, Closed: true, Answer: "GREEN"}
	for _, c := range []struct {
		name   string
		seen   walkSeen
		want   string
		status string
		why    string // the clause the verdict must name
	}{
		{"the prompt was refused is inconclusive", walkSeen{Refused: "no auth"}, "", "WARN",
			"inconclusive: the model did not open the dialog"},
		{"no dialog came up is inconclusive", walkSeen{}, "", "WARN", "inconclusive: the model did not open the dialog"},
		{"a dialog with no payload captured fails", walkSeen{Dialog: true, Closed: true, Answer: "GREEN"}, "", "FAIL",
			"no payload captured"},
		{"a refused send fails", walkSeen{Dialog: true, Payloads: all.Payloads, SendErrs: []string{"2: SendKeys 2 refused: blocked"},
			Closed: true, Answer: "GREEN"}, "", "FAIL", "a send was refused: 2: SendKeys 2 refused: blocked"},
		{"a dialog only Escape closed fails", walkSeen{Dialog: true, Payloads: all.Payloads, Answer: "GREEN"}, "", "FAIL",
			"closed only with Escape"},
		{"a reply naming no answer fails", walkSeen{Dialog: true, Payloads: all.Payloads, Closed: true}, "", "FAIL",
			"no reply naming an answer"},
		{"an answer other than the expected one fails", all, "BLUE", "FAIL", "the reply says GREEN, not BLUE"},
		{"all observed passes", all, "GREEN", "PASS", ""},
		{"all observed passes when the prompt names no answer", all, "", "PASS", ""},
	} {
		status, why := walkVerdict(c.seen, c.want)
		if status != c.status {
			t.Errorf("%s: status %s (%s), want %s", c.name, status, why, c.status)
		}
		if !strings.Contains(why, c.why) {
			t.Errorf("%s: why %q, want it to name %q", c.name, why, c.why)
		}
		if c.why == "" && why != "" {
			t.Errorf("%s: why %q, want none", c.name, why)
		}
	}
}

// questionWalkers are the four QST probes that report a walk's outcome: the function, the probe it walks, and the id it
// reports.
var questionWalkers = []struct{ fn, probe, id string }{
	{"claude", "keys", "QST-claude-keys"},
	{"agy", "multi", "QST-agy-multi"},
	{"agy", "writein", "QST-agy-writein"},
	{"opencode", "keys", "QST-opencode-keys"},
}

// Every question probe walks its dialog and reports that walk through reportWalk, never its own PASS: the verdict reads
// what walk saw, so a probe whose dialog never came up cannot print PASS.
func TestQuestionProbesReportWalkOutcome(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "live_question.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	walked := map[string][]string{}  // function → the probes it walks
	through := map[string][]string{} // function → the ids it reports through reportWalk
	direct := map[string]bool{}      // ids it reports itself
	ast.Inspect(f, func(n ast.Node) bool {
		fd, ok := n.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			return true
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch callName(call.Fun) {
			case "walk":
				if probe := stringArg(call, 0); probe != "" {
					walked[fd.Name.Name] = append(walked[fd.Name.Name], probe)
				}
			case "reportWalk":
				if id := stringArg(call, 0); id != "" {
					through[fd.Name.Name] = append(through[fd.Name.Name], id)
				}
			case "report":
				if id := stringArg(call, 1); id != "" {
					direct[id] = true
				}
			}
			return true
		})
		return false
	})
	for _, w := range questionWalkers {
		if !slices.Contains(walked[w.fn], w.probe) {
			t.Errorf("%s does not walk the %s probe", w.fn, w.probe)
		}
		if !slices.Contains(through[w.fn], w.id) {
			t.Errorf("%s does not report %s through reportWalk", w.fn, w.id)
		}
		if direct[w.id] {
			t.Errorf("%s reports %s itself, not through reportWalk", w.fn, w.id)
		}
	}
}

// callName is the name a call goes by: an identifier's, or a method's selector.
func callName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// stringArg is call's argument i as a string literal, "" when it is not one.
func stringArg(call *ast.CallExpr, i int) string {
	if i >= len(call.Args) {
		return ""
	}
	lit, ok := call.Args[i].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return s
}
