import { useEffect, useState } from "preact/hooks";
import { collections, loadAll, message, type Hit } from "./api";
import { detectSeries, type Series } from "./series";

// Series are inferred in the page, so it holds every book except the yukkuri
// stories: a few hundred items against twelve thousand.
export type Books = { all: Hit[]; series: Series<Hit>[]; seriesOf: Map<string, Series<Hit>> };

let pending: Promise<Books> | null = null;

function fetchBooks() {
  return pending ??= Promise.all(collections.filter(name => name !== "yukkuri").map(name => loadAll(name)))
    .then(lists => {
      const all = lists.flat();
      const series = detectSeries(all);
      const seriesOf = new Map(series.flatMap(found => found.volumes.map(volume => [volume.id, found] as const)));
      return { all, series, seriesOf };
    })
    .catch(error => {
      pending = null;
      throw error;
    });
}

export function forgetBooks() {
  pending = null;
}

export function useBooks(revision = 0) {
  const [state, setState] = useState<{ books?: Books; error?: string }>({});
  useEffect(() => {
    let current = true;
    fetchBooks().then(books => { if (current) setState({ books }); },
      error => { if (current) setState({ error: message(error) }); });
    return () => { current = false; };
  }, [revision]);
  return state;
}
