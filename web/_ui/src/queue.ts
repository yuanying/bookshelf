import * as v from "valibot";
import { load, page, type Hit } from "./api";

// The list a story was opened from decides which stories come before and after it.
const queue = v.object({
  search: v.string(),
  books: v.array(v.object({ id: v.string(), title: v.string() })),
  next: v.optional(v.string()),
});
type Queue = v.InferOutput<typeof queue>;
const key = "bookshelf.queue";

export function rememberQueue(search: URLSearchParams, books: Hit[], next?: string) {
  const value: Queue = { search: search.toString(), books: books.map(({ id, title }) => ({ id, title })), next };
  try {
    sessionStorage.setItem(key, JSON.stringify(value));
  } catch {
    // Without session storage the reader falls back to the author's stories.
  }
}

function saved(): Queue | null {
  try {
    return v.parse(queue, JSON.parse(sessionStorage.getItem(key) ?? "null"));
  } catch {
    return null;
  }
}

export type Neighbors = { prev?: { id: string; title: string }; next?: { id: string; title: string }; position: string };

export async function neighbors(book: Hit, signal: AbortSignal): Promise<Neighbors | null> {
  let list = saved();
  if (!list?.books.some(other => other.id === book.id)) {
    const author = book.authors?.[0];
    if (!author) return null;
    const search = new URLSearchParams({ collection: book.collection, author, sort: "date" });
    const first = await load(`/api/search?${search}&limit=100`, page, signal);
    list = { search: search.toString(), books: first.items.map(({ id, title }) => ({ id, title })), next: first.next_cursor };
    // The search returns the newest first. A whole list is read in the order it was posted.
    if (!list.next) list.books.reverse();
    if (!list.books.some(other => other.id === book.id)) return null;
  }
  let index = list.books.findIndex(other => other.id === book.id);
  if (index === list.books.length - 1 && list.next) {
    const more = await load(`/api/search?${list.search}&limit=100&cursor=${encodeURIComponent(list.next)}`, page, signal);
    list = { ...list, books: [...list.books, ...more.items.map(({ id, title }) => ({ id, title }))], next: more.next_cursor };
    try {
      sessionStorage.setItem(key, JSON.stringify(list));
    } catch {
      // The longer list is rebuilt on the next story.
    }
    index = list.books.findIndex(other => other.id === book.id);
  }
  return {
    prev: list.books[index - 1],
    next: list.books[index + 1],
    position: `${index + 1} / ${list.books.length}${list.next ? "+" : ""}`,
  };
}
