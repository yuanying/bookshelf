type Selection = { top: number } | { from: number; to: number };

export function bundleHref(search: URLSearchParams, selection: Selection) {
  const query = new URLSearchParams(search);
  query.delete("cursor");
  const from = "top" in selection ? 1 : selection.from;
  const to = "top" in selection ? selection.top : selection.to;
  if (!Number.isSafeInteger(from) || !Number.isSafeInteger(to) || from < 1 || to < from || to - from >= 500) {
    return null;
  }
  if ("top" in selection) {
    query.set("limit", String(to));
  } else {
    query.set("rank_from", String(from));
    query.set("rank_to", String(to));
  }
  return "/files/bundle.epub?" + query;
}
