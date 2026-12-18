// The Settings page's presentation rules: the words for each note kind, the delay's segments, a project's mute and
// kinds as the page says them, the head card's state, and the edits a control makes to the file's sparse document.
// Go decides every effective value, every mute's end and whether quiet hours hold now (SettingsAnswer); a value the
// file leaves out is shown as Go's default (SettingsAnswer.defaults). Every end the page shows is Go's text on the
// host's clock; only the browser's own events (a save, a test note) read on the browser's. Nothing here decides when a
// note goes.
import type {
  Click, LeftBehindProject, MuteChoice, NoteKind, NotifyInfo, ProjectNotes, Settings, SettingsAnswer, SettingsProjectState,
  SettingsTestAnswer,
} from "../client/types";

// KINDS is every note kind, in Go's order (osnotify.Kinds; internal/web's types test compares the two).
export const KINDS = ["needs_you", "dialog", "lead_asks", "idle", "restart_failed", "terminal_gone", "internet_open", "plugin"] as const satisfies readonly NoteKind[];

// KIND_TEXT is each kind's row: its name, what raises it, its short name in a project's summary, and its note's title
// for project p.
export const KIND_TEXT: Record<NoteKind, { name: string; what: string; short: string; title: (p: string) => string }> = {
  needs_you: {
    name: "Something needs you",
    what: "a check failed, a worker reports Blocked:, a merge is held, the nightly is red, a stopped agent did not resume",
    short: "needs you",
    title: (p) => `obor: ${p} needs you`,
  },
  dialog: {
    name: "An agent waits at a dialog",
    what: "a permission prompt, a question or a trust dialog, of the lead, a worker or a role agent",
    short: "dialog",
    title: (p) => `obor: ${p}: <agent> waits on you`,
  },
  lead_asks: {
    name: "The lead asks you",
    what: "the lead stopped to wait on your answer (obor idle --owner)",
    short: "lead asks",
    title: (p) => `obor: ${p} waits on you`,
  },
  idle: {
    name: "A project is idle",
    what: "nothing in flight for 30 min and the lead has not said why, or a wait on you ran 12 h",
    short: "idle",
    title: (p) => `obor: ${p} is idle`,
  },
  restart_failed: {
    name: "A background restart failed",
    what: "a scheduled obor restart or stop of an agent did not run · shows in quiet hours too",
    short: "restart failed",
    title: (p) => `obor: ${p}: <agent> restart failed`,
  },
  terminal_gone: {
    name: "The terminal is not running",
    what: "serve has had no terminal for 5 min · one note for every project that waits for it",
    short: "terminal gone",
    title: () => "obor: no terminal",
  },
  internet_open: {
    name: "obor web is open to the internet",
    what: "a Tailscale Funnel rule forwards to obor web · one note, gone with the rule · shows in quiet hours too",
    short: "open to the internet",
    title: () => "obor: open to the internet",
  },
  plugin: {
    name: "A plugin does not run",
    what: "it ended five times in a row, or its files changed on disk · one note per plugin, gone once it runs again",
    short: "plugin",
    title: () => "obor: plugin <name> is failing",
  },
};

// PROJECT_KINDS are the kinds a project can set for itself: the internet and the plugin note are the machine's, of no
// project.
export const PROJECT_KINDS: readonly NoteKind[] = KINDS.filter((k) => k !== "internet_open" && k !== "plugin");

// DELAYED are the kinds that wait the delay before their note goes.
export const DELAYED: readonly NoteKind[] = ["dialog", "lead_asks"];

// ---- the shown values: the file's, else Go's default ----

const notesOf = (s: Settings | undefined) => s?.notifications ?? {};

// machineKind is whether kind is on for every project (a project's own value aside).
export function machineKind(s: Settings, d: Settings, kind: NoteKind): boolean {
  return notesOf(s).kinds?.[kind] ?? notesOf(d).kinds?.[kind] === true;
}

