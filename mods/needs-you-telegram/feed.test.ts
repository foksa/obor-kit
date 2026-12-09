import { describe, expect, test } from "bun:test";
import { lines, parseRecord } from "./feed";

describe("parseRecord", () => {
  test("a record has a numeric seq and a step, and carries its project; anything else is null", () => {
    const r = parseRecord('{"seq":5,"project":"alpha","task":"T-1","step":"merged","kind":"fact","data":{"head":"x"}}');
    expect(r?.seq).toBe(5);
    expect(r?.project).toBe("alpha");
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
