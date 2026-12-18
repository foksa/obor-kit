// The plugin section's data: GET /api/plugins kept current, one form per plugin (what it shows, its unsaved edits and what
// its last save came to), and the two writes. A form lives as long as the page: closing a row, or a list that does not
// load for a while, keeps its edits; leaving the page drops them, a typed secret too. A refresh never changes an edit: the
// other fields show the file's values, and a form whose file changed under its edits says so. Edits typed for another
// installation or other settings are dropped. A read that began before or during a write shows the write's answer instead.
import { ApiError } from "../client/api";
import type { PluginRow, PluginsAnswer, PluginSetting } from "../client/types";
import { Live } from "./live.svelte";
import { droppedText, editsOf, own, saveOf, savedText, withEdit, type Edit, type Edits, type Result } from "./plugins";
import { clockText } from "./settings";

export interface PluginApi {
  plugins(signal?: AbortSignal): Promise<PluginsAnswer>;
  pluginsSave(b: { name: string; base: string; set: Record<string, unknown>; clear: string[] }): Promise<PluginsAnswer>;
  pluginsEnable(b: { name: string; enabled: boolean }): Promise<PluginsAnswer>;
}

export type Tab = "settings" | "log" | "manage";

// REFRESH_MS is how often the section reads again: a plugin takes seconds to stop or to start again.
const REFRESH_MS = 2000;

export class PluginForm {
  open = $state(false);
  tab = $state<Tab>("settings");
  edits = $state.raw<Edits>({});
  // base is the row's revision (its installation, schema and settings file) the edits were begun on.
  base = $state("");
  // installation is the row's at that time: the edits are for it alone.
  installation = "";
  // errors is what the last save refused, per key, until that setting is edited.
  errors = $state.raw<Record<string, string>>({});
  result = $state.raw<Result | null>(null);
  saving = $state(false);
  // round moves when the edits end (saved, discarded or dropped): a field's own state, such as an open Replace, starts anew.
  round = $state(0);
  switching = $state<boolean | null>(null); // the position a switch asked for, while it is asked
  switchError = $state("");

  edit(p: PluginRow, s: PluginSetting, v: Edit) {
    const before = editsOf(p.settings, this.edits);
    if (!Object.keys(before).length) {
      this.base = p.rev;
      this.installation = p.installation;
    }
    this.edits = withEdit(before, s, v);
    const { [s.key]: _, ...errors } = this.errors;
    this.errors = errors;
    this.result = null;
  }

  discard() {
    this.edits = {};
    this.errors = {};
    this.result = null;
    this.round++;
  }

  // keepFor drops what was typed for, or refused by, another installation than p's. A row whose manifest does not load has
  // no installation: it takes no save, and the edits wait for one that does.
  keepFor(p: PluginRow) {
    if (!p.installation || p.installation === this.installation) return;
    const typed = Object.keys(this.edits).length > 0;
    if (!typed && !Object.keys(this.errors).length) return;
    this.discard();
    if (typed) this.result = { kind: "dropped", text: droppedText };
  }

  count(p: PluginRow): number {
    return Object.keys(editsOf(p.settings, this.edits)).length;
  }

  // changedElsewhere is whether the row's revision moved since the edits were begun.
  changedElsewhere(p: PluginRow): boolean {
    return !this.saving && this.count(p) > 0 && this.base !== p.rev;
  }
}

export class PluginStore {
  readonly live: Live<PluginsAnswer>;
  private forms = new Map<string, PluginForm>();
  private seen = new Set<string>();
  private epoch = 0; // moves when a write starts and when it ends
  private reads = 0;
  private shown = 0; // the latest read that was shown

  constructor(private api: PluginApi, private now: () => number = Date.now) {
    this.live = new Live<PluginsAnswer>((sig) => this.load(sig), "", REFRESH_MS);
  }

  form(name: string): PluginForm {
    let f = this.forms.get(name);
    if (!f) this.forms.set(name, (f = new PluginForm()));
    return f;
  }

  private async load(sig?: AbortSignal): Promise<PluginsAnswer> {
    const epoch = this.epoch;
    const read = ++this.reads;
    const a = await this.api.plugins(sig);
    if ((epoch !== this.epoch || read < this.shown) && this.live.data) return this.live.data;
    this.shown = read;
    this.take(a);
    return a;
  }

  // take is what every answer goes through before it is shown.
  private take(a: PluginsAnswer) {
    for (const p of a.plugins) this.forms.get(p.name)?.keepFor(p);
    this.opened(a);
  }

