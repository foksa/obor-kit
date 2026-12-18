// The plugin section's presentation (ui/Plugins and its parts): the colour of each state, what a setting's field shows,
// the edits a form holds and the save they make, and the foot's words. Go decides every state, reason and time, and
// whether a value is one its setting takes; the page knows five kinds of setting and no plugin by name.
import type { PluginRow, PluginSetting } from "../client/types";
import type { Tone } from "./format";

// stateTone is a plugin state's colour; a state this page does not know is grey.
export function stateTone(state: string): Tone {
  switch (state) {
    case "running": return "ok";
    case "restarting":
    case "stopping": return "info";
    case "needs settings": return "wait";
    case "cannot start":
    case "failing":
    case "changed on disk": return "bad";
    default: return "idle";
  }
}

// needYouText is the jump row's count ("" for none).
export function needYouText(plugins: PluginRow[]): string {
  const n = plugins.filter((p) => p.needs_you).length;
  return n ? `${n} ${n === 1 ? "needs" : "need"} you` : "";
}

// Piece is a part of a line: obor's words, or somebody else's (theirs), which the page isolates.
export interface Piece {
  text: string;
  theirs?: boolean;
}

// reasonPieces is a state's reason with the settings' titles in it marked as the author's, so that a right-to-left title
// does not reorder obor's words beside it.
export function reasonPieces(reason: string, settings: PluginSetting[]): Piece[] {
  const titles = settings.map(titleOf).filter((t) => reason.includes(t)).sort((a, b) => b.length - a.length);
  let pieces: Piece[] = [{ text: reason }];
  for (const title of titles) {
    pieces = pieces.flatMap((p) => {
      if (p.theirs) return [p];
      return p.text.split(title).flatMap((text, i) => (i ? [{ text: title, theirs: true }, { text }] : [{ text }]));
    });
  }
  return pieces.filter((p) => p.text !== "");
}

// ---- a setting ----

// titleOf is the author's title, or the key where it shows nothing.
export const titleOf = (s: PluginSetting): string => s.title || s.key;

// Edit is an unsaved change of one setting: a text (empty takes the value out of the file), a switch, or null, a stored
// secret to take out.
export type Edit = string | boolean | null;
export type Edits = Readonly<Record<string, Edit>>;

// textOf is what a text or number field shows: its edit, else the stored value.
export function textOf(s: PluginSetting, edit: Edit | undefined): string {
  if (typeof edit === "string") return edit;
  return s.value === undefined ? "" : String(s.value);
}

// onOf is a switch's position: its edit, the stored one, else the default's.
export function onOf(s: PluginSetting, edit: Edit | undefined): boolean {
  if (typeof edit === "boolean") return edit;
  return typeof s.value === "boolean" ? s.value : s.default === true;
}

// choiceOf is the selected choice's value: its edit, the stored one, else the default ("" for none).
export function choiceOf(s: PluginSetting, edit: Edit | undefined): string {
  if (typeof edit === "string") return edit;
  return String(s.value ?? s.default ?? "");
}

// choiceOptions are a choice's options: Not set first where the owner may leave it so and no default takes its place.
export function choiceOptions(s: PluginSetting): { value: string; label: string }[] {
  const options = (s.choices ?? []).map((c) => ({ value: c.value, label: c.title }));
  return s.required || s.default !== undefined ? options : [{ value: "", label: "Not set" }, ...options];
}

// own is record's own value at key: a setting may be named constructor or __proto__, which every object inherits.
export const own = <T>(record: Readonly<Record<string, T>>, key: string): T | undefined =>
  Object.hasOwn(record, key) ? record[key] : undefined;

// withEdit is edits with s set to v. An edit that leaves what is stored is none. A stored value that the setting does not
// take has no such edit: whatever is chosen replaces it.
export function withEdit(edits: Edits, s: PluginSetting, v: Edit): Edits {
  const { [s.key]: _, ...rest } = edits;
  return leaves(s, v) ? rest : { ...rest, [s.key]: v };
}

