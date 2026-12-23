// A printed link to obor web itself. An agent prints obor web's address as the machine it runs on sees it (a loopback
// name); on a phone, or through Tailscale, the browser is at another address. ownLink is what such a link points to, so
// the page opens it at the address the browser is using.
import { parseRoute } from "./route";

const loopback = new Set(["127.0.0.1", "localhost", "[::1]"]);
const defaultPort = "6267"; // obor web's (internal/web's DefaultListen)

// portOf is a URL's port, its scheme's own when the URL names none.
const portOf = (u: { protocol: string; port: string }) => u.port || (u.protocol === "https:" ? "443" : "80");

// ownLink is the hash of a printed URL that is obor web's own, else null: a loopback host, the port the browser is
// using (loc) or obor web's default, and a hash that is one of its pages. An agent's dev server is on another port.
// parseRoute answers the fleet for a hash it does not know, so the fleet is own only as "#/".
export function ownLink(url: string, loc: { protocol: string; port: string }): string | null {
  if (!URL.canParse(url)) return null;
  const u = new URL(url);
  const port = portOf(u);
  if (!loopback.has(u.hostname) || (port !== portOf(loc) && port !== defaultPort)) return null;
  return u.hash === "#/" || parseRoute(u.hash).kind !== "" ? u.hash : null;
}
