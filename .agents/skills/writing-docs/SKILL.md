---
name: writing-docs
description: Use when writing, editing, or reviewing obor skills, role texts, templates, docs/design.md, help text, or code comments.
---

# Writing obor docs

Every page has two readers: an agent with only that page in context, and the owner.

## Rules

1. **Say what is.** Describe current behaviour only. Omit previous states ("used to", "no longer", "replaces the old",
   "is gone") and task, review or deep-dive ids: they mean nothing to a reader without git history. Put history and ids
   in git (commit subjects; release tags hold older release notes, UPGRADE guides and research), `docs/decisions.md`,
   reviews, `BACKLOG.md`, or the current release notes and UPGRADE guide.
2. **One rule, one place.** Before adding a rule, grep the repo for it. If it exists, point to it instead of restating
   it, because a second copy drifts.
3. **Cut filler, keep reasons.** Cut every unneeded word, but keep each reason, condition or constraint that prevents a
   misreading, even if the sentence grows. When shortening, keep every current, necessary command, path, flag, symbol
   and number. Remove stale ones and duplicates (rules 1 and 7).
4. **One term per concept.** Use the code's exact name everywhere, because synonyms read like distinct concepts to an
   agent.
5. **Exact over vague.** Name the command to run, the `file:line`, and the value. Omit "etc.", "as needed", hedges and
   idioms.
6. **One instruction per sentence.** State the condition before the action. Use the imperative; write "must" for a rule
   and "may" for a choice.
7. **Write only what is not discoverable.** Omit what the code or another doc already shows, because copies go stale
   and spend context. Point to `file:line` instead of copying code or output.
8. **One doc, one purpose.** Keep each page to one mode (rule, how-to, reference, or explanation); do not mix modes.

## Before and after

**Rule 1 (say what is):**
- Before: `The lane worker no longer writes a done file (replaces T-42's .obor/done); it now calls task_done.`
- After: `A lane worker finishes by calling task_done with its report.`

**Rule 3 (cut filler, keep reasons):**
- Before: `Make sure you always pass --standalone when running opencode in a lane, because otherwise it could potentially start up its shared background service which might resume dead workers' sessions.`
- After: `When starting opencode, pass --standalone: without it, opencode starts its shared background service and resumes dead workers' sessions.`

## Check before you report done

- **History grep:** run on every edited file:
  `rg -n '\b(?i:used to|no longer|formerly|previously|replaces|is gone|now)\b|\b(T|RV)-[0-9]+\b|\bDD-' <files>`
  Fix every history phrase and task, review or deep-dive id; `"now"` in the pattern is a prompt to look, so fix only
  contrastive uses.
- **Reader test:** pass the edited page alone (no extra context) to a fresh agent with three questions the page must
  answer plus "What is unclear or assumed?". Fix every miss without arguing: a miss counts only when the page fails its
  own purpose, and a question answered by pointing to the owning doc is a pass (never copy that doc in). If your role
  has no subagents, state that in your report.
- **Fact check:** verify every command, flag, path and symbol in the text exists (run `<cmd> --help`, open the file, or
  grep the code).
- **Report:** state what changed, each check result, and anything you flagged but left unchanged.

## Credit

Ideas adapted from Anthropic's skill authoring best practices and `doc-coauthoring` (Apache-2.0 repo),
`mlwelles/technical-writing-density` (MIT), and the AAIF and Philipp Schmid `AGENTS.md` guides. No text copied.