function leaves(s: PluginSetting, v: Edit): boolean {
  if (s.type === "secret") return v === "" || (v === null && !s.set);
  if (s.problem) return false;
  if (s.type === "boolean") return v === (s.value ?? s.default);
  if (s.type === "choice") return v === choiceOf(s, undefined);
  return v === textOf(s, undefined);
}

// editsOf is edits without those of a setting the plugin does not have any more.
export function editsOf(settings: PluginSetting[], edits: Edits): Edits {
  return Object.fromEntries(settings.filter((s) => Object.hasOwn(edits, s.key)).map((s) => [s.key, edits[s.key]]));
}

// saveOf is what a save of edits sends: the values to set, a number as one where its text is one (Go words what is
// wrong with any other text), and the keys to take out of the file.
export function saveOf(settings: PluginSetting[], edits: Edits): { set: Record<string, unknown>; clear: string[] } {
  const set: [string, unknown][] = [];
  const clear: string[] = [];
  for (const s of settings) {
    const v = own(edits, s.key);
    if (v === undefined) continue;
    const text = typeof v === "string" && s.type === "number" ? v.trim() : v;
    if (text === null || text === "") clear.push(s.key);
    else set.push([s.key, s.type === "number" ? numberOf(text as string) : text]);
  }
  return { set: Object.fromEntries(set), clear };
}

const numberOf = (text: string): number | string => (/^[+-]?(\d+\.?\d*|\.\d+)(e[+-]?\d+)?$/i.test(text) ? Number(text) : text);

// hintOf is the line under a field: its range and what an empty field means. A secret's line is its own field's.
export function hintOf(s: PluginSetting): Piece[] {
  const d = s.default;
  switch (s.type) {
    case "string":
      return d === undefined || d === "" ? [] : [{ text: "Empty uses the default, “" }, { text: String(d), theirs: true }, { text: "”" }];
    case "number": {
      const range = s.min !== undefined && s.max !== undefined ? `${s.min} to ${s.max}`
        : s.min !== undefined ? `${s.min} or more` : s.max !== undefined ? `${s.max} or less` : "";
      const empty = d === undefined ? "" : `${range ? " · empty" : "Empty"} uses the default, ${d}`;
      return range || empty ? [{ text: range + empty }] : [];
    }
    case "boolean":
      return d === undefined ? [] : [{ text: `Default: ${d ? "on" : "off"}` }];
    case "choice":
      return d === undefined ? [] : [{ text: "Default: " }, { text: s.choices?.find((c) => c.value === d)?.title ?? String(d), theirs: true }];
  }
  return [];
}

// ---- the foot ----

// Result is what the last save, or the edits, came to.
export type Result =
  | { kind: "saved"; text: string }
  | { kind: "refused"; text: string } // nothing was saved
  | { kind: "maybe"; text: string } // no answer, or an unreadable one
  | { kind: "dropped"; text: string }; // the edits were typed for another installation

// saveLabel is the save button's: what the save does to the plugin.
export const saveLabel = (p: PluginRow): string => (p.on_save ? `Save and ${p.on_save}` : "Save");

// savedText is the foot after a save of p, the plugin as it was before it, at a time on the browser's clock.
export const savedText = (p: PluginRow, at: string): string =>
  `Saved ${at}` + (p.on_save ? ` · ${p.on_save}ed` : "");

export const droppedText = "This plugin was replaced or its settings changed. Your edits were dropped: enter them again.";

export const changesText = (n: number): string => `${n} unsaved change${n === 1 ? "" : "s"}`;

// idleText is the foot with no edits: what a save would do, or what keeps the plugin from starting.
export function idleText(p: PluginRow): string {
  const empty = p.empty_required;
  if (empty) return `${empty} required setting${empty === 1 ? " is" : "s are"} empty.`;
  return p.on_save ? `Saving ${p.on_save}s the plugin.` : "The plugin is off. Saving does not start it.";
}
