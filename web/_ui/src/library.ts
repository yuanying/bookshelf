import { useEffect, useState } from "preact/hooks";
import * as v from "valibot";
import { collections, type Hit } from "./api";
import { local, localKeys, syncLibrary } from "./library-sync";
import { rule, type Rule } from "./rules";

const locator = v.object({ version: v.optional(v.number()), cfi: v.string(), fraction: v.number(), label: v.string() });
export type Locator = v.InferOutput<typeof locator>;
const bookmark = v.object({
  ...locator.entries, id: v.string(), name: v.string(), note: v.string(), excerpt: v.string(), created: v.string(),
});
export type Bookmark = v.InferOutput<typeof bookmark>;
export const statuses = ["want", "reading", "finished"] as const;
export type Status = typeof statuses[number];
export const statusNames: Record<Status, string> = { want: "あとで読む", reading: "読書中", finished: "読了" };
const brief = v.object({
  id: v.string(), collection: v.picklist(collections), title: v.string(), authors: v.array(v.string()),
  cover: v.optional(v.boolean()),
});
export type Brief = v.InferOutput<typeof brief>;
const reading = v.object({
  book: brief,
  status: v.optional(v.picklist(statuses)),
  last: v.optional(locator),
  opened: v.optional(v.string()),
  finished: v.optional(v.string()),
  bookmarks: v.array(bookmark),
});
export type Reading = v.InferOutput<typeof reading>;
const shelf = v.object({ id: v.string(), name: v.string(), note: v.string(), books: v.array(brief), created: v.string() });
export type Shelf = v.InferOutput<typeof shelf>;
export type Library = { readings: Record<string, Reading>; shelves: Shelf[] };

export function toBrief(book: Hit): Brief {
  return { id: book.id, collection: book.collection, title: book.title, authors: book.authors ?? [], cover: Boolean(book.cover) };
}

function stored<T>(key: string, schema: v.GenericSchema<unknown, T>, fallback: T) {
  let value = fallback;
  const listeners = new Set<() => void>();
  const read = () => {
    try {
      const saved = localStorage.getItem(key);
      value = saved ? v.parse(schema, JSON.parse(saved)) : fallback;
    } catch {
      value = fallback;
    }
  };
  read();
  addEventListener("storage", event => {
    if (event.key !== key) return;
    read();
    listeners.forEach(listener => listener());
  });
  return {
    get: () => value,
    set(next: T) {
      value = next;
      try {
        localStorage.setItem(key, JSON.stringify(next));
      } catch {
        // A browser that refuses storage still keeps the value for this visit.
      }
      listeners.forEach(listener => listener());
    },
    use() {
      const [, refresh] = useState(0);
      useEffect(() => {
        const listener = () => refresh(n => n + 1);
        listeners.add(listener);
        return () => { listeners.delete(listener); };
      }, []);
      return value;
    },
  };
}

const now = () => new Date().toISOString();
const newID = () => crypto.randomUUID?.() ?? String(Date.now()) + Math.random().toString(36).slice(2);
const marked = v.object({ ...bookmark.entries, book: brief });

function legacy<T>(key: string, schema: v.GenericSchema<unknown, T>) {
  try { return v.parse(schema, JSON.parse(local(key) ?? "null")); } catch { return undefined; }
}

export const librarySync = syncLibrary(entries => {
  const readings: Record<string, Reading> = Object.create(null);
  const shelves: Shelf[] = [];
  const rules: Rule[] = [];
  for (const { kind, id, value, deleted } of entries) {
    if (deleted) continue;
    switch (kind) {
      case "reading": {
        const record = v.safeParse(reading, { ...value as object, bookmarks: readings[id]?.bookmarks ?? [] });
        if (record.success) readings[id] = record.output;
        break;
      }
      case "bookmark": {
        const mark = v.safeParse(marked, value);
        if (!mark.success) break;
        const { book, ...rest } = mark.output;
        const record = readings[book.id] ??= { book, bookmarks: [] };
        record.bookmarks.push(rest);
        break;
      }
      case "shelf": {
        const result = v.safeParse(shelf, value);
        if (result.success) shelves.push(result.output);
        break;
      }
      case "rule": {
        const result = v.safeParse(rule, value);
        if (result.success) rules.push(result.output);
        break;
      }
    }
  }
  return { readings, shelves, rules };
}, put => {
  const migrated = now();
  const prefix = "bookshelf.reading.";
  for (const key of localKeys()) {
    if (!key.startsWith(prefix)) continue;
    const record = legacy(key, reading);
    if (!record || key !== prefix + record.book.id) continue;
    const { bookmarks, ...state } = record;
    put("reading", state.book.id, state, [state.opened, state.finished].filter(Boolean).sort().at(-1) || migrated);
    for (const mark of bookmarks) put("bookmark", mark.id, { ...mark, book: state.book }, mark.created || migrated);
  }
  for (const item of legacy("bookshelf.shelves.v1", v.array(shelf)) ?? []) put("shelf", item.id, item, item.created || migrated);
  for (const item of legacy("bookshelf.rules.v1", v.array(rule)) ?? []) put("rule", item.id, item, migrated);
});

