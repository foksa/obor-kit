// A fake `obor` for the tests: `bun fake-obor.ts <args>`. Reads FAKE_OBOR_DIR:
//   projects.txt          printed by `obor projects`
//   feeds/<dir name>.jsonl the feed of the project whose directory (cwd) has that name, one record per line
//   calls.log             appended: one JSON line {args, cwd} per call
// `events --json --after N` prints the records after N and exits (as the real one does without --follow); with
// --follow it keeps printing records appended to the file, until killed, unless FAKE_OBOR_ONESHOT is set: then it
// exits after the first pass (a child that dies).
import { appendFileSync, existsSync, readFileSync } from "node:fs";
import { basename, join } from "node:path";

const dir = process.env.FAKE_OBOR_DIR!;
const args = process.argv.slice(2);
appendFileSync(join(dir, "calls.log"), JSON.stringify({ args, cwd: process.cwd() }) + "\n");

if (args[0] === "projects") {
  process.stdout.write(readFileSync(join(dir, "projects.txt"), "utf8"));
  process.exit(0);
}
if (args[0] !== "events") {
  console.error(`fake obor: unknown verb ${args[0]}`);
  process.exit(2);
}

const follow = args.includes("--follow");
let last = Number(args[args.indexOf("--after") + 1]);
const file = join(dir, "feeds", `${basename(process.cwd())}.jsonl`);
for (;;) {
  const text = existsSync(file) ? readFileSync(file, "utf8") : "";
  for (const line of text.split("\n")) {
    if (line === "") continue;
    const seq = JSON.parse(line).seq;
    if (seq > last) {
      process.stdout.write(line + "\n");
      last = seq;
    }
  }
  if (!follow || process.env.FAKE_OBOR_ONESHOT) process.exit(0);
  await Bun.sleep(15);
}
