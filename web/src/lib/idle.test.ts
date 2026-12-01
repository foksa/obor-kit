import { describe, expect, it } from "vitest";
import { idleText, idleWhen, ownerWaitBanner, ownerWaitText } from "./idle";

describe("the idle line (T-803)", () => {
  it("words an unacknowledged state as obor status does", () => {
    const text = idleText({ since: 1762338300, last: "T-1 merged abc1234" });
    expect(text).toBe("idle, not acknowledged since " + idleWhen(1762338300));
    expect(text).toMatch(/^idle, not acknowledged since [A-Z][a-z]{2} \d{1,2} \d{2}:\d{2}$/);
  });
  it("words an acknowledged state as idle: <why>", () => {
    expect(idleText({ since: 1762338300, acked: true, why: "nothing to dispatch" })).toBe("idle: nothing to dispatch");
  });
  it("keeps an acknowledgement without a why worded", () => {
    expect(idleText({ since: 0, acked: true })).toBe("idle: acknowledged");
  });
});

describe("the owner-wait line", () => {
  it("words what the lead waits on and since when, as obor status does", () => {
    expect(ownerWaitText({ why: "the API key", since: 1762338300 }))
      .toBe("waiting on owner: the API key (since " + idleWhen(1762338300) + ")");
    expect(ownerWaitText({ why: "the release date", since: 1762338300 }))
      .toMatch(/^waiting on owner: the release date \(since [A-Z][a-z]{2} \d{1,2} \d{2}:\d{2}\)$/);
  });
});

describe("the project page's owner-wait banner", () => {
  const wait = { why: "the API key", since: 1762338300 };
  it("shows the wait while the pipeline runs", () => {
    expect(ownerWaitBanner(undefined, wait)).toBe(ownerWaitText(wait));
  });
  it("shows it once when the idle banner already words it", () => {
    const idle = { since: 1762338300, acked: true, why: ownerWaitText(wait) };
    expect(idleText(idle)).toContain(ownerWaitText(wait));
    expect(ownerWaitBanner(idle, wait)).toBe("");
  });
  it("shows an idle project's wait the idle banner does not word", () => {
    const idle = { since: 1762338300, acked: true, why: "nothing to dispatch" };
    expect(ownerWaitBanner(idle, wait)).toBe(ownerWaitText(wait));
  });
  it("shows nothing without a wait", () => {
    expect(ownerWaitBanner(undefined, undefined)).toBe("");
    expect(ownerWaitBanner({ since: 1762338300 }, undefined)).toBe("");
  });
});
