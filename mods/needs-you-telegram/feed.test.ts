import { describe, expect, test } from "bun:test";
import { lines, parseProjects, parseRecord } from "./feed";

describe("parseProjects", () => {
  test("reads `<name> <path> serve <state>`, a path with spaces included, and skips other lines", () => {
    const text = [
      "obor-kit /Users/me/Work/obor-kit serve up",
      "my-game /Users/me/Game Dev/my game serve down",
      "",
      "something that is not a project row",
    ].join("\n");
    expect(parseProjects(text)).toEqual([
      { name: "obor-kit", path: "/Users/me/Work/obor-kit", serve: "up" },
      { name: "my-game", path: "/Users/me/Game Dev/my game", serve: "down" },
    ]);
  });
});

describe("parseRecord", () => {
  test("a record has a numeric seq and a step; anything else is null", () => {
    expect(parseRecord('{"seq":5,"task":"T-1","step":"merged","kind":"fact","data":{"head":"x"}}')?.seq).toBe(5);
    expect(parseRecord('{"seq":"5","step":"merged"}')).toBeNull();
    expect(parseRecord('{"step":"merged"}')).toBeNull();
    expect(parseRecord("not json")).toBeNull();
  });
});

describe("lines", () => {
  test("joins a line split across chunks, drops empty lines, keeps an unterminated last line", async () => {
    const enc = new TextEncoder();
    const stream = new ReadableStream<Uint8Array>({
      start(c) {
        for (const s of ['{"a":', "1}\n\n{", '"b":2}\nlast']) c.enqueue(enc.encode(s));
        c.close();
      },
    });
    const got: string[] = [];
    for await (const l of lines(stream)) got.push(l);
    expect(got).toEqual(['{"a":1}', '{"b":2}', "last"]);
  });
});
