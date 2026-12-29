import { useEffect, useState } from "preact/hooks";

// Every screen lives at "/" and is chosen by the query, so the Go file server needs no fallback route.
export type Route =
  | { page: "shelf"; search: URLSearchParams }
  | { page: "item"; id: string }
  | { page: "read"; id: string; version?: number; review?: string; at: string | null }
  | { page: "collections"; rule: string | null; series: string | null; shelf: string | null; status: string | null }
  | { page: "reviews"; missing: boolean };

const filters = ["collection", "query", "author", "date_from", "date_to", "min_rating", "sort"];

export function parseRoute(params: URLSearchParams): Route {
  const item = params.get("item"), read = params.get("read"), view = params.get("view");
  if (read) return { page: "read", id: read, at: params.get("at"), version: Number(params.get("version")) || undefined, review: params.get("review") ?? undefined };
  if (item) return { page: "item", id: item };
  if (view === "collections") {
    return { page: "collections", rule: params.get("rule"), series: params.get("series"), shelf: params.get("shelf"), status: params.get("status") };
  }
  if (view === "reviews" || params.has("missing")) return { page: "reviews", missing: params.has("missing") };
  const search = new URLSearchParams();
  for (const name of filters) {
    const value = params.get(name);
    if (value) search.set(name, value);
  }
  return { page: "shelf", search };
}

export const href = {
  shelf: (search?: URLSearchParams | Record<string, string>) => {
    const query = new URLSearchParams(search).toString();
    return query ? "/?" + query : "/";
  },
  item: (id: string) => "/?item=" + encodeURIComponent(id),
  read: (id: string, at?: string) => "/?read=" + encodeURIComponent(id) + (at ? "&at=" + encodeURIComponent(at) : ""),
  edition: (id: string, version: number, review?: string) =>
    "/?" + new URLSearchParams({ read: id, version: String(version), ...(review ? { review } : {}) }),
  collections: (part?: { rule?: string; series?: string; shelf?: string; status?: string }) =>
    "/?" + new URLSearchParams({ view: "collections", ...part }),
  reviews: (missing = false) => missing ? "/?missing" : "/?view=reviews",
};

const changed = "bookshelf:navigate";

export function navigate(to: string, options?: { replace?: boolean }) {
  if (options?.replace) history.replaceState(history.state, "", to);
  else history.pushState({ within: true }, "", to);
  dispatchEvent(new Event(changed));
}

/** Returns to the screen the visitor came from, or to `fallback` when this page was opened directly. */
export function goBack(fallback: string) {
  if (history.state?.within) history.back();
  else navigate(fallback, { replace: true });
}

export function useRoute() {
  const [route, setRoute] = useState(() => parseRoute(new URLSearchParams(location.search)));
  useEffect(() => {
    const update = () => setRoute(parseRoute(new URLSearchParams(location.search)));
    const follow = (event: MouseEvent) => {
      if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      const link = event.target instanceof Element ? event.target.closest("a") : null;
      if (!link || link.target || link.hasAttribute("download") || link.origin !== location.origin || link.pathname !== "/") return;
      event.preventDefault();
      if (link.href !== location.href) {
        navigate(link.href);
        if (!link.hash) scrollTo(0, 0);
      }
    };
    addEventListener("popstate", update);
    addEventListener(changed, update);
    addEventListener("click", follow);
    return () => {
      removeEventListener("popstate", update);
      removeEventListener(changed, update);
      removeEventListener("click", follow);
    };
  }, []);
  return route;
}
