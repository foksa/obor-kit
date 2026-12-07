// A screen event as the keys face reads it: the rows its text or styled form draws (sgr.ts), from which the page reads
// the dialog's choices and the Answer panel its highlight.
import { rows, type Row, type ScreenFormat } from "./sgr";
import type { ScreenText } from "../client/types";

// Screen is a screen event's text, and its styled form with that form's format (ansi, vt or text; a text read has no
// styled form), and the TUI's input area when its kind's rule found it.
export type Screen = Pick<ScreenText, "text" | "styled" | "format" | "chrome">;

// screenRows is the one drawing path: a styled read's rows from its styled form, any other's from its text.
export function screenRows(s: Screen): Row[] {
  const format = s.format === "ansi" || s.format === "vt" ? (s.format as ScreenFormat) : "text";
  return format !== "text" && s.styled ? rows(s.styled, format) : rows(s.text, "text");
}