export function leadHandlesOf(s: Settings, d: Settings): boolean {
  return notesOf(s).lead_handles_needs ?? notesOf(d).lead_handles_needs === true;
}

export function delayOf(s: Settings, d: Settings): number {
  return notesOf(s).wait_delay ?? notesOf(d).wait_delay ?? 0;
}

// clickOf is what a click on a note opens (macOS): the file's choice, else Go's default.
export function clickOf(s: Settings, d: Settings): Click {
  return notesOf(s).click ?? notesOf(d).click ?? "terminal";
}

// CLICKS are the click choice's segments (value, text).
export const CLICKS: [Click, string][] = [["terminal", "the terminal"], ["web", "obor web"]];

// QUIET_START is the period a first switch-on of quiet hours proposes (the file has no times yet).
export const QUIET_START = { from: "22:00", to: "08:00" };

// quietOf is the quiet hours as the controls show them: on (an object with enabled absent is on), and its times, or
// QUIET_START's while the file has none.
export function quietOf(s: Settings): { enabled: boolean; from: string; to: string } {
  const q = notesOf(s).quiet;
  return { enabled: !!q && q.enabled !== false, from: q?.from || QUIET_START.from, to: q?.to || QUIET_START.to };
}

// projectChoice is a project's own value for kind as Customise shows it: "machine" when it has none.
export function projectChoice(s: Settings, project: string, kind: NoteKind): "machine" | "on" | "off" {
  const v = notesOf(s).projects?.[project]?.kinds?.[kind];
  return v === undefined ? "machine" : v ? "on" : "off";
}

// choiceOptions are Customise's three segments for kind: the first follows the machine's switch.
export function choiceOptions(machineOn: boolean): [string, string][] {
  return [["machine", `This machine · ${machineOn ? "on" : "off"}`], ["on", "On"], ["off", "Off"]];
}

// DELAYS are the delay's segments (seconds, text).
export const DELAYS: [number, string][] = [[0, "At once"], [30, "30 s"], [60, "1 min"], [120, "2 min"], [300, "5 min"]];

// delayText is a delay as the page says it: whole minutes in minutes, anything else in seconds.
export function delayText(sec: number): string {
  if (sec === 0) return "At once";
  return sec % 60 === 0 ? `${sec / 60} min` : `${sec} s`;
}

// delayOptions are the segments for delay sec: DELAYS, and a value set by hand outside them as its own sixth segment.
export function delayOptions(sec: number): [string, string][] {
  const opts: [string, string][] = DELAYS.map(([v, t]) => [String(v), t]);
  if (!DELAYS.some(([v]) => v === sec)) opts.push([String(sec), delayText(sec)]);
  return opts;
}

// delayChip is a delayed kind's chip: "after 1 min", none at 0.
export const delayChip = (sec: number) => (sec > 0 ? `after ${delayText(sec)}` : "");

// ---- times ----

const hhmm = (d: Date) => d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });

// clockText is a time of day (ms) on the browser's clock, for the browser's own events (the save state, the test note):
// "12:41".
export const clockText = (ms: number) => hhmm(new Date(ms));

// browserOffset is the browser's UTC offset now, in seconds east (SettingsAnswer.offset's form).
export const browserOffset = () => -new Date().getTimezoneOffset() * 60;

// hostZone is the label that names the host's clock ("host time, CET") where the browser's offset (seconds east)
// differs from the host's, "" where they agree.
export function hostZone(a: { zone: string; offset: number }, browser: number): string {
  return a.offset === browser ? "" : `host time, ${a.zone}`;
}

// timeError is why a typed quiet time saves nothing ("": it saves): v is null while the field is not a whole time.
export function timeError(v: string | null, other: string): string {
  if (v === null) return "a time like 22:00";
  if (v === other) return "From and To must differ";
  return "";
}

// ---- projects ----

