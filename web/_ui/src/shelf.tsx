import { useState } from "preact/hooks";
import { parse } from "valibot";
import { collections, message, page, request, scan, useRequest, type Hit } from "./api";
import { bundleHref } from "./bundle";

const pageSizes = ["20", "50", "100"] as const;
const views = ["grid", "list"] as const;

function usePreference<T extends string>(key: string, choices: readonly [T, ...T[]]) {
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

export function searchParams(params: URLSearchParams) {
  const search = new URLSearchParams();
  for (const name of ["collection", "query", "author", "date_from", "date_to", "min_rating", "sort", "cursor"]) {
    const value = params.get(name);
    if (value) search.set(name, value);
  }
  return search;
}

export function firstPage(search: URLSearchParams) {
  const params = new URLSearchParams(search);
  params.delete("cursor");
  return params;
}

function collectionHref(search: URLSearchParams, collection: string) {
  const params = firstPage(search);
  if (collection) params.set("collection", collection);
  else params.delete("collection");
  if (collection !== "yukkuri") params.delete("min_rating");
  return "/?" + params;
}

function Filters({ search }: { search: URLSearchParams }) {
  const collection = search.get("collection");
  const [sort, setSort] = useState(search.get("sort") ?? "relevance");
  return (
    <form role="search" className="filters">
      {collection && <input type="hidden" name="collection" value={collection} />}
      <label className="keyword">キーワード
        <input type="search" name="query" placeholder="題・著者・あらすじ・タグ" defaultValue={search.get("query") ?? ""} />
      </label>
      <label>著者<input name="author" placeholder="完全一致" defaultValue={search.get("author") ?? ""} /></label>
      <label>開始日<input name="date_from" type="date" defaultValue={search.get("date_from") ?? ""} /></label>
      <label>終了日<input name="date_to" type="date" defaultValue={search.get("date_to") ?? ""} /></label>
      {collection === "yukkuri" && (
        <label>最低評価<input type="number" min="0" name="min_rating" defaultValue={search.get("min_rating") ?? ""} /></label>
      )}
      <label>並び順
        <select name="sort" value={sort} onChange={e => setSort(e.currentTarget.value)}>
          <option value="relevance">関連度順</option>
          <option value="date">新しい順</option>
          <option value="rating">高評価順</option>
        </select>
      </label>
      <button className="action primary">検索</button>
      <a className="action" href={collectionHref(new URLSearchParams(), collection ?? "")}>クリア</a>
    </form>
  );
}

function Bundle({ search }: { search: URLSearchParams }) {
  const [range, setRange] = useState(false);
  const [top, setTop] = useState("100");
  const [from, setFrom] = useState("1");
  const [to, setTo] = useState("100");
  const href = bundleHref(search, range ? { from: Number(from), to: Number(to) } : { top: Number(top) });
  return (
    <section className="bundle panel" aria-label="まとめ EPUB">
      <label><input type="radio" name="mode" checked={!range} onChange={() => setRange(false)} /> 上位</label>
      {!range && <label><input aria-label="上位件数" type="number" min="1" max="500" value={top}
        onInput={e => setTop(e.currentTarget.value)} /> 件</label>}
      <label><input type="radio" name="mode" checked={range} onChange={() => setRange(true)} /> 順位の範囲</label>
      {range && <>
        <label><input aria-label="開始順位" type="number" min="1" value={from}
          onInput={e => setFrom(e.currentTarget.value)} /> 位から</label>
        <label><input aria-label="終了順位" type="number" min="1" value={to}
          onInput={e => setTo(e.currentTarget.value)} /> 位まで</label>
      </>}
      {href ? <a className="action primary" href={href}>EPUB にまとめる</a>
        : <span role="alert">{range ? "順位は 1 以上の整数で昇順に、500 件以内で指定してください。" : "上位件数は 1 から 500 までの整数で指定してください。"}</span>}
      <span className="notice">検索結果の先頭を 1 位として最大 500 件</span>
    </section>
  );
}

export function Metadata({ book }: { book: Hit }) {
  return (
    <span className="tile-meta metadata">
      {book.authors?.length ? <span className="authors">{book.authors.join("、")}</span> : null}
      {book.date && <time dateTime={book.date}>{new Date(book.date).toLocaleDateString("ja-JP", { timeZone: "Asia/Tokyo" })}</time>}
      {book.rating != null && <span className="badge">評価 {book.rating}</span>}
    </span>
  );
}

function Results({ search, limit, view }: {
  search: URLSearchParams;
  limit: typeof pageSizes[number];
  view: typeof views[number];
}) {
  const query = new URLSearchParams(search);
  query.set("limit", limit);
  const result = useRequest("/api/search?" + query, page);
  if (result.kind === "loading") return <p role="status">検索中…</p>;
  if (result.kind === "error") return <p role="alert">{result.message}</p>;
  const { items, next_cursor } = result.data;
  const first = firstPage(search);
  const next = new URLSearchParams(first);
  if (next_cursor) next.set("cursor", next_cursor);
  return (
    <>
      <p className="notice">このページに {items.length} 件</p>
      {items.length === 0 && <p className="notice">条件に合う本がありません。</p>}
      {items.length > 0 && search.get("collection") === "yukkuri" && <Bundle search={search} />}
      <ul className={`shelf-${view}`} role="list">
        {items.map(book => (
          <li key={book.id}>
            <a className="tile" href={`/?item=${encodeURIComponent(book.id)}&${search}`}>
              <span className="collection">{book.collection}</span>
              <span className="tile-info">
                <strong>{book.title}</strong>
                <Metadata book={book} />
                <span className="tile-meta formats">{book.files?.map(file =>
                  <span className="badge" key={file.format}>{file.format.toUpperCase()}</span>)}</span>
              </span>
            </a>
          </li>
        ))}
      </ul>
      <nav className="actions" aria-label="ページ送り">
        {search.has("cursor") && <a className="action" href={"/?" + first}>最初のページ</a>}
        {next_cursor && <a className="action" href={"/?" + next}>次のページ</a>}
      </nav>
    </>
  );
}

export function Shelf({ search, onFirstPage }: { search: URLSearchParams; onFirstPage: () => void }) {
  const [view, setView] = usePreference("bookshelf.view", views);
  const [limit, setLimit] = usePreference("bookshelf.limit", pageSizes);
  const [status, setStatus] = useState("");
  const [scanning, setScanning] = useState(false);
  const [revision, setRevision] = useState(0);
  const collection = search.get("collection") ?? "";
  async function rescan() {
    setScanning(true);
    setStatus("索引を読み直しています…");
    try {
      const response = await request("/api/scan", { method: "POST" });
      const { updated, removed } = parse(scan, await response.json());
      setStatus(`索引を読み直しました。更新 ${updated} 件、削除 ${removed} 件。`);
      setRevision(n => n + 1);
    } catch (error) {
      setStatus(message(error));
    } finally {
      setScanning(false);
    }
  }
  return (
    <div className="shelf-layout">
      <nav className="shelf-sidebar" aria-label="コレクション">
        <p className="eyebrow">Library roots</p>
        {["", ...collections].map(name => (
          <a key={name} href={collectionHref(search, name)} aria-current={name === collection ? "page" : undefined}>
            {name || "すべて"}
          </a>
        ))}
      </nav>
      <section>
        <p className="eyebrow">Library index</p>
        <div className="shelf-heading">
          <h1>{collection || "本棚"}</h1>
          <button className="action" disabled={scanning} onClick={rescan}>索引をいま読み直す</button>
        </div>
        <p role="status" className="notice">{status}</p>
        <Filters search={search} />
        <div className="grid-head">
          <h2>検索結果</h2>
          <div className="view-options">
            <button className="action" aria-pressed={view === "grid"} onClick={() => setView("grid")}>アイコン</button>
            <button className="action" aria-pressed={view === "list"} onClick={() => setView("list")}>リスト</button>
            <label>表示件数 <select value={limit} onChange={e => {
              setLimit(pageSizes[e.currentTarget.selectedIndex]);
              onFirstPage();
            }}>
              {pageSizes.map(size => <option value={size} key={size}>{size} 件</option>)}
            </select></label>
          </div>
        </div>
        <Results key={revision} search={search} limit={limit} view={view} />
      </section>
    </div>
  );
}
