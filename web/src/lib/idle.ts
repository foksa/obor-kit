// The idle line: serve says when the pipeline empties, the lead acknowledges with obor idle "<why>". The page
// words the state exactly as obor status does: "idle, not acknowledged since <time>", or "idle: <why>". An
// owner-wait is its own line, in force whatever the pipeline does.
import type { Idle, OwnerWait } from "../client/types";

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

// idleWhen is unix (epoch seconds) as obor status prints it: local "Jan 2 15:04" (Go's layout, no padded day).
export function idleWhen(unix: number): string {
  const d = new Date(unix * 1000);
  const day = String(d.getDate());
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `${MONTHS[d.getMonth()]} ${day} ${hh}:${mm}`;
}

// idleText is the idle banner's line: the lead's acknowledgement, or the unacknowledged state and since when.
export function idleText(i: Idle): string {
  if (i.acked) {
    return "idle: " + (i.why || "acknowledged");
  }
  return "idle, not acknowledged since " + idleWhen(i.since);
}

// ownerWaitText is the owner-wait's line, as obor status prints it: what the lead waits on and since when.
export function ownerWaitText(w: OwnerWait): string {
  return "waiting on owner: " + w.why + " (since " + idleWhen(w.since) + ")";
}

// ownerWaitBanner is the project page's owner-wait banner: the wait's line whatever the pipeline does, or nothing when
// the idle banner already words it (an idle state in force carries the owner-wait text).
export function ownerWaitBanner(i: Idle | undefined, w: OwnerWait | undefined): string {
  if (!w) return "";
  if (i && idleText(i).includes(ownerWaitText(w))) return "";
  return ownerWaitText(w);
}
