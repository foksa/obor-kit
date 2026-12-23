import { describe, expect, test } from "vitest";
import { ownLink } from "./ownlink";

describe("ownLink", () => {
  const mac = { protocol: "http:", port: "8787" }; // obor web on a port of its own
  const tailscale = { protocol: "https:", port: "" }; // https://mac.tailnet-abc.ts.net
  const page = "#/t/pj/T-1";

  test.each([
    ["127.0.0.1", `http://127.0.0.1:6267/${page}`, mac, page],
    ["localhost", `http://localhost:6267/${page}`, mac, page],
    ["[::1]", `http://[::1]:6267/${page}`, mac, page],
    ["the port the browser is using", `http://127.0.0.1:8787/${page}`, mac, page],
    ["another port", `http://127.0.0.1:5173/${page}`, mac, null],
    ["no port, the browser on one", `http://127.0.0.1/${page}`, mac, null],
    ["another host", `http://example.com:6267/${page}`, mac, null],
    ["a loopback name as the user of another host", `http://127.0.0.1:6267@example.com/${page}`, mac, null],
    ["the default port, the browser on https behind Tailscale", `http://127.0.0.1:6267/${page}`, tailscale, page],
    ["http's port, the browser on https's", `http://127.0.0.1/${page}`, tailscale, null],
    ["https's port, the browser on it", `https://localhost/${page}`, tailscale, page],
    ["the Tailscale address itself", `https://mac.tailnet-abc.ts.net/${page}`, tailscale, null],
    ["no hash", "http://127.0.0.1:6267/", mac, null],
    ["an empty hash", "http://127.0.0.1:6267/#", mac, null],
    ["an unknown hash", "http://127.0.0.1:6267/#/nope/pj", mac, null],
    ["a page short of its id", "http://127.0.0.1:6267/#/t/pj", mac, null],
    ["the fleet", "http://127.0.0.1:6267/#/", mac, "#/"],
    ["settings", "http://127.0.0.1:6267/#/settings", mac, "#/settings"],
    ["a doc's section", "http://127.0.0.1:6267/#/docs/pj/docs/a%20b.md#why", mac, "#/docs/pj/docs/a%20b.md#why"],
    ["no URL", "http://[", mac, null],
  ])("%s: %s", (_, url, loc, want) => {
    expect(ownLink(url, loc)).toBe(want);
  });
});
