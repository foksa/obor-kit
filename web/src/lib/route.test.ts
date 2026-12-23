import { describe, expect, it } from "vitest";
import { href, pageKey, parseRoute } from "./route";

describe("routes", () => {
  it("parses every page's hash, a job's id keeping its slashes", () => {
    expect(parseRoute("")).toEqual({ kind: "", project: "", id: "", section: "" });
    expect(parseRoute("#/p/axis-alies")).toEqual({ kind: "p", project: "axis-alies", id: "", section: "" });
    expect(parseRoute("#/s/obor-kit")).toEqual({ kind: "s", project: "obor-kit", id: "", section: "" });
    expect(parseRoute("#/t/pj/T-12")).toEqual({ kind: "t", project: "pj", id: "T-12", section: "" });
    expect(parseRoute("#/a/pj/pj-o1")).toEqual({ kind: "a", project: "pj", id: "pj-o1", section: "" });
    expect(parseRoute("#/j/pj/T-12/1/work")).toEqual({ kind: "j", project: "pj", id: "T-12/1/work", section: "" });
    expect(parseRoute("#/j/pj/T-12%2F1%2Fwork")).toEqual({ kind: "j", project: "pj", id: "T-12/1/work", section: "" });
  });
  it("sends an unknown kind, a page with no project or a task with no id to the fleet", () => {
    for (const h of ["#/x/pj", "#/p", "#/t/pj", "#/a/pj/", "#/%E0%A4%A"]) expect(parseRoute(h).kind).toBe("");
  });
  it("parses help, the one page of no project (T-854)", () => {
    for (const h of ["#/h", "#/h/", "#h"]) expect(parseRoute(h)).toEqual({ kind: "h", project: "", id: "", section: "" });
    expect(parseRoute(href.help())).toEqual({ kind: "h", project: "", id: "", section: "" });
    expect(parseRoute(href.help("Other devices")), "at one of README's sections").toEqual({ kind: "h", project: "", id: "", section: "Other devices" });
    expect(parseRoute("#/h/pj/x").kind).toBe("");
  });
  it("parses Settings, a page of no project, and settings/<project> with the project as its id and no route project", () => {
    for (const h of ["#/settings", "#/settings/", "#settings"]) {
      expect(parseRoute(h)).toEqual({ kind: "settings", project: "", id: "", section: "" });
    }
    expect(parseRoute("#/settings/obor-kit")).toEqual({ kind: "settings", project: "", id: "obor-kit", section: "" });
    expect(parseRoute("#/settings/a%20b")).toEqual({ kind: "settings", project: "", id: "a b", section: "" });
    expect(href.settings()).toBe("#/settings");
    expect(href.settings("a b")).toBe("#/settings/a%20b");
    expect(parseRoute(href.settings("a/b"))).toEqual({ kind: "settings", project: "", id: "a/b", section: "" });
    for (const h of ["#/settings/pj/x", "#/settingsx"]) expect(parseRoute(h).kind).toBe("");
  });
  it("parses Settings at a plugin and at its log, and a project named plugin as before", () => {
    expect(parseRoute("#/settings/plugin/desk-light")).toEqual({ kind: "settings", project: "", id: "", section: "", plugin: "desk-light", log: false });
    expect(parseRoute("#/settings/plugin/desk-light/log")).toMatchObject({ kind: "settings", plugin: "desk-light", log: true });
    expect(parseRoute(href.plugin("a b", true))).toMatchObject({ plugin: "a b", log: true });
    expect(parseRoute(href.plugin("x"))).toMatchObject({ plugin: "x", log: false });
    expect(parseRoute("#/settings/plugin")).toEqual({ kind: "settings", project: "", id: "plugin", section: "" });
    for (const h of ["#/settings/plugin/x/y", "#/settings/plugin/x/log/y"]) expect(parseRoute(h).kind).toBe("");
  });
  it("parses a project's tasks page, tasks/<project>, and links to it", () => {
    expect(parseRoute("#/tasks/obor-kit")).toEqual({ kind: "tasks", project: "obor-kit", id: "", section: "" });
    expect(parseRoute("#/tasks/a%20b")).toEqual({ kind: "tasks", project: "a b", id: "", section: "" });
    expect(parseRoute(href.tasks("a b"))).toEqual({ kind: "tasks", project: "a b", id: "", section: "" });
    for (const h of ["#/tasks", "#/tasks/", "#/task/pj"]) expect(parseRoute(h).kind).toBe("");
  });
  it("parses a project's docs page, docs/<project>[/<path>], and links to it with the path's slashes kept", () => {
    expect(parseRoute("#/docs/pj")).toEqual({ kind: "docs", project: "pj", id: "", section: "" });
    expect(parseRoute("#/docs/pj/docs/plan/a.md")).toEqual({ kind: "docs", project: "pj", id: "docs/plan/a.md", section: "" });
    expect(href.docs("a b", "docs/x y.md")).toBe("#/docs/a%20b/docs/x%20y.md");
    expect(parseRoute(href.docs("a b", "docs/x y.md"))).toEqual({ kind: "docs", project: "a b", id: "docs/x y.md", section: "" });
    expect(parseRoute(href.docs("pj"))).toEqual({ kind: "docs", project: "pj", id: "", section: "" });
    for (const h of ["#/docs", "#/docs/"]) expect(parseRoute(h).kind).toBe("");
  });
  it("parses and links a doc's section, an id no heading has included", () => {
    expect(href.docs("a b", "docs/x y.md", "h-a-b")).toBe("#/docs/a%20b/docs/x%20y.md#h-a-b");
    expect(parseRoute("#/docs/pj/docs/design.md#h-needs-new-data"))
      .toEqual({ kind: "docs", project: "pj", id: "docs/design.md", section: "h-needs-new-data" });
    expect(parseRoute(href.docs("a b", "docs/x y.md", "h-a-b")))
      .toEqual({ kind: "docs", project: "a b", id: "docs/x y.md", section: "h-a-b" });
    expect(parseRoute(href.docs("pj", "docs/a.md", "h-gone")))
      .toEqual({ kind: "docs", project: "pj", id: "docs/a.md", section: "h-gone" });
    expect(parseRoute(href.docs("pj", "docs/a.md")).section).toBe("");
    // a section belongs to a doc: anywhere else it is not part of the route
    expect(parseRoute("#/t/pj/T-12#h-x")).toEqual({ kind: "t", project: "pj", id: "T-12", section: "" });
  });
  it("parses what a project's agents showed, shown/<project>, and one shown page, x/<project>/<id>, and links to both", () => {
    expect(parseRoute("#/shown/obor-kit")).toEqual({ kind: "shown", project: "obor-kit", id: "", section: "" });
    expect(parseRoute("#/x/obor-kit/k7m2")).toEqual({ kind: "x", project: "obor-kit", id: "k7m2", section: "" });
    expect(href.shownPage("a b", "k7m2")).toBe("#/x/a%20b/k7m2");
    expect(parseRoute(href.shownPage("a b", "k7m2"))).toEqual({ kind: "x", project: "a b", id: "k7m2", section: "" });
    expect(parseRoute(href.shown("a b"))).toEqual({ kind: "shown", project: "a b", id: "", section: "" });
    for (const h of ["#/shown", "#/shown/", "#/x", "#/x/pj", "#/x/pj/"]) expect(parseRoute(h).kind, h).toBe("");
  });
  it("parses an agent's console with its optional view: history its History, a bookmarked screen, chat or term the default (the Terminal)", () => {
    expect(parseRoute("#/a/pj/pj-lead/history")).toEqual({ kind: "a", project: "pj", id: "pj-lead", section: "", view: "history" });
    for (const old of ["screen", "chat", "term", "x"]) {
      expect(parseRoute(`#/a/pj/pj-lead/${old}`), `${old}: the default view`).toEqual({ kind: "a", project: "pj", id: "pj-lead", section: "" });
    }
    expect(href.agent("a b", "pj-lead", "history")).toBe("#/a/a%20b/pj-lead/history");
    expect(href.agent("pj", "pj-lead")).toBe("#/a/pj/pj-lead");
    expect(parseRoute(href.agent("a b", "x", "history"))).toEqual({ kind: "a", project: "a b", id: "x", section: "", view: "history" });
  });
  it("links every kind the router handles, and back", () => {
    const links = [href.project("a b"), href.setup("pj"), href.task("pj", "T-1"), href.agent("pj", "x"), href.job("pj", "T-1/1/work")];
    expect(links.map((l) => parseRoute(l).kind)).toEqual(["p", "s", "t", "a", "j"]);
    expect(parseRoute(href.project("a b")).project).toBe("a b");
    expect(parseRoute(href.job("pj", "T-1/1/work")).id).toBe("T-1/1/work");
  });
});

