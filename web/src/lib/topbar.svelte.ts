// topBar is the sticky top bar's height, kept current: its height differs by width, and what sticks or jumps under it
// clears it. Call it while a component initializes.
export function topBar(): { readonly h: number } {
  let h = $state(64);
  $effect(() => {
    const el = document.querySelector<HTMLElement>("header.top");
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => (h = el.offsetHeight));
    ro.observe(el);
    h = el.offsetHeight;
    return () => ro.disconnect();
  });
  return { get h() { return h; } };
}