  // opened opens each plugin that lacks settings when the page first sees it, once its first start has been tried.
  private opened(a: PluginsAnswer) {
    for (const p of a.plugins) {
      if (this.seen.has(p.name) || p.state === "restarting") continue;
      this.seen.add(p.name);
      if (p.state === "needs settings") this.form(p.name).open = true;
    }
  }

  private show(a: PluginsAnswer) {
    this.take(a);
    this.live.data = a;
    this.live.error = "";
  }

  private async write(send: () => Promise<PluginsAnswer>): Promise<PluginsAnswer> {
    this.epoch++;
    try {
      const a = await send();
      if (!readable(a)) throw new ApiError("obor web's answer could not be read", 200, "", true);
      this.show(a);
      return a;
    } finally {
      this.epoch++;
    }
  }

  private async again(): Promise<boolean> {
    try {
      return await this.live.read();
    } catch {
      return false; // shown as the section's error
    }
  }

  async enable(p: PluginRow, on: boolean) {
    const f = this.form(p.name);
    if (f.switching !== null) return;
    f.switching = on;
    f.switchError = "";
    try {
      await this.write(() => this.api.pluginsEnable({ name: p.name, enabled: on }));
    } catch (e) {
      f.switchError = `${refusedFor(e) ? "Not" : "Maybe not"} switched ${on ? "on" : "off"}: ${(e as Error).message}`;
      await this.again();
    } finally {
      f.switching = null;
    }
  }

  // save saves p's edits on the revision they were begun on, or, with mine (the form said that its settings changed and
  // offered Save mine), on the one the page shows. It is the first setting, in the form's order, that the save refused
  // ("" for none).
  async save(p: PluginRow, mine = false): Promise<string> {
    const f = this.form(p.name);
    const sent = editsOf(p.settings, f.edits);
    if (f.saving || !Object.keys(sent).length) return "";
    f.saving = true;
    f.errors = {};
    f.result = null;
    try {
      const a = await this.write(() => this.api.pluginsSave({ name: p.name, base: mine ? p.rev : f.base, ...saveOf(p.settings, sent) }));
      f.edits = {}; // the form was locked while the save ran: all of them were sent
      f.base = rowOf(a, p.name)?.rev ?? "";
      f.result = { kind: "saved", text: savedText(p, clockText(this.now())) };
      f.round++;
      return "";
    } catch (e) {
      return await this.refused(p, f, e);
    } finally {
      f.saving = false;
    }
  }

  private async refused(p: PluginRow, f: PluginForm, e: unknown): Promise<string> {
    const err = e instanceof ApiError ? e : null;
    if (err?.status === 409) { // the form then says that its file changed
      if (readable(err.body)) this.show(err.body);
      else await this.again();
      return "";
    }
    if (f.result) return ""; // the edits were dropped while the save ran
    if (refusedFor(e)) {
      const errors = (err?.body as { errors?: Record<string, string> } | null)?.errors;
      f.errors = errors ?? {};
      f.result = { kind: "refused", text: errors ? err!.message : `Nothing was saved: ${err!.message}` };
      return p.settings.find((s) => own(f.errors, s.key))?.key ?? "";
    }
    const read = await this.again();
    if (f.result) return "";
    const row = read ? rowOf(this.live.data, p.name) : undefined;
    if (!row?.rev) { // no rev: its manifest or its settings file does not load
      f.result = { kind: "maybe", text: `Maybe not saved: ${(e as Error).message}. The file could not be read again.` };
      return "";
    }
    // what the file holds now is saved; a secret cannot be told. The base stays: what moved the revision may be another's
    let left: Edits = {};
    for (const s of row.settings) if (Object.hasOwn(f.edits, s.key)) left = withEdit(left, s, f.edits[s.key]);
    f.edits = left;
    f.result = Object.keys(left).length
      ? { kind: "maybe", text: `Maybe not saved: ${(e as Error).message}. The other fields show the file as it is now.` }
      : { kind: "saved", text: savedText(p, clockText(this.now())) };
    return "";
  }
}

const readable = (a: unknown): a is PluginsAnswer => Array.isArray((a as PluginsAnswer | null)?.plugins);

const rowOf = (a: PluginsAnswer | null, name: string) => a?.plugins.find((p) => p.name === name);

// refusedFor is whether e is obor web's refusal, so that nothing was written.
const refusedFor = (e: unknown) => e instanceof ApiError && e.status >= 400 && e.status < 500;
