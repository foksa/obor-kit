package main

// QST's verdict: what a question probe's walk observed of its dialog, and the check line it makes. This file carries
// no build tag, so its tests run in `go test ./...`; the probes that feed it (live_question.go) are behind the
// conformance tag.

import "strings"

const qstPlan = "docs/research/question-hooks.md"

// walkSeen is what walk observed of one probe's dialog, beside the facts it keeps for inspection.
type walkSeen struct {
	Refused  string   // the prompt's error, "" when the prompt was accepted
	Dialog   bool     // a dialog came up
	Payloads []string // the payloads the probe's hook saved
	SendErrs []string // each refused send, naming the step
	Closed   bool     // the steps closed the dialog (false: the Escape fallback did)
	Answer   string   // the answer the reply named, "" when none
}

// walkVerdict is o's status and the clause naming what it saw, "" when the probe observed everything it tests. A
// refused prompt, or no dialog at all, is inconclusive (WARN: the model's behaviour, not what the probe tests). A
// dialog up with no payload captured, a refused send, a dialog the steps did not close, a reply naming no answer, or an
// answer other than want, is a FAIL.
func walkVerdict(o walkSeen, want string) (status, why string) {
	switch {
	case o.Refused != "":
		return "WARN", "inconclusive: the model did not open the dialog"
	case !o.Dialog:
		return "WARN", "inconclusive: the model did not open the dialog"
	case len(o.Payloads) == 0:
		return "FAIL", "no payload captured"
	case len(o.SendErrs) > 0:
		return "FAIL", "a send was refused: " + strings.Join(o.SendErrs, "; ")
	case !o.Closed:
		return "FAIL", "the dialog closed only with Escape, not by the steps"
	case o.Answer == "":
		return "FAIL", "no reply naming an answer"
	case want != "" && o.Answer != want:
		return "FAIL", "the reply says " + o.Answer + ", not " + want
	}
	return "PASS", ""
}
