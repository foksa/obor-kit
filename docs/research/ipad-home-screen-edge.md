# iPad Home Screen app: the blur over the top edge (T-2042)

What iPadOS 26 draws over the top of obor web added to the Home Screen, and why the Terminal's Full screen toolbar is
blurred in one case and clear in the other. Source read: WebKit `main` at `c9b1aa70a2` (2026-12-08). The web app host
(the process that shows a Home Screen app) and UIKit are closed source. Where the answer depends on them, this doc
says so.

## Mechanism

1. **The top scroll pocket.** On iOS 26, `WKWebView`'s scroll view has a top scroll edge effect (UIKit's
   `UIScrollEdgeEffect`, WebKit's `WKUIScrollEdgeEffect`). On iPad it uses the hard style
   (`-[WKScrollView _usesHardTopScrollEdgeEffect]`), which always shows under the obscured top inset (the status bar)
   and blurs the page content beneath it. WebKit never hides a hard pocket for page reasons
   (`-[WKWebView _shouldHideTopScrollPocket]` returns NO when the style is hard). It can only switch the pocket to a
   solid colour: `-[WKWebView _updatePrefersSolidColorHardPocket]` sets
   `_setPrefersSolidColorHardPocket:YES` while a top `WKColorExtensionView` is visible. On iPhone the pocket is soft,
   and the same colour extension hides it.
2. **The colour extension needs a sampled fixed container at the top edge.**
   `-[WKWebView _updateFixedColorExtensionViews]` creates the top extension only when the obscured top inset is > 0
   and `_fixedContainerEdges.hasFixedEdge(Top)`. Those edges come from `WebCore::LocalFrameView::fixedContainerEdges`.
   It hit-tests 4 px below the middle of the layout viewport's top edge (`PageColorSampler::fixedContainerSampleRectMargin`),
   then walks the hit's ancestors to the first `position: fixed` or `sticky` box that spans ≥ 90% of the viewport's
   width (or is viewport-sized). It takes the first opaque background colour on that path (a box > 10 px, not
   transparent). A `backdrop-filter` gives "Multiple" (still a fixed edge). Called from
   `WebPage::willCommitMainFrameData` → `Page::updateFixedContainerEdges`.
3. **On iPad the top edge locks at the first tap.** `Page::canSampleTopFixedContainerEdge()` lets the top edge be
   sampled only while `TopContentInsetBackgroundCanChangeAfterScrolling` is on, or while the user has neither
   scrolled below the top nor interacted since the last load (`m_userHasInteractedSinceLastPageLoadExcludingForcedUserGestures`,
   which `UserGestureIndicator` sets on any tap or click). The default
   (`defaultTopContentInsetBackgroundCanChangeAfterScrolling`, `WebPreferencesDefaultValuesCocoa.mm`) turns the setting
   on only for the small-screen idiom (iPhone). iPad counts as Desktop (`PAL::updateCurrentUserInterfaceIdiom`).
   Once the edge is locked, `Page::updateFixedContainerEdges` stops sampling the top. It keeps the last top
   container's colour while that element still has a renderer and `visibility: visible`. If the element loses its
   renderer (`display: none`, removed), the top edge goes to none, and it stays none until the next page load
   (`Page::didCommitLoad` clears the flag). obor web is a single-page app, so that means until a reload or a relaunch.
   Commits: 297118@main "Websites that have fixed/sticky headers after scrolling should not extend color into
   pocket" (lock after a user scroll, "by default only enabled on iPhone"), 298351@main "indiatimes.com: opening the
   hamburger menu…" (lock after any interaction). Layout test: `fast/page-color-sampling/no-resampling-after-scrolling.html`.

Taken together: in an iPad Home Screen app, whatever is fixed at the top edge before the first tap of a page load
decides the top for the whole session. With an opaque fixed container there, the status bar strip is solid. With none
there (or once that element has gone), the hard pocket blurs the page under the status bar.