export function useLibrary(): Library { return librarySync.use(); }
export function useRules() { return librarySync.use().rules; }

export function saveRule(fields: Omit<Rule, "id">, id: string = newID()) {
  librarySync.put("rule", id, { ...fields, id });
  return id;
}

export function deleteRule(id: string) {
  librarySync.put("rule", id);
}

function changeReading(book: Brief, fields: Partial<Omit<Reading, "book" | "bookmarks">>) {
  const { bookmarks, ...state } = librarySync.get().readings[book.id] ?? {};
  librarySync.put("reading", book.id, { ...state, book, ...fields });
}

export function opened(book: Brief) {
  const finished = librarySync.get().readings[book.id]?.status === "finished";
  changeReading(book, { opened: now(), status: finished ? "finished" : "reading" });
}

export function moved(book: Brief, last: Locator) {
  changeReading(book, { last });
}

export function setStatus(book: Brief, status: Status | undefined) {
  changeReading(book, { status, finished: status === "finished" ? now() : undefined });
}

export function addBookmark(book: Brief, at: Locator, excerpt: string) {
  const mark: Bookmark = { ...at, id: newID(), name: at.label, note: "", excerpt, created: now() };
  librarySync.put("bookmark", mark.id, { book, ...mark });
  return mark;
}

export function editBookmark(bookID: string, id: string, fields: Partial<Pick<Bookmark, "name" | "note">>) {
  const record = librarySync.get().readings[bookID];
  const mark = record?.bookmarks.find(mark => mark.id === id);
  if (mark) librarySync.put("bookmark", id, { book: record.book, ...mark, ...fields });
}

export function removeBookmark(bookID: string, id: string) {
  if (librarySync.get().readings[bookID]?.bookmarks.some(mark => mark.id === id)) librarySync.put("bookmark", id);
}

export function createShelf(name: string) {
  const created: Shelf = { id: newID(), name, note: "", books: [], created: now() };
  librarySync.put("shelf", created.id, created);
  return created;
}

export function editShelf(id: string, fields: Partial<Pick<Shelf, "name" | "note">>) {
  const target = librarySync.get().shelves.find(item => item.id === id);
  if (target) librarySync.put("shelf", id, { ...target, ...fields });
}

export function deleteShelf(id: string) {
  librarySync.put("shelf", id);
}

export function toggleShelfBook(id: string, book: Brief) {
  const target = librarySync.get().shelves.find(item => item.id === id);
  if (!target) return;
  const without = target.books.filter(other => other.id !== book.id);
  const books = without.length === target.books.length ? [...without, book] : without;
  librarySync.put("shelf", id, { ...target, books });
}

const readerPrefs = v.object({
  writing: v.picklist(["vertical", "horizontal"]),
  flow: v.picklist(["paginated", "scrolled"]),
  font: v.picklist(["mincho", "gothic", "book"]),
  theme: v.picklist(["paper", "white", "sepia", "dark"]),
  size: v.number(),
  leading: v.number(),
  margin: v.picklist(["narrow", "normal", "wide"]),
});
export type ReaderPrefs = v.InferOutput<typeof readerPrefs>;
const prefs = stored<ReaderPrefs>("bookshelf.reader.v1", readerPrefs, {
  writing: "vertical", flow: "paginated", font: "mincho", theme: "paper", size: 18, leading: 1.8, margin: "normal",
});
export const useReaderPrefs = prefs.use;
export function setReaderPrefs(fields: Partial<ReaderPrefs>) {
  prefs.set({ ...prefs.get(), ...fields });
}

/** A review in progress survives closing the reader or the tab. */
export const drafts = {
  get(id: string) {
    try {
      return localStorage.getItem("bookshelf.draft." + id);
    } catch {
      return null;
    }
  },
  set(id: string, body: string | null) {
    try {
      if (body === null) localStorage.removeItem("bookshelf.draft." + id);
      else localStorage.setItem("bookshelf.draft." + id, body);
    } catch {
      // Without storage the draft lives only in the open editor.
    }
  },
};

export function usePreference<T extends string>(key: string, choices: readonly [T, ...T[]]) {
  const [value, setValue] = useState<T>(() => {
    try {
      const saved = localStorage.getItem(key);
      return choices.find(choice => choice === saved) ?? choices[0];
    } catch {
      return choices[0];
    }
  });
  function select(next: T) {
    setValue(next);
    try {
      localStorage.setItem(key, next);
    } catch {
      // 保存を許可しないブラウザでも、この画面では切り替えられる。
    }
  }
  return [value, select] as const;
}
