import { useSyncExternalStore } from "preact/compat";
import * as v from "valibot";

const kinds = ["reading", "bookmark", "shelf", "rule"] as const;
type Kind = typeof kinds[number];
const change = v.object({
  kind: v.picklist(kinds), id: v.string(), updated_at: v.string(), deleted: v.optional(v.boolean()), value: v.optional(v.unknown()),
});
const entry = v.object({ ...change.entries, pending: v.optional(v.boolean()) });
type Entry = v.InferOutput<typeof entry>;
const page = v.object({ current_writer_id: v.string(), cursor: v.number(), changes: v.array(change) });
const results = v.array(v.object({ current: change }));
const keyOf = (c: Pick<Entry, "kind" | "id">) => c.kind + ":" + c.id;

export function local(key: string) {
  try { return localStorage.getItem(key); } catch { return null; }
}

export function localKeys() {
  try { return Object.keys(localStorage); } catch { return []; }
}

function save(key: string, value: string) {
  try { localStorage.setItem(key, value); return true; } catch { return false; }
}

export function syncLibrary<T>(project: (entries: Iterable<Entry>) => T, migrate: (put: typeof update) => void) {
  const records = new Map<string, Entry>();
  const pending = new Map<string, Entry>();
  const listeners = new Set<() => void>();
  let writer = "";
  let prefix = "";
  const lastOwner = local("bookshelf.library.owner");
  const cursorKey = (owner: string) => "bookshelf.cursor." + owner;
  let cursor = lastOwner ? Number(local(cursorKey(lastOwner))) || 0 : 0;
  let cacheComplete = true;
  let changed = false;
  let ready = false;
  let failed = 0;
  let snapshot = project(records.values());
  const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
  };
  function publish() {
    if (changed) snapshot = project(records.values());
    changed = false;
    listeners.forEach(listener => listener());
  }
  function remember(c: Entry) {
    const key = keyOf(c);
    changed = true;
    records.set(key, c);
    if (c.pending) pending.set(key, c);
    else pending.delete(key);
  }
  function write(c: Entry) {
    remember(c);
    const saved = save(prefix + keyOf(c), JSON.stringify(c));
    if (!saved) {
      cacheComplete = false;
      save(cursorKey(writer), "0");
    }
    return saved;
  }
  function restore(key: string) {
    const raw = local(key);
    if (!raw) return;
    try {
      const c = v.parse(entry, JSON.parse(raw));
      if (prefix + keyOf(c) === key) remember(c);
    } catch {
      return;
    }
  }
  function update(kind: Kind, id: string, value?: unknown, date?: string) {
    const previous = records.get(keyOf({ kind, id }));
    if (date && previous) return true;
    const ms = previous ? Date.parse(previous.updated_at) : 0;
    const now = Date.now();
    const updated_at = date || new Date(ms === now || previous?.pending && ms > now ? ms + 1 : now).toISOString();
    return write({ kind, id, updated_at, pending: true, ...(value === undefined ? { deleted: true } : { value }) });
  }
  function start(owner: string) {
    writer = owner;
    prefix = `bookshelf.library.${encodeURIComponent(owner)}:`;
    for (const key of localKeys()) if (key.startsWith(prefix)) restore(key);
    if (!local("bookshelf.library.migrated")) {
      let stored = true;
      migrate((...args) => {
        const ok = update(...args);
        stored &&= ok;
        return ok;
      });
      if (stored) save("bookshelf.library.migrated", owner);
    }
    save("bookshelf.library.owner", owner);
    addEventListener("storage", event => {
      if (!event.key?.startsWith(prefix)) return;
      restore(event.key);
      publish();
    });
  }

  async function send(batch: Entry[]) {
    const response = await fetch("/api/library/changes", {
      method: "POST", headers: { "Content-Type": "application/json", "X-Library-Writer": encodeURIComponent(writer) },
      body: JSON.stringify(batch.map(({ pending, ...c }) => c)), signal: AbortSignal.timeout(15000),
    });
    if (response.status === 400 || response.status === 413) {
      if (batch.length > 1) {
        const half = Math.floor(batch.length / 2);
        await send(batch.slice(0, half));
        await send(batch.slice(half));
      }
      return;
    }
    if (!response.ok) throw new Error("送信できませんでした");
    const replies = v.parse(results, await response.json());
    replies.forEach(({ current }, i) => {
      const key = keyOf(current);
      if (pending.get(key) !== batch[i]) return;
      if (cacheComplete) restore(prefix + key);
      if (pending.get(key)?.updated_at === batch[i].updated_at) write(current);
    });
  }

  async function pull() {
    const response = await fetch(`/api/library?since=${cursor}`, { signal: AbortSignal.timeout(15000) });
    if (!response.ok) {
      if (response.status === 401 || response.status === 403) return;
      throw new Error("取得できませんでした");
    }
    const data = v.parse(page, await response.json());
    if (!writer) {
      start(data.current_writer_id);
      if (cursor && lastOwner !== writer) {
        cursor = 0;
        await pull();
        return;
      }
    }
    if (data.current_writer_id !== writer) {
      location.reload();
      return;
    }
    for (const c of data.changes) {
      const key = keyOf(c);
      if (cacheComplete && !pending.has(key)) restore(prefix + key);
      if (!pending.has(key) && records.get(key)?.updated_at !== c.updated_at) write(c);
    }
    cursor = data.cursor;
    if (cacheComplete) save(cursorKey(writer), String(cursor));
  }

  let running = false;
  let refresh = false;
  let dirty = false;
  async function sync(read = true) {
    refresh ||= read;
    dirty = true;
    if (running) return;
    running = true;
    try {
      while (dirty) {
        dirty = false;
        if (refresh) {
          refresh = false;
          try { await pull(); } catch {
            if (!writer && lastOwner) start(lastOwner);
          }
          ready = !!writer;
          publish();
        }
        const batch = Array.from(pending.values());
        for (let i = 0; i < batch.length; i += 64) await send(batch.slice(i, i + 64));
      }
    } catch {
      if (dirty) queueMicrotask(() => { void sync(false); });
    } finally {
      running = false;
      failed = pending.size;
      publish();
    }
  }
  const retry = () => { void sync(); };
  addEventListener("online", retry);
  document.addEventListener("visibilitychange", () => { if (!document.hidden) retry(); });
  retry();
  return {
    get: () => snapshot,
    use: () => useSyncExternalStore(subscribe, () => snapshot),
    useReady: () => useSyncExternalStore(subscribe, () => ready),
    useFailed: () => useSyncExternalStore(subscribe, () => failed),
    retry,
    put(kind: Kind, id: string, value?: unknown) {
      update(kind, id, value);
      publish();
      void sync(false);
    },
  };
}
