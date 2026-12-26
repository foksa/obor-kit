// What agents show the owner (`obor show`): a page's words on the list and in its header, how a text starts, which
// heading of a markdown file is its title, and an HTML file as the sandboxed frame loads it.
import { headings } from "./md";
import type { Shown } from "../client/types";

// news is the word on a page the owner has not opened as it is now: "new" when never opened, "updated" when shown
// again since, "" when seen.
export function news(s: Pick<Shown, "rev" | "seen_rev">): "" | "new" | "updated" {
  if (s.seen_rev >= s.rev) return "";
  return s.seen_rev === 0 ? "new" : "updated";
}

const fileOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);

// startsWrapped is whether a text file starts with its long lines wrapped: prose and logs (.txt, .log, no extension; a
// dotfile's leading dot starts no extension), not code.
export function startsWrapped(path: string): boolean {
  const ext = /[^.]\.([^.]*)$/.exec(fileOf(path));
  return !ext || /^(txt|log)$/i.test(ext[1]);
}

// kindWord is a page's kind as its header says it.
export function kindWord(s: Pick<Shown, "kind" | "path" | "images">): string {
  if (s.kind === "images") return `${s.images?.length ?? 0} images`;
  if (s.kind === "html") return "HTML page";
  if (s.kind === "text") return startsWrapped(s.path) ? "text" : "code";
  return s.kind;
}

// imageLetter names image i (from 0) of a page of several: A, B, C … (a page takes at most 12).
export const imageLetter = (i: number): string => String.fromCharCode(65 + i);

// imageNames are the names of a page's several images: the file's own, with its folder too when another has the same, and
// as many folders as tell two such files apart.
export function imageNames(paths: string[]): string[] {
  const tail = (path: string, n: number) => path.split("/").slice(-n).join("/");
  return paths.map((path, i) => {
    const same = paths.filter((other, j) => j !== i && fileOf(other) === fileOf(path));
    let n = same.length ? 2 : 1;
    while (same.some((other) => other !== path && tail(other, n) === tail(path, n))) n++;
    return tail(path, n);
  });
}

// sizeText is a size in bytes as a person says it: 812 B, 18 KB, 1.4 MB.
export function sizeText(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const kb = Math.round(bytes / 1024);
  return kb < 1024 ? `${kb} KB` : `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

// lineCount is a text's lines, the last one's newline starting no other.
export const lineCount = (text: string): number => (text ? text.replace(/\n$/, "").split("\n").length : 0);

// pick is the ticked ids after a click on id's checkbox gave it the state on: id alone, or with from (Shift: the row
// clicked before) every row of order between the two. A from that has left the list counts for nothing.
export function pick(ticked: ReadonlySet<string>, order: string[], id: string, on: boolean, from = ""): Set<string> {
  const to = order.indexOf(id);
  const at = order.indexOf(from);
  const rows = at < 0 ? [id] : order.slice(Math.min(at, to), Math.max(at, to) + 1);
  const next = new Set(ticked);
  for (const row of rows) on ? next.add(row) : next.delete(row);
  return next;
}

// deleteWords is what deleting pages does, as its question says it: obor's copies go, and of the agents' files those that
// are temporary; how many stay is the pages' own count.
export function deleteWords(pages: Pick<Shown, "images" | "stays">[]): string {
  const files = pages.reduce((sum, p) => sum + (p.images?.length ?? 1), 0);
  const stay = pages.reduce((sum, p) => sum + p.stays, 0);
  const theirs = `the ${pages.length === 1 ? "agent's" : "agents'"} ${files === 1 ? "file" : "files"}`;
  return `obor deletes ${files === 1 ? "its copy" : "its copies"}${stay < files ? ` and ${theirs}` : ""}. ` +
    (stay ? `${stay} ${stay === 1 ? "file" : "files"} in a project or outside the temp folders ${stay === 1 ? "stays" : "stay"}. ` : "") +
    "This cannot be undone.";
}

// repoPath is a shown file's path in its checkout: under root (the project's main checkout) or under one of its lanes
// (<root>-wt/<lane>/); a file outside both keeps its whole path.
export function repoPath(path: string, root: string): string {
  if (!root) return path;
  if (path.startsWith(root + "/")) return path.slice(root.length + 1);
  const lane = path.startsWith(root + "-wt/") ? path.slice(root.length + 4) : "";
  const cut = lane.indexOf("/");
  return cut > 0 ? lane.slice(cut + 1) : path;
}

// titleHeading is the id of the heading that a markdown page's title came from ("": it has none, or --title named the
// page): its first level-1 heading, when its words, cleaned as the store cleans a title (control characters out, at most
// 200 characters), are the title.
export function titleHeading(text: string, title: string): string {
  const h = headings(text).find((x) => x.level === 1);
  if (!h) return "";
  const cleaned = [...h.text.replace(/\p{Cc}/gu, "").trim()].slice(0, 200).join("").trim();
  return cleaned === title ? h.id : "";
}

// FRAME_POLICY is what a shown HTML page may load: what it carries itself, nothing from an address.
export const FRAME_POLICY = "default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval'; webrtc 'block'; " +
  "style-src 'unsafe-inline'; img-src data: blob:; font-src data:; media-src data: blob:";

// framed is an HTML file as the frame's srcdoc: the policy's <meta> stands before everything the file has, its doctype
// too, so no markup of the file comes before the policy or takes it in (a comment, an open tag). A srcdoc page has no
// quirks mode, so a late doctype changes nothing.
export const framed = (html: string): string => `<meta http-equiv="Content-Security-Policy" content="${FRAME_POLICY}">${html}`;
