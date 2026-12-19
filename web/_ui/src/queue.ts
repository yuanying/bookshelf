import * as v from "valibot";
import { itemURL, load, type Hit } from "./api";
import { href } from "./router";

const link = v.object({ id: v.string(), title: v.string() });
const result = v.object({
  prev: v.optional(link), next: v.optional(link), position: v.number(), total: v.number(),
});
export type Neighbors = v.InferOutput<typeof result>;

function currentQueue() {
  return new URLSearchParams(location.search).get("queue");
}

export function storyHref(id: string, search = currentQueue()) {
  return href.read(id) + (search === null ? "" : "&queue=" + encodeURIComponent(search));
}

export async function neighbors(book: Hit, signal: AbortSignal): Promise<Neighbors | null> {
  const search = currentQueue();
  const url = itemURL(book.id) + "/neighbors?";
  if (search !== null) return load(url + search, result, signal);
  const author = book.authors?.[0];
  if (!author) return null;
  // Direct links follow the author's posting order, oldest first.
  const query = new URLSearchParams({ author, sort: "date" });
  const { prev, next, position, total } = await load(url + query, result, signal);
  return { prev: next, next: prev, position: total - position + 1, total };
}
