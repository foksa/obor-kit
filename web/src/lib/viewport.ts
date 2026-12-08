// The console fits what the screen shows: while a text box has focus (a phone's keyboard is open), the root carries
// --vvh and --vvt, the visual viewport's height and top, read again on each of its resizes and scrolls; with no box
// focused, or no visualViewport, neither is set and the console is 100dvh tall. A box is a textarea, an input, or an
// editable element (the Terminal view's terminal takes its keys on one). Where the keyboard resizes the page (Android
// Chrome: index.html's interactive-widget=resizes-content) the visual viewport is the page's, so --vvh is 100dvh, the
// keyboard never taken twice; where it does not (iOS ignores the key), --vvh is the screen above the keyboard.
// With no box focused they stay set while the visual viewport is still scrolled down the page (its top below the
// layout viewport's, not zoomed): iOS can leave it there after its keyboard closes or the screen rotates, and the
// console, fixed at the layout viewport's top, would sit above what the screen shows with its bar under the status bar.

const isBox = (el: Element | null) =>
  !!el && (el.tagName === "TEXTAREA" || el.tagName === "INPUT" || el.getAttribute("contenteditable") === "true");

// followViewport keeps --vvh and --vvt current on win's root until the returned stop is called (which clears them).
export function followViewport(win: Window = window): () => void {
  const vv = win.visualViewport;
  if (!vv) return () => {};
  const root = win.document.documentElement.style;
  let boxed = isBox(win.document.activeElement);
  // scrolled is the visual viewport panned down the page with no zoom (a pinch zoom keeps the console as it is)
  const scrolled = () => vv.offsetTop > 0.5 && Math.abs((vv.scale ?? 1) - 1) < 0.01;
  const apply = () => {
    if (boxed || scrolled()) {
      root.setProperty("--vvh", `${vv.height}px`);
      root.setProperty("--vvt", `${vv.offsetTop}px`);
    } else {
      root.removeProperty("--vvh");
      root.removeProperty("--vvt");
    }
  };
  const focusin = (e: FocusEvent) => { boxed = isBox(e.target as Element); apply(); };
  const focusout = (e: FocusEvent) => { boxed = isBox(e.relatedTarget as Element | null); apply(); };
  win.document.addEventListener("focusin", focusin);
  win.document.addEventListener("focusout", focusout);
  vv.addEventListener("resize", apply);
  vv.addEventListener("scroll", apply);
  apply();
  return () => {
    win.document.removeEventListener("focusin", focusin);
    win.document.removeEventListener("focusout", focusout);
    vv.removeEventListener("resize", apply);
    vv.removeEventListener("scroll", apply);
    root.removeProperty("--vvh");
    root.removeProperty("--vvt");
  };
}
