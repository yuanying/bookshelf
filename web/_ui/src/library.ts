import { useEffect, useState } from "preact/hooks";
import * as v from "valibot";
import { collections, type Hit } from "./api";
import { rule, type Rule } from "./rules";

const locator = v.object({ cfi: v.string(), fraction: v.number(), label: v.string() });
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

const shelves = stored<Shelf[]>("bookshelf.shelves.v1", v.array(shelf), []);
const rules = stored<Rule[]>("bookshelf.rules.v1", v.array(rule), []);
export const useRules = rules.use;

export function saveRule(fields: Omit<Rule, "id">, id: string = newID()) {
  const next = { ...fields, id };
  const list = rules.get();
  rules.set(list.some(item => item.id === id)
    ? list.map(item => item.id === id ? next : item)
    : [...list, next]);
  return id;
}

export function deleteRule(id: string) {
  rules.set(rules.get().filter(item => item.id !== id));
}

const prefix = "bookshelf.reading.";
const readings: Record<string, Reading> = Object.create(null);

function restore(key: string, value: string | null) {
  const id = key.slice(prefix.length);
  try {
    const record = value && v.parse(reading, JSON.parse(value));
    if (record && record.book.id === id) readings[id] = record;
    else delete readings[id];
  } catch {
    delete readings[id];
  }
}

try {
  for (const key of Object.keys(localStorage)) {
    if (key.startsWith(prefix)) restore(key, localStorage.getItem(key));
  }
} catch {
  // Storage can be disabled even for same-origin pages.
}
addEventListener("storage", event => {
  if (!event.key?.startsWith(prefix)) return;
  restore(event.key, event.newValue);
  dispatchEvent(new Event("bookshelf:reading"));
});

export function useLibrary(): Library {
  const [, refresh] = useState(0);
  useEffect(() => {
    const update = () => refresh(n => n + 1);
    addEventListener("bookshelf:reading", update);
    return () => removeEventListener("bookshelf:reading", update);
  }, []);
  return { readings, shelves: shelves.use() };
}

function changeReading(book: Brief | string, edit: (record: Reading) => void) {
  const brief = typeof book === "string" ? readings[book]?.book : book;
  if (!brief) return;
  const id = brief.id;
  const record: Reading = readings[id] ? structuredClone(readings[id]) : { book: brief, bookmarks: [] };
  record.book = brief;
  edit(record);
  readings[id] = record;
  try {
    localStorage.setItem(prefix + id, JSON.stringify(record));
  } catch {
    // Keep reading in memory when storage is full.
  }
  dispatchEvent(new Event("bookshelf:reading"));
}

function changeShelves(edit: (draft: Shelf[]) => void) {
  const draft = structuredClone(shelves.get());
  edit(draft);
  shelves.set(draft);
}

const now = () => new Date().toISOString();
const newID = () => crypto.randomUUID?.() ?? String(Date.now()) + Math.random().toString(36).slice(2);

/** Opening a book puts it on the "reading" pile unless the owner already finished it. */
export function opened(book: Brief) {
  changeReading(book, record => {
    record.opened = now();
    if (record.status !== "finished") record.status = "reading";
  });
}

export function moved(book: Brief, last: Locator) {
  changeReading(book, record => { record.last = last; });
}

export function setStatus(book: Brief, status: Status | undefined) {
  changeReading(book, record => {
    record.status = status;
    record.finished = status === "finished" ? now() : undefined;
  });
}

export function addBookmark(book: Brief, at: Locator, excerpt: string) {
  const mark: Bookmark = { ...at, id: newID(), name: at.label, note: "", excerpt, created: now() };
  changeReading(book, record => { record.bookmarks.push(mark); });
  return mark;
}

export function editBookmark(bookID: string, id: string, fields: Partial<Pick<Bookmark, "name" | "note">>) {
  changeReading(bookID, record => {
    const mark = record.bookmarks.find(mark => mark.id === id);
    if (mark) Object.assign(mark, fields);
  });
}

export function removeBookmark(bookID: string, id: string) {
  changeReading(bookID, record => {
    record.bookmarks = record.bookmarks.filter(mark => mark.id !== id);
  });
}

export function createShelf(name: string) {
  const created: Shelf = { id: newID(), name, note: "", books: [], created: now() };
  changeShelves(draft => { draft.push(created); });
  return created;
}

export function editShelf(id: string, fields: Partial<Pick<Shelf, "name" | "note">>) {
  changeShelves(draft => {
    const target = draft.find(shelf => shelf.id === id);
    if (target) Object.assign(target, fields);
  });
}

export function deleteShelf(id: string) {
  shelves.set(shelves.get().filter(shelf => shelf.id !== id));
}

export function toggleShelfBook(id: string, book: Brief) {
  changeShelves(draft => {
    const target = draft.find(shelf => shelf.id === id);
    if (!target) return;
    const without = target.books.filter(other => other.id !== book.id);
    target.books = without.length === target.books.length ? [...without, book] : without;
  });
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
