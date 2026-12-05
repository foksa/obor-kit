# Console probe Q4: a prompt sent while the agent works (T-1801)

Probe Q4 of `docs/research/agent-console-plan.md`. It feeds N8 of `docs/ui/agent-control.md`: what a prompt typed
into an agent's pane while it works does, per kind and terminal. That becomes the kind fact and the row field
`while_working` (`queued`, `steers`, `unknown`). No product code changed.

- Date: 2026-12-05, one machine (macOS, Darwin 27.2).
- Versions: herdr 0.9.5, hc 0.1.22, rex 1.0.1; Claude Code 2.1.337 (haiku), Codex 0.172.0 (luna), OpenCode 2.2.0
  (deepseek), pi 1.7.0 (pi-live), Antigravity CLI 1.5.25 (Gemini 4 Hydrogen, low).
- Repeatable part: the row WW-L1 in `tests/conformance/live_working.go`. Run it with
  `make conformance TIER=live TURN=1 KIND=<kind> TERMINAL=herdr|hc|rex`. `TERMINAL=hc` and `TERMINAL=rex` run it after
  their own rows. `TERMINAL=herdr` starts the kind's worker through obor's herdr adapter and runs WW-L1 alone. The
  default herdr tier (no `TERMINAL`) does not run it.

## Method

Each pair ran in a throwaway session with a scratch project and kit: the lab's herdr session, a scratch hc core or a
scratch Rex server. Each kind ran as a worker started through obor's own adapter for that terminal (`hcLaunch`'s
launch, then `startPastDialog`), so it is the same start as the hc and Rex tiers.

1. The agent gets a sleep turn, typed through the send path below: "Run this shell command and wait for it to
   finish: `touch <lane>/ww-began && sleep 40 && touch <lane>/ww-ended`. Then reply with only the letters WWA
   followed by the result of 20+1."
2. The `ww-began` file shows. Four seconds later (status `working`), the marker prompt is sent: "WWQ. Reply with only
   the letters WWB followed by the result of 6*7." The row records how long the send took.
3. The row samples three things until the agent has been idle for 8 s with the marker answered, or for at most 180 s:
   the agent's status, the `ww-ended` file's time, and when WWB42 first showed.
4. Verdict (`wwVerdict`, unit-tested in `working_test.go`):
   - **refused**: nothing was typed.
   - **lost**: WWB42 never showed.
   - **steers**: the marker's answer came before the sleep ended, or before the turn's own WWA21 (or instead of it),
     or the marker's text shows before WWA21.
   - **queued**: otherwise, which means WWA21 came first and the marker ran as a turn of its own.

Answers are read from the screen. pi's are read from its session files (`--session-dir` in the scratch dir), because
its view stops following the newest message.

**The send path is serve's owner-prompt path.** Agents may not run `obor prompt`, so the row calls the code that
serve's `owner_prompt` calls, from conformance code. That is `port.Control`'s guard (refuses only a blocked pane or a
pane with no agent) in front of the terminal adapter's `Prompt`, with the input line kept (`clear` false), the same
call that `ownerPrompt` in `internal/app/ownerprompt.go` makes. The OP rows (`live_prompt.go`) go through the same
path. Serve's own checks run before this call: target, role, size, and the dialog refusal. None of them looks at
`working`, so this path is the whole question.

## Results

| Kind | herdr | hc | rex |
|---|---|---|---|
| claude | **steers**, send 0.30 s; WWB42 1.2-1.5 s after the sleep ended | **steers**, 0.20 s; +0.8 s | **steers**, 0.16 s; +1.0 s |
| codex | **steers**, 0.30 s; +1.9 s | **steers**, 0.20 s; +1.8 s | **steers**, 0.15 s; +1.6 s |
| opencode | **steers**, 0.30 s; +1.4 s | **steers**, 0.21 s; +2.6 s | **steers**, 0.14 s; +1.6 s |
| pi | **steers**, 0.30 s; +1.6 s | **steers**, 0.20 s; +6.4 s | **steers**, 0.12 s; +1.3 s |
| agy | not measured: quota | not measured: quota | not measured: quota |

No pair queued, lost or refused the marker. "Send" is how long the terminal took to type the marker. "+n s" is how
long after the sleep ended WWB42 first showed.

Facts behind the table (WW-L1's lines):

- **One turn, not two.** On every measured pair the status went `working → idle` (or `done`) once after the send.
  The marker never started a second turn. The agent read it inside the running turn, right after the tool returned,
  and WWB42 showed 1-2 s after the sleep ended (pi on hc: 6.4 s).
- **The marker takes the turn over.** None of the agents answered the sleep turn's own WWA21. Each one answered only
  WWB42. On screen the marker shows as a user message before that answer:
  - Claude: `❯ WWQ. …` then `⏺ WWB42`
  - Codex: `› WWQ. …` then `• WWB42`
  - OpenCode: `┃ WWQ. …` then `WWB42`
  - pi's session file holds the marker as a user message after the tool result, and its thinking reads "…asking me
    to reply with only the letters WWB…"

  With the small models used here, a later prompt that conflicts with the turn's request wins. It is not added on
  top of that request.
- **No terminal holds the text.** herdr's `agent.prompt` answered in 0.30 s, hc's `terminal.send` in 0.20 s and Rex's
  paste in 0.12-0.16 s. In every case the text was typed into the working TUI at once, and the CLI decided what to
  do with it. The terminal makes no difference to the verdict.
- **agy is unmeasured.** The account's quota ran out ("Individual quota reached … Resets in 81h…", on all three
  terminals). The sleep turn never ran, so WW-L1 gives a WARN with that line. Run it again after the reset.

## What it changes

- **N8's values.** The data gives `while_working: steers` for claude, codex, opencode and pi, on herdr, hc and Rex
  alike. agy stays `unknown` until it is measured. The fact is per kind, not per terminal. Nothing measured is
  `queued`, so the box's placeholder can say the agent reads the prompt during its current turn, for example
  "Prompt ob-lead — it reads this after its current step". It should not promise "after the turn".
- **The box stays live while the agent works.** Serve and the guard refuse only `blocked`, and every kind took the
  text. A send while working needs no special state.
- **The pending line on hc.** hc's send returned in 0.20 s, about the same as herdr (0.30 s) and Rex (0.15 s). The
  design's "Sending to ob-lead…" needs no hc wording of its own. The "done" line's rule "goes away when the status
  turns to working" never fires for a send that lands mid-turn, because the status is `working` already. Its 10 s
  timeout is what clears it.
- **Correction to the plan's N8 note.** The plan says "herdr queues a prompt at a working agent". The comment on
  `herdr.Socket.Prompt` says the same ("a working one queues the text"). End to end, that is not what an owner sees.
  herdr types the text at once, and each measured CLI steers it into the running turn.

## Limits

- One sample per pair, on the cheapest model per kind. "The marker takes the turn over" is model behaviour. A
  stronger model may answer both prompts.
- The marker arrived during a tool call, so the CLI had a next step at which to read it. A turn that only writes
  text and has no tool boundary left was not probed. A kind may hold the prompt until such a turn ends, which would
  look like `queued`.
- Answers are matched in the screen text: Claude, Codex and OpenCode through the terminal's recent text, pi through
  its session files.
