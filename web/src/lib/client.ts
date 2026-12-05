// api is the page's client: obor web on the page's own origin, no token, every response checked for a newer build.
import { createClient } from "../client/api";
import { followBuild } from "./build.svelte";

export const api = createClient({ onResponse: followBuild });
