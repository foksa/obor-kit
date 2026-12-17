# Writing skills for the agents who write obor's docs

Question (lead brief): which public writing skills and guides fit obor's doc rules, and what would our own
`.agents/skills/<name>/SKILL.md` hold. Method: pages only, read through a fetch tool. Nothing downloaded or run.
Read 2026-12-17.

## Answer

Write one skill of our own, `writing-docs`, for docs workers (gemini) and the lead. No public skill fits as it is:
each is built for human readers and product docs, and none forbids history or asks for one rule in one place. Four
sources give most of what we need, as ideas to restate in our words:

1. Anthropic's skill authoring best practices (concision, one term per concept, no time-bound text, pointers over copies).
2. Anthropic's `doc-coauthoring` skill (the reader test: a fresh agent with no context reads the doc and answers questions).
3. `mlwelles/technical-writing-density` (MIT; cut words, but keep any reason or constraint that prevents a misreading).
4. The AGENTS.md guides (AAIF, Schmid): write only what an agent cannot infer; point to `file:line`, do not copy.

Optional second skill, later: `doc-review`, the reader test as a lead or reviewer step. Start with the reader test as a
section of `writing-docs`; split it only if it grows.

License: ideas and rules are not copyrightable; we copy no text and no file. Credit the Apache-2.0 and MIT sources in one
line at the foot of our SKILL.md anyway.

## obor's rules the skill must carry

From `AGENTS.md:10-14` and the lead skill (`skills/lead/SKILL.md`) and `docs/decisions.md:12`:

- Text says what is, never what was: no "used to", "no longer", "replaces the old"; no task or review ids in skills, role
  texts, templates, `docs/design.md`, help text, code comments. History lives in git, `docs/decisions.md`, release notes.
- Short. One rule in one place (a second place points to the first).
- Read by agents as well as people: exact commands, exact names, no idiom.
- The owner's rule on who writes: docs tasks carry `Model: gemini:high` (`docs/decisions.md:12`).

Neither "one rule in one place" nor the rule against ids is written down as such in the files I read (`AGENTS.md`,
`skills/lead/SKILL.md`, `docs/agents/lead.md` greps). The first is from the brief; the skill would be its first home.

## Candidates

"Fit" is against the four rules above. License is what the pages showed; "none found" means no LICENSE file or line on
the pages read.

### 1. Anthropic: Skill authoring best practices
- URL: https://platform.claude.com/docs/en/agents-and-tools/agent-skills/best-practices
- License: none stated on the page (documentation page, not a repo).
- Tells a writer: the context window is shared, so add only what the reader lacks. Match how tightly you specify to how
  fragile the task is. Keep the entry file an overview and link detail files one level deep. Write the description as what
  it does plus when to use it, in third person. Avoid time-sensitive text. Pick one term per concept and keep it.
- Fit: strong on short, one term, and no time-bound text. Conflict: it suggests a collapsed "old patterns" section for
  deprecated steps. obor puts that in git and `docs/decisions.md`, so we drop it. It also says 500 lines for a skill body;
  skill-creator's table-of-contents threshold (300 lines) and this page's (100 lines) differ.

### 2. Anthropic: `doc-coauthoring` skill
- URL: https://github.com/anthropics/skills/blob/main/skills/doc-coauthoring/SKILL.md
- License: none in the file. The repo README says "Many skills in this repo are open source (Apache 2.0)" and that the
  skills are for demonstration and education. I saw no top-level LICENSE file in the listing, so this skill's license is
  unconfirmed.
- Tells a writer: three stages. Gather context (audience, purpose, constraints). Build section by section, hardest first,
  summary last. Test with a reader: a fresh agent with no context gets the doc and predicted questions, and reports
  ambiguity, assumed knowledge and contradictions. Before finishing, cut filler and check that each sentence earns its place.
- Fit: the reader test is the best fit for "read by agents": it checks the doc the way obor's real readers use it. The
  interactive co-authoring with a human does not fit gemini workers; skip stages 1 and 2.

### 3. Anthropic: `skill-creator` skill (same repo)
- URL: https://github.com/anthropics/skills/blob/main/skills/skill-creator/SKILL.md
- License: as above, none in the file.
- Tells a writer: explain why a rule matters instead of stacking ALWAYS and NEVER; use the imperative; keep the prompt
  lean; use examples but generalize from them; match jargon to the reader.
- Fit: partial. "Explain why" is useful for rules a worker may skip; for a doc style skill keep it to one clause per rule.
  Most of the file is about testing and shipping skills, not about prose.

