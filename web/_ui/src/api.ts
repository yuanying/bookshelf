import { useEffect, useState } from "preact/hooks";
import * as v from "valibot";

export const collections = ["kindle", "tech", "narou", "yukkuri", "comics"] as const;
const file = v.object({ format: v.picklist(["epub", "mobi", "pdf", "zip"]) });
const hit = v.object({
  id: v.string(),
  collection: v.picklist(collections),
  title: v.string(),
  authors: v.nullable(v.array(v.string())),
  date: v.nullable(v.string()),
  rating: v.nullable(v.number()),
  files: v.nullable(v.array(file)),
});
export type Hit = v.InferOutput<typeof hit>;
export const page = v.object({ items: v.array(hit), next_cursor: v.optional(v.string()) });
export const item = v.object({
  ...hit.entries,
  publisher: v.optional(v.string()),
  synopsis: v.optional(v.string()),
  sub: v.optional(v.string()),
  tags: v.optional(v.array(v.string())),
  parts: v.optional(v.array(v.object({ title: v.string() }))),
});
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

export function itemURL(id: string) {
  return "/api/items/" + encodeURIComponent(id);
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

type Resource<T> = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; data: T };

export function useRequest<T>(url: string, schema: v.GenericSchema<unknown, T>) {
  const [state, setState] = useState<Resource<T>>({ kind: "loading" });
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setState({ kind: "loading" });
    request(url, { signal })
      .then(response => response.json())
      .then(json => v.parse(schema, json))
      .then(data => { if (!signal.aborted) setState({ kind: "ready", data }); })
      .catch(error => { if (!signal.aborted) setState({ kind: "error", message: message(error) }); });
    return () => controller.abort();
  }, [url, schema]);
  return state;
}
