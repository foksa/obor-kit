// A fake `obor` for the tests: `bun fake-obor.ts <args>`. Reads FAKE_OBOR_DIR:
//   feeds/<project>.jsonl  one project's feed, one record per line (without `project`; printed with it added)
//   calls.log              appended: one JSON line {args, cwd} per call
//   FAKE_OBOR_GATE=1:        wait until the gate file appears in the dir (at most 10 s) before printing, so a
//                            test can abort while the child is catching up
//   FAKE_OBOR_FAIL=a,b:      those projects print nothing (no records, no caught_up line), as a failing feed
// `events --all --json --after end` starts every project at its end; `--after <name>=<seq>,…` starts a named
// project after its seq and an unnamed one at its end. Each project's records after its cursor up to the end
// read at its join are printed, then its caught_up line at the last seq printed (its starting cursor when
// none was). Without --follow it then exits; with --follow it keeps printing records appended to the files
// (a feed file that appears mid-follow joins at its end, with its caught_up line at that end), until killed,
// unless FAKE_OBOR_ONESHOT is set: then it exits after the first pass.
import { appendFileSync, existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

const dir = process.env.FAKE_OBOR_DIR!;
const args = process.argv.slice(2);
appendFileSync(join(dir, "calls.log"), JSON.stringify({ args, cwd: process.cwd() }) + "\n");

async function gate(): Promise<void> {
  if (!process.env.FAKE_OBOR_GATE) return;
  const file = join(dir, "gate");
  const deadline = Date.now() + 10_000;
  while (!existsSync(file) && Date.now() < deadline) await Bun.sleep(10);
}

if (args[0] !== "events") {
  console.error(`fake obor: unknown verb ${args[0]}`);
  process.exit(2);
}
if (!args.includes("--all")) {
  console.error("fake obor: events without --all");
  process.exit(2);
}

const follow = args.includes("--follow");
await gate();

const after = args.includes("--after") ? args[args.indexOf("--after") + 1] : "end";
const cursors = new Map<string, number>();
if (after !== "end") {
  for (const part of after.split(",")) {
    const eq = part.indexOf("=");
    const seq = Number(part.slice(eq + 1));
    if (eq <= 0 || !Number.isFinite(seq)) {
      console.error(`fake obor: bad --after ${after}`);
      process.exit(2);
    }
    cursors.set(part.slice(0, eq), seq);
  }
}

const failing = new Set((process.env.FAKE_OBOR_FAIL ?? "").split(",").filter(Boolean));
const feedFile = (name: string) => join(dir, "feeds", `${name}.jsonl`);
const feedNames = () =>
  existsSync(join(dir, "feeds"))
    ? readdirSync(join(dir, "feeds"))
        .filter((f) => f.endsWith(".jsonl"))
        .map((f) => f.slice(0, -".jsonl".length))
        .sort()
    : [];
const records = (name: string) =>
  (existsSync(feedFile(name)) ? readFileSync(feedFile(name), "utf8") : "")
    .split("\n")
    .filter((l) => l !== "")
    .map((line) => ({ seq: JSON.parse(line).seq as number, line }));
const endSeq = (name: string) => records(name).reduce((m, r) => Math.max(m, r.seq), 0);

// last holds each project's cursor in this invocation: a named project starts after its seq, any other at its end.
const last = new Map<string, number>();
const joined = new Set<string>();
const printRecords = (name: string, upto?: number) => {
  for (const r of records(name)) {
    if (r.seq > last.get(name)! && (upto === undefined || r.seq <= upto)) {
      const rec = JSON.parse(r.line);
      rec.project ??= name;
      process.stdout.write(JSON.stringify(rec) + "\n");
      last.set(name, r.seq);
    }
  }
};
const printCaughtUp = (name: string) =>
  process.stdout.write(JSON.stringify({ project: name, kind: "feed", step: "caught_up", seq: last.get(name)! }) + "\n");

for (const name of feedNames()) {
  if (failing.has(name)) continue;
  last.set(name, cursors.get(name) ?? endSeq(name));
  printRecords(name, endSeq(name)); // the backlog up to the end read at this join
  printCaughtUp(name);
  joined.add(name);
}
if (!follow || process.env.FAKE_OBOR_ONESHOT) process.exit(0);

for (;;) {
  for (const name of feedNames()) {
    if (failing.has(name)) continue;
    if (!joined.has(name)) {
      last.set(name, endSeq(name)); // a feed appearing mid-follow joins at its end
      printCaughtUp(name);
      joined.add(name);
      continue;
    }
    printRecords(name);
  }
  await Bun.sleep(15);
}
