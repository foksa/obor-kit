// A fake `obor` for the tests: `bun fake-obor.ts <args>`. Reads FAKE_OBOR_DIR:
//   feeds/<project>.jsonl  one project's feed, one record per line (without `project`; printed with it added)
//   calls.log              appended: one JSON line {args, cwd} per call
//   FAKE_OBOR_GATE=1:        wait until the gate file appears in the dir (at most 10 s) before printing, so a
//                            test can abort while the child is catching up
//   FAKE_OBOR_FAIL=a,b:      those projects print nothing (no records, no caught_up line), as a failing feed
// `events --all --json --after end` starts every project at its end; `--after <name>=<seq>,…` starts a named
// project after its seq and an unnamed one at its end. Each project prints its joined line at its starting
// cursor, then its records after that cursor up to the end read at its join, then its caught_up line at the
// last seq printed (its starting cursor when none was). Without --follow it then exits; with --follow it
// keeps printing records appended to the files (a feed file that appears mid-follow joins at its end, with
// its joined and caught_up lines at that end; one that vanishes prints its left line at its last printed
// seq and stops, and one that reappears resumes after its last printed record with a new joined line, its
// replayed records and a new caught_up line), until killed, unless FAKE_OBOR_ONESHOT is set: then it exits
// after the first pass.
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
const readFeed = (name: string) => {
  try {
    return readFileSync(feedFile(name), "utf8");
  } catch {
    return ""; // a feed file that vanishes mid-read reads as gone: the project has left
  }
};
const records = (name: string) =>
  readFeed(name)
    .split("\n")
    .filter((l) => l !== "")
    .map((line) => ({ seq: JSON.parse(line).seq as number, line }));
const endSeq = (name: string) => records(name).reduce((m, r) => Math.max(m, r.seq), 0);

// last holds each present project's cursor in this invocation (a named project starts after its seq, any
// other at its end); printed holds each project's last record seq printed, across its departures, where a
// rejoin resumes. active is the projects joined and still present.
const last = new Map<string, number>();
const printed = new Map<string, number>();
const active = new Set<string>();
const printRecords = (name: string, upto?: number) => {
  for (const r of records(name)) {
    if (r.seq > last.get(name)! && (upto === undefined || r.seq <= upto)) {
      const rec = JSON.parse(r.line);
      rec.project ??= name;
      process.stdout.write(JSON.stringify(rec) + "\n");
      last.set(name, r.seq);
      printed.set(name, r.seq);
    }
  }
};
const printStep = (name: string, step: string) =>
  process.stdout.write(JSON.stringify({ project: name, kind: "feed", step, seq: last.get(name)! }) + "\n");

for (const name of feedNames()) {
  if (failing.has(name)) continue;
  last.set(name, cursors.get(name) ?? endSeq(name));
  printStep(name, "joined");
  printRecords(name, endSeq(name)); // the backlog up to the end read at this join
  printStep(name, "caught_up");
  active.add(name);
}
if (!follow || process.env.FAKE_OBOR_ONESHOT) process.exit(0);

for (;;) {
  const names = feedNames();
  for (const name of [...active]) {
    if (!names.includes(name)) {
      printStep(name, "left"); // no record of it follows until its next joined
      active.delete(name);
    }
  }
  for (const name of names) {
    if (failing.has(name)) continue;
    if (!active.has(name)) {
      const resume = printed.get(name);
      last.set(name, resume ?? endSeq(name)); // a reappearing feed resumes after its last printed record; a new one joins at its end
      printStep(name, "joined");
      if (resume !== undefined) printRecords(name, endSeq(name));
      printStep(name, "caught_up");
      active.add(name);
      continue;
    }
    printRecords(name);
  }
  await Bun.sleep(15);
}