### 4. obra/superpowers: `writing-skills`
- URL: https://github.com/obra/superpowers/blob/main/skills/writing-skills/SKILL.md
- License: MIT, Copyright (c) 2025 Jesse Vincent (https://github.com/obra/superpowers/blob/main/LICENSE).
- Tells a writer: the description says only when to use the skill (a description that sums up the steps lets an agent skip
  the body). Third person, search words early, one full example. Heavy reference goes in separate files. Positive recipes
  work better than prohibitions for shaping problems. Test against baseline scenarios before writing.
- Fit: about writing skills, not docs. Useful for how to shape our SKILL.md (a "Use when" description, one example); not
  for the prose rules. Its "positive recipe, not prohibition" point cuts against a skill built on "never write history";
  state the rule as "describe the current behaviour" with the banned phrases as examples.

### 5. cursor/plugins: `pstack` technical-writing
- URL: https://github.com/cursor/plugins/blob/main/pstack/skills/technical-writing/SKILL.md
- License: none found (the repo's LICENSE path returned 404 when read).
- Tells a writer: one document, one Diataxis mode. Second person, present tense, commands with the condition first. One
  instruction per sentence; split instructions over about 20 words and other sentences over about 25. Plain global English:
  no idioms, no slashes, "use" not "utilize". PR bodies readable in under a minute, logs linked not pasted.
- Fit: good for gemini (hard numeric limits are easy to follow and to check) and for agent readers (no idiom). 70 lines,
  so it is a model for our size. No license, so we only take the ideas. It bans semicolons and em dashes; that is a style
  choice obor has not made.

### 6. SeverinAlexB/technical-writing-skill
- URL: https://github.com/SeverinAlexB/technical-writing-skill
- License: none found. 2 commits, 0 stars.
- Tells a writer: ISO 24495-1 plain language plus Google developer style. Lead with the outcome. Task headings for
  procedures. Use "must", "should", "can" exactly. One term per concept. Keep qualifiers like "by default". On edits, do not
  cut technical content: shorter is not always clearer. Agents: verify facts against the source and report what was checked.
- Fit: "keep qualifiers, do not cut content" is a needed brake on "short" for gemini, which may over-trim. Immature repo.

### 7. mlwelles/technical-writing-density
- URL: https://github.com/mlwelles/technical-writing-density
- License: MIT, Copyright (c) 2026 Michael Welles.
- Tells a writer: concision is density, not length. Cut filler and hedges; keep any reason, constraint or
  disambiguation that prevents a misreading, even if the sentence grows. Active voice, concrete nouns, one idea per
  sentence; lists for distinct items (options, error codes, steps).
- Fit: strong on short without loss; it states the brake in the same place as the rule. Depends on a companion skill
  (`writing-clearly-and-concisely`) that I did not read. 6 commits, 2 stars.

### 8. AGENTS.md guides: AAIF and Philipp Schmid
- URLs: https://aaif.io/blog/writing-an-effective-agents-md (Steve Kearns, 2026-08-13);
  https://www.philschmid.de/writing-good-agents (2026-02-24).
- License: none stated (Schmid's footer reads "© 2026").
- Tell a writer: put only what an agent cannot safely infer (non-obvious commands, files not to edit, dependency
  direction). Exact commands. No directory listings, generic advice, or copies of docs; point to `file:line`. Keep it short
  (Schmid: under about 300 lines, ideally under 60); no style rules a linter can enforce; link task docs instead of inlining.
  AAIF cites two arXiv studies (2602.11988, 2601.20404) that I did not fetch. Schmid reports generated context files
  helped only when no other docs existed and hurt when they repeated what an agent could find.
- Fit: the closest match to "read by agents" and "one rule in one place": a doc that restates the code is a second place.
  They are about instruction files, not all docs, so apply the "do not repeat what is discoverable" test to every doc.

### 9. Other SKILL.md packages (read, lower fit)
- `Xamfonos/technical-writing-best-practices`, MIT (c) 2025 Henry Bassey, 26 principles for developer blogs and tutorials.
  https://github.com/Xamfonos/technical-writing-best-practices. Narrative-arc advice; poor fit for reference docs. Its
  "replace hedges with observed facts, vague adjectives with measures" is worth a line.
- `kevinslin/llm` `write-tech-docs`, no license found (LICENSE path 404).
  https://github.com/kevinslin/llm/blob/main/skills/write-tech-docs/SKILL.md. "Lead with value, show the best path only,
  one consolidated example." It contradicts itself for API docs (list all options). Ideas only.
- `alehkot/tech-writing-skills`, MIT (c) 2026 Aleh Kot, nine skills (66 commits, 0 stars). Read only `docs-style-editor`:
  a copyedit pass that must not change commands, paths or identifiers, and reports applied changes apart from questions.
  https://github.com/alehkot/tech-writing-skills. Good model for a review output. It says parts are adapted from Google's
  style guide under CC BY 4.0.

### 10. Style guides and frameworks (no SKILL.md read)
- Google developer documentation style guide: https://developers.google.com/style. Its about page says project style comes
  first, then this guide, then others. I did not see the license on the page read; it is reported to be CC BY 4.0
  (alehkot's skill says so for what it adapted). Unverified here.
- Diataxis: https://diataxis.fr/ (Daniele Procida; source repo named on the colophon). License not shown on the pages read.
  Four kinds of page (tutorial, how-to, reference, explanation), one need each. Fit: "one doc, one purpose" supports
  short and one rule in one place. Large; take only the one-mode rule.
- Mintlify on `skill.md` and `AGENTS.md` vs `CLAUDE.md`: https://www.mintlify.com/blog/skill-md,
  https://www.mintlify.com/library/agents-md-vs-claude-md. Vendor pages. Keep repo rules apart from product docs; do not
  paste API docs into instruction files since they go stale. No license shown.
- LogRocket on agent-friendly API docs: https://blog.logrocket.com/how-write-agent-friendly-api-documentation/ (Frank
  Joseph, 2026-05-01). State preconditions, valid states, errors, next steps; one name per field; say when not to use a
  tool. No license shown.

## Sketch: `.agents/skills/writing-docs/SKILL.md`

Placement: `.agents/skills/` is where `ui-sdk` already sits and where agy-kind workers load skills; the lead's own skill
lives in `skills/lead/` (plugin). Whether gemini's kind loads `.agents/skills/` without setup is not checked here (see
`skills/lead/agent-setup.md`, "what agents load").

```markdown
---
name: writing-docs
description: Use when writing or editing obor's skills, role texts, templates, docs/design.md, help text or code comments, or when reviewing such text. Rules for short, current, one-place text that agents and people both read.
---

# Writing obor docs

(Opening line: who reads this text: an agent that has only this page, and the owner.)

## Rules
1. Say what is. No previous states ("used to", "no longer", "replaces the old", "is gone") and no task or review ids.
   Change history goes to the commit subject or `docs/decisions.md`, never into the text.
2. One rule, one place. Before writing a rule, grep for it. If it exists, link to it and do not restate it.
3. Cut every word that is not needed; keep each reason, condition or constraint that prevents a misreading, even if
   the sentence gets longer. Never cut a command, path, name or number.
4. One term per concept, the same everywhere (the name the code uses).
5. Exact over vague: the command to run, the file and line, the value. No "etc.", no "as needed", no idiom.
6. One instruction per sentence; condition first; imperative; "must" for a rule, "may" for a choice.
7. Write only what the reader cannot find in the code or in another doc. Point to `file:line`; do not copy code or output.
8. One doc, one purpose: a rule, a how-to, a reference, or a reason; do not mix.
(Each rule: one clause of why, only where a worker would skip it.)

## Before and after
(One pair for rule 1, one for rule 3: a history sentence rewritten as a current one; a padded sentence cut with its reason kept.)

## Check before you report done
- grep the text for: used to, no longer, formerly, previously, replaces, now (as a contrast), T-\d+, RV-\d+, DD-.
- Reader test: give the page, alone, to a fresh agent; ask three questions the page should answer, plus "what is unclear
  or assumed?". Fix every miss; do not argue with it.
- Facts: every command, path and flag in the text exists (run `--help`, open the file).
- Report: what changed, and what you flagged but did not change.

## Credit
Adapted ideas from Anthropic's skill authoring best practices and `doc-coauthoring` (Apache-2.0 repo), and
`mlwelles/technical-writing-density` (MIT). No text copied.
```

Notes on the sketch:
- Rule 3 carries the brake from sources 6 and 7, so a gemini worker does not trade accuracy for length.
- The grep list is mechanical on purpose: a worker can run it. A check in `make check` or a githook would hold the rule
  harder than a skill; that is a code task and outside this brief.
- The description starts with "Use when" and names the files (source 4 and source 1); it does not list the steps.
- Keep the body under about 60 lines. The lead briefs docs tasks with `Model: gemini:high` and names the skill in the spec.
- The history rule and the id rule are in `AGENTS.md`; the skill states them in its own words as the working copy, so
  rule 1 would be a second place. Either the skill links to `AGENTS.md:10-14` for rule 1, or `AGENTS.md` keeps one
  sentence and points to the skill. The lead decides; I recommend the skill owns the writing rules and `AGENTS.md` points to it.

## Not verified

- Licenses of Google's guide, Diataxis, the Anthropic skills (per file) and the three repos with none found: the pages
  read did not show them. Only the MIT repos' LICENSE files and the skills README note were read.
- Fern's "write LLM-friendly docs" page loaded empty; its claims are not used.
- Not read: `agentskills.io` spec, `writing-clearly-and-concisely`, the two arXiv studies, Anthropic prompting guides.
- I did not test any rule on gemini output. Whether the grep list and the reader test catch what gemini actually gets
  wrong needs a trial: have gemini write one doc with the skill and one without, then compare against the rules.
- Star and commit counts are from the pages' state on the day read.
