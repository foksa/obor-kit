// A scroll viewport that follows its end (the Screen, the Chat) until the reader scrolls away. Only the reader holds
// it: a wheel or trackpad scroll up (mostly vertical), an upward key in the viewport (ArrowUp, PageUp, Home,
// Shift+Space), a touch drag up, a mouse drag that starts in it and moves it (its scrollbar, a selection), or a scroll
// that no size change explains and that leaves the end (find in page). A scroll the layout causes (the content or the
// viewport resized, the browser clamping scrollTop) never holds: it returns to the end. Within one row of the vertical
// end it follows: checked on each draw, each resize and each scroll, a hold ends there whether or not a scroll came.
// The views turn the browser's scroll anchoring off on the viewport (overflow-anchor: none), so a row moved by a
// redraw never scrolls it.

export interface Follow {
  readonly away: boolean;
  // check follows after a draw (or before one): at the end the hold ends; while not away the view returns to the end
  check(): void;
  // toEnd is the Live chip: back to the end, following
  toEnd(): void;
  stop(): void;
}

const upKeys = new Set(["ArrowUp", "PageUp", "Home"]);
const editing = (t: EventTarget | null) =>
  t instanceof HTMLElement && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.isContentEditable);

// scrollsInside is whether a scroller inside the viewport (a tool call's output) takes the scroll toward the start
function scrollsInside(target: EventTarget | null, vp: HTMLElement): boolean {
  for (let el = target instanceof Element ? target : null; el && el !== vp; el = el.parentElement) {
    if (el.scrollTop <= 0 || el.scrollHeight <= el.clientHeight) continue;
    const { overflowY } = getComputedStyle(el);
    if (overflowY === "auto" || overflowY === "scroll") return true;
  }
  return false;
}

// followEnd follows vp's end; row is one row's height in px (the end's tolerance), onAway hears each change of away
// (false: the hold ended, the newest is to be shown). Its resize observer watches the viewport and its content.
export function followEnd(vp: HTMLElement, row: () => number, onAway: (away: boolean) => void): Follow {
  let away = false;
  let pressed = false;
  let touchY: number | null = null;
  const sizeOf = () => `${vp.scrollHeight}x${vp.clientHeight}`;
  let size = sizeOf();
  const win = vp.ownerDocument.defaultView ?? window;

  const set = (v: boolean) => {
    if (away === v) return;
    away = v;
    onAway(v);
  };
  const atEnd = () => vp.scrollHeight - vp.clientHeight - vp.scrollTop <= row();
  const canUp = () => vp.scrollTop > 0;
  const pin = () => {
    const max = vp.scrollHeight - vp.clientHeight;
    if (vp.scrollTop < max) vp.scrollTo({ top: max, behavior: "instant" });
  };
  // resized is whether the content or the viewport changed size since the last look
  const resized = () => {
    const now = sizeOf();
    const changed = now !== size;
    size = now;
    return changed;
  };

  function check() {
    resized();
    if (atEnd()) set(false);
    if (!away && !pressed && touchY === null) pin();
  }
  function scrolled() {
    const layout = resized();
    if (atEnd()) return set(false);
    if (pressed || touchY !== null || !layout) set(true);
    else if (!away) pin();
  }
  const up = (target: EventTarget | null) => {
    if (canUp() && !scrollsInside(target, vp)) set(true);
  };
  const wheel = (e: WheelEvent) => {
    if (e.deltaY < 0 && -e.deltaY >= Math.abs(e.deltaX)) up(e.target);
  };
  const key = (e: KeyboardEvent) => {
    if (e.defaultPrevented || editing(e.target)) return;
    if (upKeys.has(e.key) || (e.key === " " && e.shiftKey)) up(e.target);
  };
  const touchstart = (e: TouchEvent) => (touchY = e.touches[0]?.clientY ?? null);
  const touchmove = (e: TouchEvent) => {
    const t = e.touches[0];
    if (!t) return;
    if (touchY !== null && t.clientY > touchY) up(e.target);
    touchY = t.clientY;
  };
  const touchend = () => {
    touchY = null;
    check();
  };
  const lift = () => {
    pressed = false;
    win.removeEventListener("pointerup", lift, true);
    win.removeEventListener("pointercancel", lift, true);
    check();
  };
  const press = (e: PointerEvent) => {
    if (e.pointerType === "touch" || e.button !== 0) return;
    pressed = true;
    win.addEventListener("pointerup", lift, true);
    win.addEventListener("pointercancel", lift, true);
  };

  const opts = { passive: true };
  vp.addEventListener("scroll", scrolled, opts);
  vp.addEventListener("wheel", wheel, opts);
  vp.addEventListener("keydown", key);
  vp.addEventListener("touchstart", touchstart, opts);
  vp.addEventListener("touchmove", touchmove, opts);
  vp.addEventListener("touchend", touchend, opts);
  vp.addEventListener("touchcancel", touchend, opts);
  vp.addEventListener("pointerdown", press);
  const seen = new ResizeObserver(() => check());
  seen.observe(vp);
  for (const child of Array.from(vp.children)) seen.observe(child);
  check();

  return {
    get away() {
      return away;
    },
    check,
    toEnd() {
      set(false);
      pin();
    },
    stop() {
      seen.disconnect();
      vp.removeEventListener("scroll", scrolled);
      vp.removeEventListener("wheel", wheel);
      vp.removeEventListener("keydown", key);
      vp.removeEventListener("touchstart", touchstart);
      vp.removeEventListener("touchmove", touchmove);
      vp.removeEventListener("touchend", touchend);
      vp.removeEventListener("touchcancel", touchend);
      vp.removeEventListener("pointerdown", press);
      win.removeEventListener("pointerup", lift, true);
      win.removeEventListener("pointercancel", lift, true);
    },
  };
}
