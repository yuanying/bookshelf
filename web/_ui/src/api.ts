import { useEffect, useState } from "preact/hooks";
import * as v from "valibot";

export const collections = ["kindle", "narou", "yukkuri", "tech", "comics"] as const;
export type Collection = typeof collections[number];
export const collectionNames: Record<Collection, string> = {
  kindle: "Kindle", narou: "なろう", yukkuri: "ゆっくり", tech: "技術書", comics: "コミック",
};
const file = v.object({ format: v.picklist(["epub", "mobi", "pdf", "zip"]) });
const hit = v.object({
  id: v.string(),
  collection: v.picklist(collections),
  title: v.string(),
  authors: v.nullable(v.array(v.string())),
  date: v.nullable(v.string()),
  rating: v.nullable(v.number()),
  tags: v.optional(v.nullable(v.array(v.string()))),
  files: v.nullable(v.array(file)),
  cover: v.optional(v.string()),
});
export type Hit = v.InferOutput<typeof hit>;
export const page = v.object({ items: v.array(hit), next_cursor: v.optional(v.string()) });
export type Page = v.InferOutput<typeof page>;
export const item = v.object({
  ...hit.entries,
  publisher: v.optional(v.string()),
  synopsis: v.optional(v.string()),
  sub: v.optional(v.string()),
  size: v.optional(v.string()),
  parts: v.optional(v.array(v.object({ title: v.string() }))),
});
export type Item = v.InferOutput<typeof item>;
export const review = v.object({
  item_id: v.string(),
  writer_id: v.string(),
  body: v.string(),
  updated_at: v.string(),
});
export const reviewList = v.object({
  current_writer_id: v.string(),
  reviews: v.array(v.object({ ...review.entries, item_missing: v.boolean() })),
});
export type ReviewList = v.InferOutput<typeof reviewList>;
export const scan = v.object({ updated: v.number(), removed: v.number() });
export const authorList = v.object({
  authors: v.array(v.object({
    name: v.string(), count: v.number(), rating: v.nullable(v.number()), latest: v.nullable(v.string()),
  })),
});

/** Covers are served shrunk to these widths. The original is about 1 MB a book. */
export function coverURL(id: string, width: 160 | 320 | 640) {
  return itemURL(id) + "/cover?w=" + width;
}

export function itemURL(id: string) {
  return "/api/items/" + encodeURIComponent(id);
}

/** The EPUB the reader opens: the original, or one yukkuri story bound as a book. */
export function readableURL(book: Hit) {
  if (book.collection === "yukkuri") return itemURL(book.id) + "/story.epub";
  if (book.collection === "tech" || book.collection === "comics") return null;
  return book.files?.some(file => file.format === "epub") ? itemURL(book.id) + "/download?format=epub" : null;
}

class ApiError extends Error {}

export async function request(url: string, options?: RequestInit) {
  const response = await fetch(url, options);
  if (response.ok) return response;
  switch (response.status) {
    case 400: throw new ApiError(options?.method === "PUT"
      ? "感想は空白だけにせず、64 KiB 以内で入力してください。"
      : "検索条件を確認してください。");
    case 401: throw new ApiError("認証が必要です。ログインしてから開き直してください。");
    case 404: throw new ApiError("本が見つかりません。");
    case 409: throw new ApiError("すでに索引を読み直しています。");
    default: throw new ApiError("本棚に接続できません。時間をおいてもう一度お試しください。");
  }
}

export function message(error: unknown) {
  return error instanceof ApiError
    ? error.message
    : "本棚から応答を取得できませんでした。もう一度お試しください。";
}

export async function load<T>(url: string, schema: v.GenericSchema<unknown, T>, signal?: AbortSignal) {
  const response = await request(url, { signal });
  return v.parse(schema, await response.json());
}

/** Every item of the collections small enough to hold in the page, which excludes yukkuri. */
export async function loadAll(collection: Collection, signal?: AbortSignal) {
  const items: Hit[] = [];
  let cursor: string | undefined;
  do {
    const query = new URLSearchParams({ collection, limit: "100" });
    if (cursor) query.set("cursor", cursor);
    const result = await load("/api/search?" + query, page, signal);
    items.push(...result.items);
    cursor = result.next_cursor;
  } while (cursor);
  return items;
}

type Resource<T> = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; data: T };

// Going back to a list shows the last answer at once, then refreshes it.
const answers = new Map<string, unknown>();

export function forget(prefix: string) {
  for (const url of answers.keys()) if (url.startsWith(prefix)) answers.delete(url);
}

export function useRequest<T>(url: string | null, schema: v.GenericSchema<unknown, T>) {
  const initial = (): Resource<T> => url && answers.has(url)
    ? { kind: "ready", data: answers.get(url) as T } : { kind: "loading" };
  const [state, setState] = useState<{ url: string | null; resource: Resource<T> }>(() => ({ url, resource: initial() }));
  useEffect(() => {
    if (!url) return;
    const controller = new AbortController();
    const { signal } = controller;
    load(url, schema, signal)
      .then(data => {
        answers.set(url, data);
        if (!signal.aborted) setState({ url, resource: { kind: "ready", data } });
      })
      .catch(error => {
        if (!signal.aborted) setState({ url, resource: { kind: "error", message: message(error) } });
      });
    return () => controller.abort();
  }, [url, schema]);
  return state.url === url ? state.resource : initial();
}

export function formatDate(date: string) {
  return new Date(date).toLocaleDateString("ja-JP", { timeZone: "Asia/Tokyo" });
}
