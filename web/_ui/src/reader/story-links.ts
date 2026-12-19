import { Overlayer, type Rect } from "foliate-js/overlayer.js";
import type { View } from "foliate-js/view.js";
import { item, itemURL, load } from "../api";
import { href, navigate } from "../router";

function storyLink(url: string, label: string, writingMode: string, rects: Rect[]) {
  const link = document.createElementNS("http://www.w3.org/2000/svg", "a");
  link.setAttribute("href", url);
  link.setAttribute("aria-label", label);
  link.style.pointerEvents = "all";
  link.append(
    Overlayer.underline(rects, { color: "var(--link)", writingMode }),
    Overlayer.highlight(rects, { color: "transparent" }),
  );
  link.addEventListener("click", event => {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    navigate(url);
  });
  return link;
}

export async function linkStories(view: View, doc: Document) {
  const mentions = new Map<string, Range[]>();
  for (const node of doc.querySelector("body > div")?.childNodes ?? []) {
    if (node.nodeType !== Node.TEXT_NODE) continue;
    for (const match of (node.nodeValue ?? "").matchAll(/anko(\d+)/g)) {
      const range = doc.createRange();
      range.setStart(node, match.index);
      range.setEnd(node, match.index + match[0].length);
      const id = "yukkuri:" + match[1];
      const ranges = mentions.get(id) ?? [];
      ranges.push(range);
      mentions.set(id, ranges);
    }
  }

  for (const [id, ranges] of mentions) {
    const book = await load(itemURL(id), item).catch(() => null);
    const content = view.renderer.getContents().find(content => content.doc === doc);
    if (!content || !view.isConnected) return;
    if (book?.id !== id) continue;
    const { writingMode } = getComputedStyle(doc.body);
    ranges.forEach((range, i) => {
      content.overlayer.add(`${id}:${i}`, range, rects => storyLink(href.read(id), range.toString(), writingMode, rects));
    });
  }
}