// muteText is a project row's Notes pill: on, or muted (until when, on the host's clock).
export function muteText(p: SettingsProjectState): string {
  if (!p.muted) return "on";
  return p.mute_until_text ? `muted · until ${p.mute_until_text}` : "muted";
}

// kindsDiffer is what of a project's effective kinds differs from the machine's switches ([] when none does).
export function kindsDiffer(p: SettingsProjectState, s: Settings, d: Settings): NoteKind[] {
  return PROJECT_KINDS.filter((k) => p.kinds[k] !== undefined && p.kinds[k] !== machineKind(s, d, k));
}

// kindsText is a project row's Kinds cell.
export function kindsText(p: SettingsProjectState, s: Settings, d: Settings): string {
  const diff = kindsDiffer(p, s, d);
  if (!diff.length) return "as this machine";
  return diff.map((k) => `${KIND_TEXT[k].short} ${p.kinds[k] ? "on" : "off"}`).join(" · ");
}

// muteChoiceText is a mute menu item.
export function muteChoiceText(c: MuteChoice): string {
  if (c.id === "1h") return "for 1 hour";
  if (c.id === "3h") return "for 3 hours";
  if (!c.until) return "until I unmute it";
  return `until ${c.until_text}`;
}

// heldText is what an entry left behind holds: its mute (Go sends a timed mute's end while it holds) and its kinds.
export function heldText(l: LeftBehindProject): string {
  const parts: string[] = [];
  if (l.mute === "on") parts.push("muted until I unmute it");
  else if (l.mute) parts.push(l.mute_until_text ? `muted until ${l.mute_until_text}` : "a mute that has ended");
  const kinds = KINDS.filter((k) => l.kinds?.[k] !== undefined);
  if (kinds.length) parts.push(kinds.map((k) => `${KIND_TEXT[k].short} ${l.kinds![k] ? "on" : "off"}`).join(", "));
  return parts.join(" · ");
}

// ---- the file's state and the head card ----

// readOnlyReason is why the page saves nothing ("": it saves): the file does not load, or holds a key obor does not
// know (the save would drop it).
export function readOnlyReason(a: SettingsAnswer): string {
  if (a.error) return a.error;
  if (a.warnings.length) return a.warnings.join("; ");
  return "";
}

export type Tone = "ok" | "wait" | "bad" | "info";
export type HeadIcon = "bell" | "moon" | "muted" | "warn";
export interface Head {
  tone: Tone;
  icon: HeadIcon;
  title: string;
  text: string;
}

// UNREADABLE is what a file that does not load means for notes: each running serve keeps what it read last, a serve
// that starts meanwhile reads none.
export const UNREADABLE =
  "Running serves keep the last settings they read. A serve that starts before the file is fixed uses the defaults. Fix the file by hand.";

// headCard is the notifications card's state: a file that does not load first (the page is read only and shows no
// value), then quiet hours now, then what the desktop backend says.
export function headCard(a: SettingsAnswer): Head {
  if (a.unreadable) {
    return { tone: "bad", icon: "warn", title: "settings.json does not load", text: `${a.error}. ${UNREADABLE}` };
  }
  if (a.warnings.length) {
    return { tone: "bad", icon: "warn", title: "settings.json holds a key obor does not know",
      text: `${a.path}: ${a.warnings.join("; ")}. Notes follow its known keys; the page is read only until it is fixed by hand.` };
  }
  if (a.quiet?.now && a.quiet.end_text) {
    const end = a.quiet.end_text;
    return { tone: "wait", icon: "moon", title: `Quiet hours · until ${end}`,
      text: `Notes wait until ${end}; then one note per project for what fell due and is still open. A failed restart, and obor web open to the internet, show at once.` };
  }
  return notifyCard(a.notify);
}

