// What the mod reads from obor: `obor projects` and `obor events --follow --json --after <seq>` (a record per line).
export type Obor = { cmd: string[]; env?: Record<string, string> }; // argv of the obor binary; tests inject a fake

export type Project = { name: string; path: string; serve: string };

export type Rec = {
  seq: number;
  ts?: string;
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

// `obor projects` prints `<name> <path> serve <up|down>` per line; a path may hold spaces, so read from both ends.
export function parseProjects(text: string): Project[] {
  const out: Project[] = [];
  for (const line of text.split("\n")) {
    const m = /^(\S+)\s+(.+?)\s+serve\s+(\S+)\s*$/.exec(line);
    if (m) out.push({ name: m[1], path: m[2], serve: m[3] });
  }
  return out;
}

export async function listProjects(obor: Obor): Promise<Project[]> {
  const p = Bun.spawn([...obor.cmd, "projects"], { stdout: "pipe", stderr: "inherit", env: spawnEnv(obor) });
  const [text, code] = await Promise.all([new Response(p.stdout).text(), p.exited]);
  if (code !== 0) throw new Error(`obor projects exited ${code}`);
  return parseProjects(text);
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

// feedEnd is the seq of the project's last record. obor has no verb for it, so it reads the whole log (the store is
// ~25 MB and 0.4 s in the biggest project) and keeps the last seq, parsing nothing else.
export async function feedEnd(obor: Obor, cwd: string): Promise<number> {
  const p = Bun.spawn([...obor.cmd, "events", "--json", "--after", "0"], {
    cwd,
    stdout: "pipe",
    stderr: "inherit",
    env: spawnEnv(obor),
  });
  let end = 0;
  for await (const line of lines(p.stdout)) {
    const m = /^\{"seq":(\d+)/.exec(line);
    if (m) end = Number(m[1]);
  }
  const code = await p.exited;
  if (code !== 0) throw new Error(`obor events exited ${code} in ${cwd}`);
  return end;
}

export type Feed = { lines: AsyncGenerator<string>; exited: Promise<number>; kill: () => void };

// spawnFeed follows the project's feed from the cursor; cwd picks the project (obor reads it from the directory).
export function spawnFeed(obor: Obor, cwd: string, after: number): Feed {
  const p = Bun.spawn([...obor.cmd, "events", "--follow", "--json", "--after", String(after)], {
    cwd,
    stdout: "pipe",
    stderr: "inherit",
    env: spawnEnv(obor),
  });
  return { lines: lines(p.stdout), exited: p.exited, kill: () => p.kill() };
}