describe("the routed page's key (T-1306)", () => {
  it("keeps the docs page mounted from doc to doc and on a navigation, remounting it for another project", () => {
    const a = pageKey(parseRoute(href.docs("pj", "docs/a.md")), 1);
    expect(a).toBe(pageKey(parseRoute(href.docs("pj", "docs/b.md")), 2));
    expect(a).toBe(pageKey(parseRoute(href.docs("pj")), 3));
    expect(a).toBe(pageKey(parseRoute(href.docs("pj", "docs/a.md", "h-x")), 4)); // a section does not remount either
    expect(a).not.toBe(pageKey(parseRoute(href.docs("other", "docs/a.md")), 1));
  });
  it("keeps an agent's console mounted from view to view and on a navigation, remounting it for another agent", () => {
    const a = pageKey(parseRoute(href.agent("pj", "x")), 1);
    expect(a).toBe(pageKey(parseRoute(href.agent("pj", "x", "history")), 2));
    expect(a).toBe(pageKey(parseRoute("#/a/pj/x/chat"), 3));
    expect(a).not.toBe(pageKey(parseRoute(href.agent("pj", "y")), 1));
    expect(a).not.toBe(pageKey(parseRoute(href.agent("other", "x")), 1));
  });
  it("remounts any other page on another route or a navigation to it", () => {
    const t = parseRoute(href.task("pj", "T-1"));
    expect(pageKey(t, 1)).not.toBe(pageKey(t, 2));
    expect(pageKey(t, 1)).not.toBe(pageKey(parseRoute(href.task("pj", "T-2")), 1));
  });
});
