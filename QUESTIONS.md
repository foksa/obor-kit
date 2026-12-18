# Questions for the lead

## T-2288: `docs/design.md` does not name the internet note

"Owner notifications" lists the note kinds and the settings file's keys. Proposed:

- **Kinds:** add `internet_open` to both lists (on by default).
- A bullet after `terminal_gone`: "**`internet_open`:** while a Tailscale Funnel rule opens obor web to the internet, one
  note from obor web, on the desktop path alone. It is the machine's, of no project. obor web asks Tailscale every 5
  minutes when no page does, records the note in `${OBOR_STATE_HOME:-~/.obor}/internet-open-<port>`, and withdraws it once
  a read of the rules says the rule is gone. On Linux a note whose obor web restarted meanwhile stays until it expires."
- **The decision:** "quiet hours → held (not `restart_failed`)" becomes "(not `restart_failed` or `internet_open`)".
