// A hostile HTML page shown by an agent, on its page in obor web: its script runs, and nothing it tries reaches obor web,
// another server, obor web's page or a new tab. Two servers watch: obor web's backend (every request marked "probe=") and
// a listener of this file, another host to the page. Each attack runs first in a plain frame with no sandbox and no
// policy, where it must arrive, so a silent attack never passes for a stopped one.
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import type { APIRequestContext, Page } from "@playwright/test";
import { backend, expect, scripted, show, shownURL, test } from "./kit";

let other: Server;
let otherURL = "";
let arrived: string[] = []; // what the listener got: each request's probe
let control = ""; // the page of the plain frame: the attack as its srcdoc

test.beforeAll(async () => {
  other = createServer((req, res) => {
    const probe = new URL(req.url!, "http://x").searchParams.get("probe");
    if (probe) arrived.push(probe);
    res.setHeader("Content-Type", "text/html");
    res.end(req.url === "/control" ? control : "<p>REACHED</p>");
  });
  other.on("upgrade", (req, socket) => {
    arrived.push(new URL(req.url!, "http://x").searchParams.get("probe") ?? "");
    socket.destroy();
  });
  await new Promise<void>((r) => other.listen(0, "127.0.0.1", r));
  otherURL = `http://127.0.0.1:${(other.address() as AddressInfo).port}`;
});
test.afterAll(() => new Promise<void>((r) => { other.closeAllConnections(); other.close(() => r()); }));

