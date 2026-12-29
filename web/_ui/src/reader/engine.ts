import "foliate-js/view.js";
import { bodyIndex, selection, workFraction, workPosition } from "./work-location";
import type { Passage } from "../works";
import type { Location, TOCItem, View } from "foliate-js/view.js";
import type { Locator, ReaderPrefs } from "../library";

export const themes: Record<ReaderPrefs["theme"], { name: string; page: string; ink: string; link: string }> = {
  paper: { name: "生成り", page: "#f5efe2", ink: "#2b2620", link: "#9a3d24" },
  white: { name: "白", page: "#ffffff", ink: "#1d1d1b", link: "#9a3d24" },
  sepia: { name: "セピア", page: "#e8dbc0", ink: "#3d3022", link: "#8a3a1e" },
  dark: { name: "夜", page: "#171614", ink: "#d6d0c4", link: "#e39a80" },
};

const families: Record<ReaderPrefs["font"], string | null> = {
  mincho: `"Hiragino Mincho ProN", "Yu Mincho", YuMincho, "Noto Serif CJK JP", "Noto Serif JP", "BIZ UDPMincho", serif`,
  gothic: `"Hiragino Sans", "Yu Gothic", YuGothic, "Noto Sans CJK JP", "Noto Sans JP", "BIZ UDPGothic", sans-serif`,
  book: null,
};

const pageWidths: Record<ReaderPrefs["margin"], string> = { narrow: "1500px", normal: "1120px", wide: "860px" };

function bookCSS(prefs: ReaderPrefs) {
  const { ink, link } = themes[prefs.theme];
  const writing = prefs.writing === "vertical" ? "vertical-rl" : "horizontal-tb";
  const family = families[prefs.font];
  return `
html {
  /* An iframe whose color scheme differs from its host is painted opaque white. */
  color-scheme: ${prefs.theme === "dark" ? "dark" : "light"};
  color: ${ink} !important;
  background: transparent !important;
  font-size: ${prefs.size}px !important;
  line-height: ${prefs.leading} !important;
  writing-mode: ${writing} !important;
  -webkit-text-size-adjust: none;
  text-size-adjust: none;
  font-kerning: normal;
  line-break: strict;
  ${family ? `font-family: ${family} !important;` : ""}
}
body {
  color: inherit !important;
  background: transparent !important;
  writing-mode: ${writing} !important;
  line-height: inherit !important;
  ${family ? "font-family: inherit !important;" : ""}
}
p, div, li, blockquote, dd, section { line-height: inherit !important; }
${family ? "body :not(rt) { font-family: inherit !important; }" : ""}
${prefs.theme === "dark" ? "body * { color: inherit !important; background-color: transparent !important; }" : ""}
a:any-link { color: ${link} !important; }
::selection { background: color-mix(in srgb, ${link} 28%, transparent); }
`;
}

export function applyPrefs(view: View, prefs: ReaderPrefs) {
  const { renderer } = view;
  renderer.setAttribute("flow", prefs.flow);
  renderer.setAttribute("gap", prefs.margin === "narrow" ? "4%" : "6%");
  renderer.setAttribute("margin", "28px");
  renderer.setAttribute("max-block-size", pageWidths[prefs.margin]);
  // Vertical text keeps one tier of at most 44 characters. Horizontal text may open as a spread.
  const vertical = prefs.writing === "vertical";
  renderer.setAttribute("max-inline-size", prefs.size * (vertical ? 44 : 36) + "px");
  renderer.setAttribute("max-column-count", vertical ? "1" : "2");
  renderer.setStyles(bookCSS(prefs));
}

export type Place = {
  cfi: string;
  fraction: number;
  label: string;
  excerpt: string;
  atEnd: boolean;
};

export type Gesture = "left" | "right" | "center" | "next" | "prev";

export type Handlers = {
  load?(view: View, doc: Document): void;
  place(place: Place): void;
  gesture(gesture: Gesture): void;
  key(event: KeyboardEvent): void;
  selected(text: string, position?: string): void;
  work?: { notes(open: boolean): void; passage?: Passage; missing(): void };
};

/** The text of a range as the reader sees it: without ruby readings. */
function plainText(range: Range | undefined) {
  if (!range) return "";
  const copy = range.cloneContents();
  copy.querySelectorAll("rt, rp").forEach(reading => reading.remove());
  return (copy.textContent ?? "").replace(/\s+/g, "");
}

function place(view: View, location: Location, boundaries: number[]): Place {
  const text = plainText(location.range);
  // foliate reports the end of a spread. Its midpoint reopens on that spread,
  // even on the last page before a chapter break.
  let fraction = location.fraction ?? 0;
  const pages = view.renderer.pages - 2;
  if (location.section && !view.renderer.scrolled && pages > 0) {
    const i = location.section.current;
    fraction -= (boundaries[i + 1] - boundaries[i]) / (2 * pages);
  }
  return {
    cfi: location.cfi,
    fraction: Math.min(1, Math.max(0, fraction)),
    label: location.tocItem?.label?.trim() ?? "",
    excerpt: text.slice(0, 48),
    atEnd: view.renderer.atEnd,
  };
}

export function flattenTOC(items: TOCItem[] | undefined, depth = 0): { label: string; href: string; depth: number }[] {
  return (items ?? []).flatMap(item => [
    { label: item.label?.trim() ?? "", href: item.href, depth },
    ...flattenTOC(item.subitems ?? undefined, depth + 1),
  ]);
}

