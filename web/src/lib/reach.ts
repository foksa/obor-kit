// The other-devices card's presentation (ui/Reach): the colour of each state and the ways in it lists. Go decides the
// state and words it (Reach.title, reason, warning and the notes).
import type { Reach, ReachAddress } from "../client/types";
import type { Tone } from "./format";

// reachTone is the state's colour. A stopped Tailscale with a rule in place is amber: the way in comes back with it.
export function reachTone(r: Reach): Tone {
  switch (r.state) {
    case "funnel": return "bad";
    case "listen":
    case "serve": return "ok";
    case "starting": return "info";
    case "no-rule":
    case "not-installed": return "idle";
    case "stopped": return r.on_note ? "idle" : "wait";
    default: return "wait"; // other-port, signed-out, could-not-ask
  }
}

// waysIn are the direct listener and rules open now, the internet's first ([] while no way in is open, whatever
// rules are in place).
export function waysIn(r: Reach): ReachAddress[] {
  if (!r.warning) return [];
  return [...r.addresses.filter((a) => a.kind === "funnel"), ...r.addresses.filter((a) => a.kind !== "funnel")];
}
