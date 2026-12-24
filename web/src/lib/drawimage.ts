// drawImage loads a shown image aside, so what is on the page stays until the new one is there: drawn gets its own size.
// One that does not draw is asked for once more by its head: obor web has it, so the browser cannot draw it (failed with
// ""), or the read failed (failed with its error) and it is tried again. n is the image's number on a page of several. The
// returned call ends it.
import { api } from "./client";

const RETRY_MS = 5000;

export function drawImage(
  at: { project: string; id: string; rev: number; n?: number },
  on: { drawn: (src: string, width: number, height: number) => void; failed: (error: string) => void },
): () => void {
  const src = api.shownImage(at.project, at.id, at.rev, at.n);
  const ctl = new AbortController();
  let timer: ReturnType<typeof setTimeout> | undefined;
  const load = () => {
    const next = new Image();
    next.onload = () => {
      if (!ctl.signal.aborted) on.drawn(src, next.naturalWidth, next.naturalHeight);
    };
    next.onerror = async () => {
      if (ctl.signal.aborted) return;
      let error = "";
      try { await api.shownImageThere(at.project, at.id, at.rev, at.n, ctl.signal); } catch (e) { error = (e as Error).message; }
      if (ctl.signal.aborted) return;
      on.failed(error);
      if (error) timer = setTimeout(load, RETRY_MS);
    };
    next.src = src;
  };
  load();
  return () => { ctl.abort(); clearTimeout(timer); };
}
