import type { View } from "foliate-js/view.js";
import type { Passage } from "../works";

// The generated spine is cover, body, then optional non-linear notes.
export const bodyIndex = 1;

function prose(range: Range) {
  const fragment = range.cloneContents();
  fragment.querySelectorAll("rt, rp, a").forEach(node => node.remove());
  fragment.querySelectorAll("div, h1, h2, br").forEach(node => node.after("\n"));
  return fragment.textContent?.trim() ?? "";
}

export function selection(view: View, range: Range): Passage | undefined {
  if (range.collapsed || range.startContainer.parentElement?.closest("rt, rp, a")) return;
  const quote = prose(range);
  if (quote) return { quote, position: view.getCFI(bodyIndex, range) };
}

const compact = (s: string) => s.replace(/\s+/g, "");

// Match across markup and line breaks, excluding ruby readings and the notes link.
// Keep offsets per text node, not per character, even for a long manuscript.
function uniqueRange(doc: Document, quote: string) {
  const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT);
  const spans: { node: Node; start: number; end: number }[] = [];
  let text = "";
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (node.parentElement?.closest("rt, rp, a")) continue;
    const start = text.length;
    text += compact(node.textContent ?? "");
    if (text.length > start) spans.push({ node, start, end: text.length });
  }
  const start = text.indexOf(quote);
  if (!quote || start < 0 || text.indexOf(quote, start + 1) >= 0) return;
  function point(index: number): [Node, number] {
    const span = spans.find(s => s.end > index)!;
    let at = span.start;
    const value = span.node.textContent!;
    for (let i = 0; i < value.length; i++) {
      if (!/\s/.test(value[i]) && at++ === index) return [span.node, i];
    }
    throw new Error("Invalid text offset");
  }
  const range = doc.createRange();
  range.setStart(...point(start));
  const [node, offset] = point(start + quote.length - 1);
  range.setEnd(node, offset + 1);
  return range;
}

// foliate may still navigate to the chapter when the CFI within it is stale.
export async function workPosition(view: View, cfi: string, quote?: string) {
  const doc = await view.book.sections[bodyIndex].createDocument();
  try {
    const { index, anchor } = view.resolveCFI(cfi);
    if (index === bodyIndex) {
      const range = anchor(doc);
      if (range && (!quote || compact(prose(range)) === compact(quote))) return cfi;
    }
  } catch { /* A previous edition or renderer may have used another DOM. */ }
  const range = quote && uniqueRange(doc, compact(quote));
  return range ? view.getCFI(bodyIndex, range) : undefined;
}

// At exactly 100% foliate jumps to the last spine item even if linear="no".
export function workFraction(view: View, fraction: number) {
  const first = view.getSectionFractions()[bodyIndex];
  return view.goToFraction(Math.min(0.999999, Math.max(first, fraction)));
}