// The paginator snaps to a page one frame after every touch ends, and at the end of
// a section that snap loads the next one. A turn started before it would load the
// same section twice, and the paginator never recovers from that. So a tap or a
// swipe acts after the snap.
function afterSnap(act: () => void) {
  requestAnimationFrame(() => requestAnimationFrame(act));
}

type Target = Pick<Locator, "cfi" | "fraction">;

export async function restoreLocation(view: View, target: Target, work = false) {
  if (work) {
    const cfi = await workPosition(view, target.cfi);
    if (!cfi || !await view.goTo(cfi)) await workFraction(view, target.fraction);
    return;
  }
  const resolved = target.cfi.startsWith("epubcfi(") && await view.goTo(target.cfi);
  if (!resolved || !view.book.sections[resolved.index]) await view.goToFraction(target.fraction);
}

export async function openView(stage: HTMLElement, file: Blob, prefs: ReaderPrefs, start: Target | number | string | null, handlers: Handlers) {
  const view = document.createElement("foliate-view") as View;
  stage.replaceChildren(view);
  await view.open(new File([file], "book.epub", { type: "application/epub+zip" }));
  applyPrefs(view, prefs);

  const boundaries = view.getSectionFractions();
  view.addEventListener("relocate", event => {
    const location = (event as CustomEvent<Location>).detail;
    if (handlers.work && location.section?.current !== bodyIndex) return;
    handlers.place(place(view, location, boundaries));
  });
  view.addEventListener("load", event => {
    const { doc, index } = (event as CustomEvent<{ doc: Document; index: number }>).detail;
    handlers.work?.notes(view.book.sections[index].linear === "no");
    handlers.selected("");
    handlers.load?.(view, doc);
    const frame = doc.defaultView?.frameElement;
    doc.addEventListener("keydown", handlers.key);
    doc.addEventListener("click", event => {
      const selection = doc.getSelection();
      if (event.defaultPrevented || !frame || selection && !selection.isCollapsed) return;
      if (event.target instanceof Element && event.target.closest("a[href]")) return;
      const box = stage.getBoundingClientRect();
      const ratio = (frame.getBoundingClientRect().left + event.clientX - box.left) / box.width;
      afterSnap(() => handlers.gesture(ratio < 0.3 ? "left" : ratio > 0.7 ? "right" : "center"));
    });
    let touch: { x: number; y: number } | null = null;
    doc.addEventListener("touchstart", event => {
      const point = event.changedTouches[0];
      touch = event.touches.length === 1 ? { x: point.screenX, y: point.screenY } : null;
    }, { passive: true });
    doc.addEventListener("touchend", event => {
      const point = event.changedTouches[0];
      const selection = doc.getSelection();
      if (!touch || selection && !selection.isCollapsed) return;
      const dx = point.screenX - touch.x, dy = point.screenY - touch.y;
      touch = null;
      // A right-bound book turns forward when the finger drags the page to the right.
      if (Math.abs(dx) > 48 && Math.abs(dx) > Math.abs(dy) * 1.5) afterSnap(() => handlers.gesture(dx > 0 ? "left" : "right"));
    }, { passive: true });
    let wheel = 0, turning = false;
    doc.addEventListener("wheel", async event => {
      if (event.ctrlKey) return;
      event.preventDefault();
      const { deltaX, deltaY } = event;
      if (Math.abs(deltaX) > Math.abs(deltaY)) {
        // The EPUB's spine direction stays fixed when the reader switches to horizontal text.
        const rightBound = getComputedStyle(doc.body).writingMode === "vertical-rl";
        wheel += rightBound ? -deltaX : deltaX;
      } else {
        wheel += deltaY;
      }
      if (turning || Math.abs(wheel) < 30) return;
      turning = true;
      const delta = wheel;
      wheel = 0;
      if (view.renderer.getAttribute("flow") === "scrolled") {
        await (delta > 0 ? view.next(delta) : view.prev(-delta));
      } else {
        handlers.gesture(delta > 0 ? "next" : "prev");
        await new Promise(resolve => setTimeout(resolve, 180));
        wheel = 0;
      }
      turning = false;
    }, { passive: false });
    doc.addEventListener("selectionchange", () => {
      const selected = doc.getSelection();
      if (!handlers.work) return handlers.selected(selected?.toString().trim() ?? "");
      if (index !== bodyIndex || !selected?.rangeCount) return handlers.selected("");
      const passage = selection(view, selected.getRangeAt(0));
      handlers.selected(passage?.quote ?? "", passage?.position);
    });
  });

  // The paginator lays out on its first resize notification. If that arrives while
  // the first page is still loading, it reads a body that is not there yet.
  await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
  if (handlers.work?.passage) {
    const { position, quote } = handlers.work.passage;
    const cfi = await workPosition(view, position, quote);
    if (!cfi || !await view.goTo(cfi)) {
      await view.goTo(bodyIndex);
      handlers.work.missing();
    }
  } else if (start && typeof start === "object") await restoreLocation(view, start, !!handlers.work);
  else if (typeof start === "string") {
    if (!await view.goTo(start)) await view.init({ showTextStart: false });
  } else if (start !== null && start > 0) await view.goTo(start);
  else await view.init({ showTextStart: false });
  return view;
}
