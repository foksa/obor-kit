// The console fits what the screen shows: while a text box has focus (a phone's keyboard is open), the root carries
// --vvh and --vvt, the visual viewport's height and top, read again on each of its resizes and scrolls; with no box
// focused, or no visualViewport, neither is set and the console is 100dvh tall. A box is a textarea, an input, or an
// editable element (the Terminal view's terminal takes its keys on one). Where the keyboard resizes the page (Android
// Chrome: index.html's interactive-widget=resizes-content) the visual viewport is the page's, so --vvh is 100dvh, the
// keyboard never taken twice; where it does not (iOS ignores the key), --vvh is the screen above the keyboard.

const isBox = (el: Element | null) =>
  !!el && (el.tagName === "TEXTAREA" || el.tagName === "INPUT" || el.getAttribute("contenteditable") === "true");

// followViewport keeps --vvh and --vvt current on win's root until the returned stop is called (which clears them).
export function followViewport(win: Window = window): () => void {
  const vv = win.visualViewport;
  if (!vv) return () => {};
  const root = win.document.documentElement.style;
  let boxed = isBox(win.document.activeElement);
  const apply = () => {
    if (boxed) {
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
    boxed = false;
    apply();
  };
}
