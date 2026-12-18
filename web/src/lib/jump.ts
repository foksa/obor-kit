// scrollClear scrolls el to the top of the page, clear of the sticky top bar, whose height differs by width.
export function scrollClear(el: HTMLElement) {
  const bar = document.querySelector<HTMLElement>("header.top")?.offsetHeight ?? 0;
  el.style.scrollMarginTop = `${bar + 12}px`;
  el.scrollIntoView({ block: "start" });
}