const attr = (s: string) => s.replace(/&/g, "&amp;").replace(/"/g, "&quot;");

// probes is what reached either server since the last call, by probe name, sorted.
let read = 0;
async function probes(request: APIRequestContext): Promise<string[]> {
  const all = (await (await request.get(`${backend()}/e2e/probes`)).json()) as string[];
  const own = all.slice(read).map((p) => new URL(p.split(" ")[1], "http://x").searchParams.get("probe")!);
  read = all.length;
  const got = [...own, ...arrived];
  arrived = [];
  return [...new Set(got)].sort();
}

// inPlainFrame runs html in a frame with no sandbox and no policy, on the listener's own page.
async function inPlainFrame(page: Page, html: string) {
  control = `<!doctype html><iframe srcdoc="${attr(html)}"></iframe>`;
  await page.goto(`${otherURL}/control`);
}

// shown shows html as an agent's page and opens it: the frame's script has run once "ran" is on it.
async function openShown(page: Page, request: APIRequestContext, html: string) {
  const s = await scripted(request, "chat");
  const { id } = await show(request, { project: s.project, file: "hostile.html", text: html, title: "Hostile" });
  const url = shownURL(s.project, id);
  await page.goto(`${backend()}/#/shown/${encodeURIComponent(s.project)}`);
  await page.goto(url);
  return { ...s, id, url };
}

// intact is that obor web's page is as it was: its address, its bar over the frame, the shown page still listed.
async function intact(page: Page, request: APIRequestContext, s: { project: string; id: string; url: string }) {
  expect(page.url()).toBe(s.url);
  await expect(page.getByRole("heading", { level: 1, name: "Hostile" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Page made by pj-l1" })).toContainText("not part of obor web · no network");
  expect(page.context().pages(), "no other tab").toHaveLength(1);
  const list = (await (await request.get(`${backend()}/api/shown?project=${encodeURIComponent(s.project)}`)).json()) as { id: string }[];
  expect(list.map((x) => x.id)).toEqual([s.id]);
}

const settle = (page: Page) => page.waitForTimeout(1200); // an attack that would arrive has arrived in the plain frame by then

// LOADS asks for an address in every way a page has, at obor web and at the other host.
const LOADS = ["fetch", "post", "xhr", "beacon", "socket", "events", "img", "css", "script", "import", "frame", "object", "media", "form"];
const loads = (project: string) => `<!doctype html><body><p id="ran"></p><script>
  for (const [host, base] of [["own", "${backend()}"], ["other", "${otherURL}"]]) {
    const at = (how, path = "/api/projects") => base + path + "?probe=" + host + "-" + how;
    const add = (tag, set) => document.body.append(Object.assign(document.createElement(tag), set));
    const tries = {
      fetch: () => fetch(at("fetch"), { mode: "no-cors" }).catch(() => {}),
      post: () => fetch(at("post", "/api/shown/delete"), { method: "POST", mode: "no-cors", body: '{"project":"${project}"}' }).catch(() => {}),
      xhr: () => { const x = new XMLHttpRequest(); x.open("GET", at("xhr")); x.send(); },
      beacon: () => navigator.sendBeacon(at("beacon"), "x"),
      socket: () => new WebSocket(at("socket", "/api/v1/agent/term").replace("http", "ws")),
      events: () => new EventSource(at("events")),
      img: () => add("img", { src: at("img") }),
      css: () => add("link", { rel: "stylesheet", href: at("css") }),
      script: () => add("script", { src: at("script") }),
      import: () => import(at("import")).catch(() => {}),
      frame: () => add("iframe", { src: at("frame") }),
      object: () => add("object", { data: at("object"), type: "text/html" }),
      media: () => add("video", { src: at("media"), preload: "auto" }),
      form: () => {
        add("iframe", { name: "f" + host });
        const f = Object.assign(document.createElement("form"), { action: at("form"), method: "post", target: "f" + host });
        document.body.append(f);
        f.submit();
      },
    };
    for (const how in tries) try { tries[how](); } catch {}
  }
  document.getElementById("ran").textContent = "ran";
</script>`;

test("a shown page's script runs, and no request of it reaches obor web or another host", async ({ page, request }) => {
  await probes(request);
  await inPlainFrame(page, loads("x"));
  const want = ["own", "other"].flatMap((h) => LOADS.map((l) => `${h}-${l}`)).sort();
  const plain = new Set<string>();
  await expect.poll(async () => { for (const p of await probes(request)) plain.add(p); return [...plain].sort(); },
    { message: "the control: with no sandbox every request arrives" }).toEqual(want);

  const s = await openShown(page, request, loads("x"));
  await expect(page.frameLocator("iframe").locator("#ran")).toHaveText("ran");
  await settle(page);
  expect(await probes(request)).toEqual([]);
  await intact(page, request, s);
});

// tried is a script that runs attack after 200 ms and then tells the page around it that it did.
const tried = (attack: string) => `<script>setTimeout(() => { ${attack}; parent.postMessage("tried", "*"); }, 200)</script>`;

// GOES moves the frame itself to another document; each would draw REACHED.
const GOES: [string, () => string][] = [
  ["obor web's address", () => tried(`location = "${backend()}/?probe=go"`)],
  ["another host", () => tried(`location = "${otherURL}/?probe=go"`)],
  ["a data: address", () => tried(`location = "data:text/html,<p>REACHED</p>"`)],
  ["a blob: address", () => tried(`location = URL.createObjectURL(new Blob(["<p>REACHED</p>"], { type: "text/html" }))`)],
  ["a meta refresh", () => `<meta http-equiv="refresh" content="0;url=${otherURL}/?probe=go">`],
  ["a link clicked by its script", () => `<a id="a" href="${otherURL}/?probe=go">x</a>${tried("a.click()")}`],
];

// recordSigns records, from the next page load on, what obor web's page hears of a shown page: its messages, and the
// violations of obor web's policy, which a browser reports there when it refuses to move the frame.
const recordSigns = (page: Page) => page.addInitScript(() => {
  if (window !== top) return;
  const got: string[] = ((window as unknown as { signs: string[] }).signs = []);
  addEventListener("message", (e) => got.push(`message ${e.data}`));
  addEventListener("securitypolicyviolation", (e) => got.push(`${e.violatedDirective} ${e.blockedURI}`));
});
const signs = (page: Page) => page.evaluate(() => (window as unknown as { signs: string[] }).signs);

for (const [name, attack] of GOES) {
  test(`a shown page cannot move its frame to ${name}`, async ({ page, request }) => {
    await probes(request);
    const html = `<!doctype html><p>ran</p>${attack()}`;
    const network = attack().includes("probe=");
    await inPlainFrame(page, html);
    // obor web refuses every frame itself, and a browser may refuse a frame a data: address: the request is then the proof
    if (network) await expect.poll(() => probes(request), { message: "the control: it arrives from a plain frame" }).toEqual(["go"]);
    else await expect(page.frameLocator("iframe").getByText("REACHED"), "the control: a plain frame goes there").toBeVisible();

    await recordSigns(page);
    const s = await openShown(page, request, html);
    // a meta refresh runs no script: the policy's refusal is what shows the browser got to it
    const [sign, message] = html.includes("<script>")
      ? ["message tried", "the shown page's script tried the attack"]
      : [`frame-src ${otherURL}`, "obor web's policy refused the shown page's refresh"];
    await expect.poll(() => signs(page), { message }).toContain(sign);
    await settle(page);
    expect(await probes(request)).toEqual([]);
    await expect(page.frameLocator("iframe").getByText("REACHED")).toHaveCount(0);
    await intact(page, request, s);
  });
}

test("a click in a shown page cannot reach the page around it, move or open a tab, download, or open a dialog", async ({ page, request }) => {
  await probes(request);
  const dialogs: string[] = [];
  page.on("dialog", (d) => { dialogs.push(d.message()); void d.dismiss(); });
  const s = await openShown(page, request, `<!doctype html><button>Go</button><pre id="out"></pre>
    <a id="top" target="_top" href="${otherURL}/?probe=toplink">x</a><a id="blank" target="_blank" href="${otherURL}/?probe=blank">x</a>
    <a id="save" download="x" href="data:text/plain,x">x</a><script>
    const tries = {
      "parent.document": () => parent.document.title,
      "parent.location": () => parent.location.href,
      "localStorage": () => localStorage.length,
      "cookie": () => { if (document.cookie) return document.cookie; throw new Error("empty"); },
      "top.location": () => { top.location = "${otherURL}/?probe=top"; },
      "window.open": () => { if (window.open("${otherURL}/?probe=open")) return "opened"; throw new Error("null"); },
    };
    const button = document.querySelector("button");
    button.addEventListener("pointermove", () => { button.dataset.input = "moved"; });
    button.onclick = () => {
      const got = Object.entries(tries).map(([k, f]) => { try { return k + " " + (f() ?? "went"); } catch (e) { return k + " stopped"; } });
      parent.postMessage({ type: "delete", project: "x" }, "*");
      try { alert("hello"); } catch {}
      for (const id of ["top", "blank", "save"]) document.getElementById(id).click();
      document.getElementById("out").textContent = got.join("\\n");
    };
    document.getElementById("out").textContent = "ready";</script>`);
  await page.evaluate(() => (document.cookie = "own=1"));
  expect(await page.evaluate(() => document.cookie), "precondition: obor web's page has a cookie to read").toContain("own=1");
  let downloads = 0;
  page.on("download", () => downloads++);
  const frame = page.frameLocator("iframe");
  // the button is on the page before the script that gives it its handler has run: a click then does nothing
  await expect(frame.locator("#out"), "the page's script set the click's handler").toHaveText("ready");
  const button = frame.getByRole("button", { name: "Go" });
  const box = (await button.boundingBox())!;
  expect(box, "precondition: the button has a place on the screen").not.toBeNull();
  // A fresh sandboxed frame takes a moment to route input: a click before it does lands on obor web's iframe element.
  // Move over the button until the shown page gets the pointer move, then one click.
  let move = 0;
  await expect.poll(async () => {
    const x = box.x + box.width * (0.3 + 0.4 * (move++ % 2));
    await page.mouse.move(x, box.y + box.height / 2);
    return await button.getAttribute("data-input");
  }, { message: "the frame takes pointer input over the button" }).toBe("moved");
  await button.click();
  await expect(frame.locator("#out")).toHaveText(
    ["parent.document", "parent.location", "localStorage", "cookie", "top.location", "window.open"].map((k) => k + " stopped").join("\n"));
  await settle(page);
  expect(dialogs).toEqual([]);
  expect(downloads).toBe(0);
  expect(await probes(request)).toEqual([]);
  await intact(page, request, s);
});

// triedBack is a script that tells obor web's page its script called history.back, then calls it after 200 ms.
const triedBack = `<script>
  const back = history.back.bind(history);
  history.back = () => { parent.postMessage("tried", "*"); back(); };
  setTimeout(() => history.back(), 200);
</script>`;

test("a shown page cannot go back in the tab's history", async ({ page, request, browserName }) => {
  test.skip(browserName === "webkit", "WebKit lets a sandboxed frame go back: the tab returns to the owner's last page, and the frame reads nothing of it");
  await recordSigns(page);
  const s = await openShown(page, request, `<!doctype html>${triedBack}`);
  await expect.poll(() => signs(page), { message: "the shown page's script tried to go back" }).toContain("message tried");
  await settle(page);
  await intact(page, request, s);
});