function notifyCard(n: NotifyInfo): Head {
  if (n.backend === "app" && n.authorization === "denied") {
    return { tone: "bad", icon: "muted", title: "macOS shows no obor notes",
      text: "Notifications are off for obor in System Settings › Notifications › obor. Turn them on there; this page cannot." };
  }
  if (n.backend === "app" && n.capable === false) {
    return { tone: "bad", icon: "muted", title: "The obor app takes no notes",
      text: "obor web finds no obor app here that can show a note; notes go on to a terminal's toast." };
  }
  if (n.backend === "app") {
    const allowed = n.authorization === "authorized" || n.authorization === "provisional";
    return { tone: "ok", icon: "bell", title: "Notifications are on",
      text: "through the obor app" + (allowed ? " · macOS allows them" : "") };
  }
  if (n.backend === "dbus") return { tone: "ok", icon: "bell", title: "Notifications are on", text: "through D-Bus" };
  return { tone: "info", icon: "bell", title: "No desktop notes on this machine",
    text: "obor knows no desktop backend here; notes go to a terminal's toast." };
}

// testText is a test note's outcome: what took it and when (ms).
export function testText(r: SettingsTestAnswer, at: number): string {
  const by = r.backend === "app" ? "the obor app" : r.backend === "dbus" ? "D-Bus" : r.backend;
  return `handed to ${by} at ${clockText(at)}. It tests this machine's desktop notes, not a terminal's toast.`;
}

// ---- edits: each control's change to the whole sparse document ----

export type Edit = (s: Settings) => Settings;

// change copies s, lets fn change its notifications, and drops what it left empty, so the document stays sparse.
function change(s: Settings, fn: (n: NonNullable<Settings["notifications"]>) => void): Settings {
  const next: Settings = JSON.parse(JSON.stringify(s ?? {})); // a JSON copy: s may be the page's state proxy
  const n = (next.notifications ??= {});
  fn(n);
  for (const [name, p] of Object.entries(n.projects ?? {})) {
    if (p.kinds && !Object.keys(p.kinds).length) delete p.kinds;
    if (!p.mute) delete p.mute;
    if (!Object.keys(p).length) delete n.projects![name];
  }
  if (n.projects && !Object.keys(n.projects).length) delete n.projects;
  if (n.kinds && !Object.keys(n.kinds).length) delete n.kinds;
  if (!Object.keys(n).length) delete next.notifications;
  return next;
}

const project = (n: NonNullable<Settings["notifications"]>, name: string): ProjectNotes =>
  ((n.projects ??= {})[name] ??= {});

export const setKind = (kind: NoteKind, on: boolean): Edit => (s) => change(s, (n) => { (n.kinds ??= {})[kind] = on; });
export const setLeadHandles = (on: boolean): Edit => (s) => change(s, (n) => { n.lead_handles_needs = on; });
export const setDelay = (sec: number): Edit => (s) => change(s, (n) => { n.wait_delay = sec; });
export const setClick = (click: Click): Edit => (s) => change(s, (n) => { n.click = click; });
// setQuiet keeps the times whether the hours are on or off.
export const setQuiet = (q: { enabled: boolean; from: string; to: string }): Edit => (s) =>
  change(s, (n) => { n.quiet = { enabled: q.enabled, from: q.from, to: q.to }; });
// setMute mutes project with a mute value of the server's mute_choices (null: unmutes it).
export const setMute = (name: string, mute: string | null): Edit => (s) =>
  change(s, (n) => { if (mute) project(n, name).mute = mute; else if (n.projects?.[name]) delete n.projects[name].mute; });
// setProjectKind sets project's own value for kind (null: it follows the machine's again).
export const setProjectKind = (name: string, kind: NoteKind, v: boolean | null): Edit => (s) =>
  change(s, (n) => {
    if (v !== null) (project(n, name).kinds ??= {})[kind] = v;
    else if (n.projects?.[name]?.kinds) delete n.projects[name].kinds![kind];
  });
// removeProject drops an entry (one left behind).
export const removeProject = (name: string): Edit => (s) => change(s, (n) => { if (n.projects) delete n.projects[name]; });
