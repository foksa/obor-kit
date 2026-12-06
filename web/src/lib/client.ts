// api is the page's client: obor web on the page's own origin, no token, every response checked for a newer build, and
// every request ended when the page is left. A page holds its streams open; on pagehide (a reload, a close, a
// navigation away) they end at once, so the next page never waits for the old one's connections to obor web (a
// browser keeps six per host). A page the back/forward cache brings back starts a new lifetime: its streams, opened
// again after their retry, live on.
import { createClient } from "../client/api";
import { followBuild } from "./build.svelte";

let life = new AbortController();
if (typeof window !== "undefined") {
  window.addEventListener("pagehide", () => life.abort());
  window.addEventListener("pageshow", () => {
    if (life.signal.aborted) life = new AbortController();
  });
}

export const api = createClient({ onResponse: followBuild, page: () => life.signal });
