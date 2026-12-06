// api is the page's client: obor web on the page's own origin, no token, every response checked for a newer build, and
// every request ended when the page is left. A page holds its streams open; on pagehide (a reload, a close, a
// navigation away) they end at once, so the next page never waits for the old one's connections to obor web (a
// browser keeps six per host). A page the back/forward cache brings back starts a new lifetime: its streams, opened
// again after their retry, live on.
//
// A hidden page lets its streams go too: hidden for HIDDEN_GRACE_MS (a quick tab switch ends nothing), the hold ends
// and with it every stream that carries it (held); visible again, a new hold begins and the streams' own reconnect
// opens them at once. The hold is its own controller, apart from the page's lifetime, and only streams carry it: a
// write finishes whether or not its tab is hidden.
import { createClient } from "../client/api";
import { followBuild } from "./build.svelte";

export const HIDDEN_GRACE_MS = 5000;

let life = new AbortController();
let hold = new AbortController();
let grace: ReturnType<typeof setTimeout> | undefined;
const back = new Set<() => void>();

// settle follows the page's visibility: hidden starts the grace; visible ends it, and a hold that was let go is made
// anew and the streams waiting in held are woken.
function settle() {
  clearTimeout(grace);
  grace = undefined;
  if (document.visibilityState === "hidden") {
    if (!hold.signal.aborted) grace = setTimeout(() => hold.abort(), HIDDEN_GRACE_MS);
    return;
  }
  if (!hold.signal.aborted) return;
  hold = new AbortController();
  for (const wake of [...back]) wake();
}

// held resolves with the current hold's signal once the page's streams may be open: at once while the page is
// visible (or hidden within the grace), else when it is visible again, or when signal aborts.
function held(signal: AbortSignal): Promise<AbortSignal> {
  if (!hold.signal.aborted) return Promise.resolve(hold.signal);
  return new Promise((resolve) => {
    const wake = () => {
      back.delete(wake);
      signal.removeEventListener("abort", wake);
      resolve(hold.signal);
    };
    back.add(wake);
    signal.addEventListener("abort", wake, { once: true });
  });
}

if (typeof window !== "undefined") {
  window.addEventListener("pagehide", () => life.abort());
  window.addEventListener("pageshow", () => {
    if (life.signal.aborted) life = new AbortController();
    settle();
  });
  document.addEventListener("visibilitychange", settle);
}

export const api = createClient({ onResponse: followBuild, page: () => life.signal, held });
