// What the mod reads from obor: `obor events --all --json` (a record per line, each carrying its `project`).
export type Obor = { cmd: string[]; env?: Record<string, string> }; // argv of the obor binary; tests inject a fake

export type Rec = {
  seq: number;
  ts?: string;
  project?: string;
  task: string;
  step: string;
  kind: string;
  data?: Record<string, unknown> | string;
};

export function parseRecord(line: string): Rec | null {
  try {
    const r = JSON.parse(line);
    if (r && typeof r.seq === "number" && typeof r.step === "string") return { task: "", kind: "", ...r };
  } catch {}
  return null;
}

const spawnEnv = (obor: Obor) => ({ ...process.env, ...obor.env });

export async function* lines(stream: ReadableStream<Uint8Array>): AsyncGenerator<string> {
  const dec = new TextDecoder();
  let buf = "";
  for await (const chunk of stream) {
    buf += dec.decode(chunk, { stream: true });
    let i: number;
    while ((i = buf.indexOf("\n")) >= 0) {
      const line = buf.slice(0, i);
      buf = buf.slice(i + 1);
      if (line !== "") yield line;
    }
  }
  if (buf !== "") yield buf;
}

export type Feed = { lines: AsyncGenerator<string>; exited: Promise<number>; kill: () => void };

// spawnEvents runs `obor events [--follow] --all --json --after <after>` for every project; `after` is `end` or
// a `<name>=<seq>,…` cursor (see State.cursorArg).
export function spawnEvents(obor: Obor, after: string, follow: boolean): Feed {
  const args = [...obor.cmd, "events", ...(follow ? ["--follow"] : []), "--all", "--json", "--after", after];
  const p = Bun.spawn(args, { stdout: "pipe", stderr: "inherit", env: spawnEnv(obor) });
  return { lines: lines(p.stdout), exited: p.exited, kill: () => p.kill() };
}