What obor web has at the top edge before the first tap (iPad portrait, 810 pt, the screenshot's layout):
- Launched or reloaded on an **agent page**: `.shell[data-console]` (fixed, viewport-sized), with the colour of
  `nav.side` (`--side`, opaque) above it. The top edge is that shell, and the shell keeps its renderer on every route.
  Result: solid for the whole session, including every Full screen.
- Launched or reloaded on **any other page** (Fleet, a project, a task): nothing fixed or sticky at the top edge
  (`.side` is static, `.top` sticks below it at `--sat`). Result: no top edge for the whole session, so every Full
  screen is blurred.
- In landscape (> 860 pt), the edge is the sticky `header.top` (backdrop filter, so "Multiple"). Full screen hides it
  with `display: none`, which drops the edge for the rest of the session.

The candidates the spec listed:
- `theme-color`: feeds only the under-page colour and the pocket's capture colour. It does not make the hard pocket
  solid.
- `apple-mobile-web-app-status-bar-style`: obor web does not set it (default). The fix field reports give for this is
  removing `black-translucent`, which does not apply here.
- The obscured insets: they must be > 0 at the top for any of this to apply. Field reports show a fixed band works on
  iPad Home Screen apps (below), so the host does set them.

## The three observations

1. *Open the terminal, tap Full screen right away: blurred.* Explained: the session started on another page
   (opening the terminal is a navigation to it), so no top edge was sampled before the first tap. The pocket has no
   colour extension and blurs `--sat` plus the toolbar under it.
3. *After 2, never blurred again in that session.* Explained by the lock, if the edge was there: the locked top
   container (the agent page's shell) keeps its renderer, so the solid strip stays through every exit and re-entry.
2. *Keyboard first, then Full screen: not blurred.* **Not explained.** No path in WebKit's open source lets a focus,
   the keyboard, or `--vvt`/`--vvh` add a top edge after the first tap. A tap on the terminal is itself a user gesture,
   and the iOS keyboard reaches the pocket only through a site-specific quirk
   (`shouldHideSoftTopScrollEdgeEffect`, soft pockets only). The mechanism predicts the opposite in the same session
   as observation 1: blurred. It matches observation 2 only if the page was loaded again on the agent page between 1
   and 2. One way that could happen: the "New version: reload" button after a merge, which keeps the hash route, or
   iPadOS relaunching the app on its last URL. If 1 and 2 really were one session with no reload, the cause is in the
   closed host or UIKit, and this doc does not identify it.
   The owner's check on 2026-12-09 settles it: force-quit, open on Fleet, go to the Terminal, tap Full screen right
   away (with fix A in place).

A device check that tells them apart (about 2 minutes):
- (a) Force-quit the Home Screen app, open it on Fleet, go to an agent's Terminal, tap the terminal (keyboard),
  then tap Full screen. Blurred = the mechanism above. Clear = something else makes the keyboard clear it.
- (b) On the agent's Terminal, reload ("New version: reload", or force-quit and reopen if it opens on that URL),
  then tap Full screen right away. Clear = the mechanism above.

## Fix options

- **A. A fixed band at the top edge from the first paint (recommended).** One element in `index.html` (in the HTML
  itself, so it is there before any tap on every route): `position: fixed; top: 0; left: 0; right: 0; height: 12px`
  (> 10 px), `background-color: var(--bg)` (opaque, so WebKit reads it from the style),
  `background-clip: text` (so it paints nothing: the page looks the same), `pointer-events: none`, the highest
  `z-index` (so no sheet covers the sampled point), never `display: none` or `visibility: hidden`. Shown only under
  `@media (display-mode: standalone)`, so Safari with its bars keeps its own glass top (there the band would turn
  Safari's pocket solid). Desktop and Android installed apps match the query, but the band paints nothing and only
  WebKit's Liquid Glass builds sample it, so they see no change. Cost: about 10 lines, and one DOM test (the band
  is fixed at the top, full width, > 10 px, with an opaque background, from the first render). Limits: the strip
  takes the colour sampled at load, so a theme toggle after the first tap leaves the old colour until a reload. An
  install that predates the change sees it after a reload. Prior art: coder/coder#31027 (tested on an iPad Home
  Screen install), FreshRSS/FreshRSS#9382 (iPad before/after, as coder/coder#31027 cites it).
- **B. Drop `viewport-fit=cover`.** The page would start below the status bar, so no content sits under the pocket.
  Cost: it undoes the safe-area layout on every iPhone and iPad (sensor housing, home indicator, landscape sides) and
  the `--sat`/`--sab` padding. Not proportionate.
- **C. Nothing in the page.** Reloading on an agent page gives a clear session. That is a workaround, not a fix.

Option A gives the state of observation 3 from the start whichever page the app opens on, with or without the
keyboard. It is safe under either outcome of the device check. But if (a) comes back clear, part of the cause
is outside this mechanism, and A might not be the whole fix.

## Sources

- WebKit (`github.com/WebKit/WebKit`, `main` at `c9b1aa70a2`): `Source/WebCore/page/LocalFrameView.cpp`
  (`fixedContainerEdges`, `isHiddenOrNearlyTransparent`), `Source/WebCore/page/Page.cpp` (`canSampleTopFixedContainerEdge`,
  `updateFixedContainerEdges`, `didCommitLoad`), `Source/WebCore/dom/UserGestureIndicator.cpp`,
  `Source/WebCore/page/PageColorSampler.{h,cpp}`, `Source/WebKit/WebProcess/WebPage/Cocoa/WebPageCocoa.mm`
  (`willCommitMainFrameData`, `sidesRequiringFixedContainerEdges`), `Source/WebKit/UIProcess/API/Cocoa/WKWebView.mm`
  (`_updateFixedContainerEdges:`, `_updateFixedColorExtensionViews`, `_updatePrefersSolidColorHardPocket`,
  `_updateHiddenScrollPocketEdges`), `Source/WebKit/UIProcess/API/ios/WKWebViewIOS.mm` (`_shouldHideTopScrollPocket`),
  `Source/WebKit/UIProcess/ios/WKScrollView.mm`, `Source/WebKit/UIProcess/ios/WKUIScrollEdgeEffect.mm`,
  `Source/WebKit/Shared/Cocoa/WebPreferencesDefaultValuesCocoa.mm`, `Source/WebCore/PAL/pal/system/ios/UserInterfaceIdiom.mm`.
- WebKit commits 297118@main (`c9f1bebd8e`, 2025-07-08), 298351@main (`d146201b06`, 2025-08-07).
- Field reports: coder/coder#31027 (iPad), FreshRSS/FreshRSS#9382, and several iOS 26 Home Screen app fixes found by
  search (most tested on iPhone; some report a band added after load did not help, which is what the lock predicts).
