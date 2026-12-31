import { useEffect, useState } from "preact/hooks";
import * as v from "valibot";

export const collections = ["kindle", "narou", "yukkuri", "works"] as const;
export type Collection = typeof collections[number];
export const collectionNames: Record<Collection, string> = {
  kindle: "Kindle", narou: "なろう", yukkuri: "ゆっくり", works: "住人の作品",
};
const file = v.object({ format: v.picklist(["epub", "mobi"]), url: v.string() });
export const audience = v.picklist(["owner", "chosen", "house"]);
const hit = v.object({
  audience: v.optional(audience),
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
export const page = v.object({ works_error: v.optional(v.string()), backup_error: v.optional(v.string()), yukkuri_error: v.optional(v.string()), items: v.array(hit), next_cursor: v.optional(v.string()) });
export type Page = v.InferOutput<typeof page>;
export const item = v.object({
  ...hit.entries,
  version: v.optional(v.number()),
  theme: v.optional(v.string()),
  contest: v.optional(v.string()),
  series: v.optional(v.string()),
  publisher: v.optional(v.string()),
  synopsis: v.optional(v.string()),
  sub: v.optional(v.string()),
  size: v.optional(v.string()),
  parts: v.optional(v.array(v.object({ id: v.string(), title: v.string(), epub_href: v.optional(v.string()) }))),
});
export type Item = v.InferOutput<typeof item>;
export const review = v.object({
  audience: v.optional(audience),
  review_id: v.optional(v.string()),
  version: v.optional(v.number()),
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

/** The original EPUB or a generated story. The reader pins a work to its edition. */
export function readableURL(book: Hit) {
  return book.files?.find(file => file.format === "epub")?.url ?? null;
}

class ApiError extends Error {}
export class AudienceChanged extends ApiError {}

export async function request(url: string, options?: RequestInit) {
  const response = await fetch(url, options);
  if (response.ok) return response;
  switch (response.status) {
    case 400:
      if (url.startsWith("/api/works/")) throw new ApiError("感想・引用の内容と長さ、点数の範囲を確認してください。");
      throw new ApiError(options?.method === "PUT"
        ? "感想は空白だけにせず、64 KiB 以内で入力してください。"
        : "検索条件を確認してください。");
    case 401: throw new ApiError("認証が必要です。ログインしてから開き直してください。");
    case 404: throw new ApiError("本が見つかりません。");
    case 409:
      if (url.startsWith("/api/works/")) throw new AudienceChanged();
      throw new ApiError("すでに索引を読み直しています。");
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

// A handoff or withdrawal can change which edition is readable between screens.
function cacheable(url: string) {
  if (url.startsWith("/api/search?")) {
    const collection = new URLSearchParams(url.split("?")[1]).get("collection");
    return collection && collection !== "works";
  }
  if (url.startsWith("/api/items/")) return !url.startsWith("/api/items/works%3A");
  return url.startsWith("/api/authors?");
}

export function useRequest<T>(url: string | null, schema: v.GenericSchema<unknown, T>, revision = 0) {
  const initial = (): Resource<T> => url && answers.has(url)
    ? { kind: "ready", data: answers.get(url) as T } : { kind: "loading" };
  const [state, setState] = useState<{ url: string | null; revision: number; resource: Resource<T> }>(() => ({ url, revision, resource: initial() }));
  useEffect(() => {
    if (!url) return;
    const controller = new AbortController();
    const { signal } = controller;
    load(url, schema, signal)
      .then(data => {
        if (cacheable(url)) answers.set(url, data);
        if (!signal.aborted) setState({ url, revision, resource: { kind: "ready", data } });
      })
      .catch(error => {
        if (!signal.aborted) setState({ url, revision, resource: { kind: "error", message: message(error) } });
      });
    return () => controller.abort();
  }, [url, schema, revision]);
  return state.url === url && state.revision === revision ? state.resource : initial();
}

export function formatDate(date: string) {
  return new Date(date).toLocaleDateString("ja-JP", { timeZone: "Asia/Tokyo" });
}
