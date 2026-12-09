// A fake `obor` for the tests: `bun fake-obor.ts <args>`. Reads FAKE_OBOR_DIR:
//   feeds/<project>.jsonl  one project's feed, one record per line (without `project`; printed with it added)
//   calls.log              appended: one JSON line {args, cwd} per call
//   FAKE_OBOR_GATE_CATCHUP_FROM=n: the n-th and later catch-up calls (`events` without --follow) wait until
//                         gate-catchup appears in the dir (at most 10 s), so a test can abort while one is in flight
// `events --all --json --after end` starts every project at its end; `--after <name>=<seq>,…` starts a named
// project after its seq and an unnamed one at its end. Without --follow it prints the records after the cursor
// and exits; with --follow it keeps printing records appended to the files (a feed file that appears mid-follow
// joins at its end), until killed, unless FAKE_OBOR_ONESHOT is set: then it exits after the first pass.
import { appendFileSync, existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

const dir = process.env.FAKE_OBOR_DIR!;
const args = process.argv.slice(2);
appendFileSync(join(dir, "calls.log"), JSON.stringify({ args, cwd: process.cwd() }) + "\n");

// Waits for the gate file when this catch-up call is at or past the gated call number (the log line above counts it).
async function gate(from: number): Promise<void> {
  if (!from) return;
  const logged = readFileSync(join(dir, "calls.log"), "utf8").trim().split("\n");
  const isCatchUp = (l: string) => {
    const a: string[] = JSON.parse(l).args;
    return a[0] === "events" && !a.includes("--follow");
  };
  if (logged.filter(isCatchUp).length < from) return;
  const file = join(dir, "gate-catchup");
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
if (!follow) await gate(Number(process.env.FAKE_OBOR_GATE_CATCHUP_FROM ?? 0));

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

// last holds each project's cursor: a named project starts after its seq, any other at its end.
const last = new Map<string, number>();
for (const name of feedNames()) last.set(name, cursors.get(name) ?? endSeq(name));

for (;;) {
  for (const name of feedNames()) {
    if (!last.has(name)) last.set(name, endSeq(name)); // a feed appearing mid-follow joins at its end
    for (const r of records(name)) {
      if (r.seq > last.get(name)!) {
        const rec = JSON.parse(r.line);
        rec.project ??= name;
        process.stdout.write(JSON.stringify(rec) + "\n");
        last.set(name, r.seq);
      }
    }
  }
  if (!follow || process.env.FAKE_OBOR_ONESHOT) process.exit(0);
  await Bun.sleep(15);
}
