import { useEffect, useMemo, useState } from "preact/hooks";
import { collections, loadAll, message, type Hit } from "./api";
import { useRules } from "./library";
import { groupBooks } from "./rules";

let pending: Promise<Hit[]> | null = null;

function fetchBooks() {
  return pending ??= Promise.all(collections.filter(name => name !== "yukkuri").map(name => loadAll(name)))
    .then(lists => lists.flat())
    .catch(error => {
      pending = null;
      throw error;
    });
}

export function forgetBooks() {
  pending = null;
}

export function useBooks(revision = 0) {
  const rules = useRules();
  const [{ all, error }, setState] = useState<{ all?: Hit[]; error?: string }>({});
  useEffect(() => {
    let current = true;
    fetchBooks().then(all => { if (current) setState({ all }); },
      error => { if (current) setState({ error: message(error) }); });
    return () => { current = false; };
  }, [revision]);
  const books = useMemo(() => all && groupBooks(all, rules), [all, rules]);
  return { books, error };
}
