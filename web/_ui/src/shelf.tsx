import { useState } from "preact/hooks";
import { parse } from "valibot";
import {
  collectionNames, collections, forget, item, itemURL, load, message, page, request, scan, useRequest, type Collection, type Hit, type Page,
} from "./api";
import { forgetBooks, useBooks } from "./books";
import { bundleHref } from "./bundle";
import { statusNames, useLibrary, usePreference, type Library, type Reading } from "./library";
import { BookRow, BookTile, Cover, Empty, Progress } from "./parts";
import { href, navigate } from "./router";
import { plainTitle, type Series } from "./series";

const pageSizes = ["20", "50", "100"] as const;
const views = ["grid", "list"] as const;

function withParam(search: URLSearchParams, name: string, value: string) {
  const params = new URLSearchParams(search);
  if (value) params.set(name, value);
  else params.delete(name);
  if (params.get("collection") !== "yukkuri") params.delete("min_rating");
  if (name === "collection" && value === "works") params.set("sort", "date");
  return href.shelf(params);
}

function Filters({ search }: { search: URLSearchParams }) {
  const collection = search.get("collection");
  const narrowed = ["author", "date_from", "date_to", "min_rating"].some(name => search.has(name));
  const [sort, setSort] = useState(search.get("sort") ?? "");
  return (
    <form role="search" className="filters" key={search.toString()} onSubmit={event => {
      event.preventDefault();
      const params = new URLSearchParams();
      for (const [name, value] of new FormData(event.currentTarget)) {
        if (typeof value === "string" && value.trim()) params.set(name, value.trim());
      }
      navigate(href.shelf(params));
    }}>
      {collection && <input type="hidden" name="collection" value={collection} />}
      <div className="search-line">
        <input type="search" name="query" aria-label="キーワード" placeholder="題・著者・あらすじ・タグで探す"
          defaultValue={search.get("query") ?? ""} />
        <button className="button primary">検索</button>
      </div>
      <details className="more-filters" open={narrowed}>
        <summary>絞り込み</summary>
        <div className="filter-grid">
          <label>著者<input name="author" placeholder="完全一致" defaultValue={search.get("author") ?? ""} /></label>
          <label>開始日<input name="date_from" type="date" defaultValue={search.get("date_from") ?? ""} /></label>
          <label>終了日<input name="date_to" type="date" defaultValue={search.get("date_to") ?? ""} /></label>
          {collection === "yukkuri" && (
            <label>最低評価<input type="number" min="0" name="min_rating" defaultValue={search.get("min_rating") ?? ""} /></label>
          )}
          <label>並び順
            <select name="sort" value={sort} onChange={event => setSort(event.currentTarget.value)}>
              <option value="">関連度順</option>
              <option value="date">新しい順</option>
              <option value="rating">高評価順</option>
            </select>
          </label>
          <a className="button" href={href.shelf(collection ? { collection } : undefined)}>クリア</a>
        </div>
      </details>
    </form>
  );
}

function Bundle({ search }: { search: URLSearchParams }) {
  const [range, setRange] = useState(false);
  const [top, setTop] = useState("100");
  const [from, setFrom] = useState("1");
  const [to, setTo] = useState("100");
  const link = bundleHref(search, range ? { from: Number(from), to: Number(to) } : { top: Number(top) });
  return (
    <details className="bundle">
      <summary>この並びを 1 冊の EPUB にまとめる</summary>
      <section className="bundle-body" aria-label="まとめ EPUB">
        <label><input type="radio" name="mode" checked={!range} onChange={() => setRange(false)} /> 上位</label>
        {!range && <label><input aria-label="上位件数" type="number" min="1" max="500" value={top}
          onInput={event => setTop(event.currentTarget.value)} /> 件</label>}
        <label><input type="radio" name="mode" checked={range} onChange={() => setRange(true)} /> 順位の範囲</label>
        {range && <>
          <label><input aria-label="開始順位" type="number" min="1" value={from}
            onInput={event => setFrom(event.currentTarget.value)} /> 位から</label>
          <label><input aria-label="終了順位" type="number" min="1" value={to}
            onInput={event => setTo(event.currentTarget.value)} /> 位まで</label>
        </>}
        {link ? <a className="button primary" href={link}>EPUB にまとめる</a>
          : <span role="alert">{range ? "順位は 1 以上の整数で昇順に、500 件以内で指定してください。" : "上位件数は 1 から 500 までの整数で指定してください。"}</span>}
        <span className="quiet">検索結果の先頭を 1 位として最大 500 件。縦書き・右綴じ。</span>
      </section>
    </details>
  );
}

function Results({ search, limit, view, library }: {
  search: URLSearchParams;
  limit: typeof pageSizes[number];
  view: typeof views[number];
  library: Library;
}) {
  const first = useRequest(`/api/search?${search}&limit=${limit}`, page);
  const [more, setMore] = useState<Page[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  if (first.kind === "loading") return <p role="status" className="quiet">検索中…</p>;
  if (first.kind === "error") return <p role="alert">{first.message}</p>;
  const pages = [first.data, ...more];
  const items = pages.flatMap(result => result.items);
  const next = pages[pages.length - 1].next_cursor;
  async function loadMore() {
    setLoading(true);
    setError("");
    try {
      const result = await load(`/api/search?${search}&limit=${limit}&cursor=${encodeURIComponent(next ?? "")}`, page);
      setMore(loaded => [...loaded, result]);
    } catch (error) {
      setError(message(error));
    } finally {
      setLoading(false);
    }
  }
  return (
    <>
      {first.data.works_error && <p role="alert">住人の作品を読めませんでした（{first.data.works_error}）</p>}
      <p className="quiet result-count">{items.length} 件を表示{next ? "（続きあり）" : ""}</p>
      {items.length === 0 && <Empty>条件に合う本がありません。</Empty>}
      {items.length > 0 && search.get("collection") === "yukkuri" && <Bundle search={search} />}
      {view === "grid"
        ? <ul className="grid" role="list">{items.map(book =>
          <li key={book.id}><BookTile search={search.toString()} book={book} reading={library.readings[book.id]} /></li>)}</ul>
        : <ul className="rows" role="list">{items.map(book =>
          <li key={book.id}><BookRow book={book} reading={library.readings[book.id]} search={search.toString()} /></li>)}</ul>}
      {error && <p role="alert">{error}</p>}
      {next && <p className="more"><button className="button" disabled={loading} onClick={loadMore}>
        {loading ? "読み込み中…" : "さらに表示"}</button></p>}
    </>
  );
}

function ContinueCard({ record, works }: { record: Reading; works?: Page }) {
  const work = record.book.collection === "works";
  const hit = work && works?.items.find(book => book.id === record.book.id);
  const result = useRequest(work && !hit && works?.next_cursor ? itemURL(record.book.id) : null, item);
  const book = !work ? record.book : hit || (result.kind === "ready" ? result.data : null);
  if (!book) return null;
  return <li>
    <a className="continue-card" href={href.read(book.id)}>
      <Cover book={book} width={160} />
      <span className="continue-text">
        <strong className="tile-title">{plainTitle(book.title, book.collection)}</strong>
        <span className="quiet">{record.last?.label || book.authors?.join("、")}</span>
        <Progress reading={record} />
        {record.bookmarks.length > 0 && <span className="quiet">しおり {record.bookmarks.length}</span>}
      </span>
    </a>
  </li>;
}

function ContinueReading({ library, works }: { library: Library; works?: Page }) {
  const reading = Object.values(library.readings)
    .filter(record => record.status === "reading" && record.opened)
    .filter(record => record.book.collection !== "works" || works?.next_cursor || works?.items.some(book => book.id === record.book.id))
    .sort((a, b) => (b.opened ?? "").localeCompare(a.opened ?? ""))
    .slice(0, 4);
  if (reading.length === 0) return null;
  return (
    <section className="shelf-section" aria-labelledby="continue">
      <h2 className="section-title" id="continue">続きから読む</h2>
      <ul className="continue" role="list">
        {reading.map(record => <ContinueCard key={record.book.id} record={record} works={works} />)}
      </ul>
    </section>
  );
}

export function SeriesTile({ series, library }: { series: Series<Hit>; library: Library }) {
  const finished = series.volumes.filter(volume => library.readings[volume.id]?.status === "finished").length;
  return (
    <a className="tile stack" href={href.collections({ series: series.key })}>
      <span className="stack-covers">
        {series.volumes.slice(0, 3).reverse().map(volume => <Cover key={volume.id} book={volume} />)}
      </span>
      <span className="tile-text">
        <strong className="tile-title">{series.name}</strong>
        <span className="tile-author">{series.author}</span>
        <span className="quiet">全 {series.volumes.length} 冊{finished > 0 && ` · 読了 ${finished}`}</span>
      </span>
    </a>
  );
}

function Home({ library, revision }: { library: Library; revision: number }) {
  const { books, error } = useBooks(revision);
  const works = useRequest("/api/search?collection=works&sort=date&limit=12", page);
  const stories = useRequest("/api/search?collection=yukkuri&sort=rating&limit=8", page);
  if (error) return <p role="alert">{error}</p>;
  if (!books) return <p role="status" className="quiet">本棚を読み込んでいます…</p>;
  const of = (collection: Collection) => books.all.filter(book => book.collection === collection);
  const newest = (a: Hit, b: Hit) => (b.date ?? "").localeCompare(a.date ?? "");
  const kindle = of("kindle");
  const singles = kindle.filter(book => !books.seriesOf.has(book.id)).sort(newest);
  const series = books.series.filter(found => found.volumes[0].collection === "kindle");
  const narou = of("narou").sort(newest);
  return (
    <>
      {stories.kind === "ready" && stories.data.backup_error && <p role="alert">感想と読書記録のバックアップに失敗しました（{stories.data.backup_error}）</p>}
      {works.kind === "error" && <p role="alert">{works.message}</p>}
      {works.kind === "ready" && works.data.works_error && <p role="alert">住人の作品を読めませんでした（{works.data.works_error}）</p>}
      <ContinueReading library={library} works={works.kind === "ready" ? works.data : undefined} />
      {works.kind === "ready" && works.data.items.length > 0 && <section className="shelf-section" aria-labelledby="shelf-works">
        <h2 className="section-title" id="shelf-works">
          <a href={href.shelf({ collection: "works", sort: "date" })}>住人の作品</a>
        </h2>
        <ul className="grid" role="list">
          {works.data.items.map(book => <li key={book.id}><BookTile book={book} reading={library.readings[book.id]} /></li>)}
        </ul>
        {works.data.next_cursor && <p className="more"><a href={href.shelf({ collection: "works", sort: "date" })}>すべての作品</a></p>}
      </section>}
      {kindle.length > 0 && <section className="shelf-section" aria-labelledby="shelf-kindle">
        <h2 className="section-title" id="shelf-kindle">
          <a href={href.shelf({ collection: "kindle" })}>Kindle の小説</a> <span className="count">{kindle.length}</span>
        </h2>
        <ul className="grid" role="list">
          {series.map(found => <li key={found.key}><SeriesTile series={found} library={library} /></li>)}
          {singles.map(book => <li key={book.id}><BookTile book={book} reading={library.readings[book.id]} /></li>)}
        </ul>
      </section>}
      {narou.length > 0 && <section className="shelf-section" aria-labelledby="shelf-narou">
        <h2 className="section-title" id="shelf-narou">
          <a href={href.shelf({ collection: "narou", sort: "date" })}>なろうの作品</a> <span className="count">{narou.length}</span>
        </h2>
        <ul className="grid" role="list">
          {narou.slice(0, 12).map(book => <li key={book.id}><BookTile book={book} reading={library.readings[book.id]} /></li>)}
        </ul>
        {narou.length > 12 && <p className="more"><a className="button" href={href.shelf({ collection: "narou", sort: "date" })}>すべての作品</a></p>}
      </section>}
      {stories.kind === "ready" && stories.data.yukkuri_error && <p role="alert">yukkuri を読めませんでした（{stories.data.yukkuri_error}）</p>}
      {stories.kind === "ready" && stories.data.items.length > 0 && <section className="shelf-section" aria-labelledby="shelf-yukkuri">
        <h2 className="section-title" id="shelf-yukkuri">
          <a href={href.shelf({ collection: "yukkuri", sort: "rating" })}>ゆっくりの短編</a>
        </h2>
        <p className="row links">
          <a className="chip" href={href.shelf({ collection: "yukkuri", sort: "rating" })}>高評価順</a>
          <a className="chip" href={href.shelf({ collection: "yukkuri", sort: "date" })}>新しい順</a>
          <a className="chip" href={href.collections() + "#authors"}>作者から選ぶ</a>
          <a className="chip" href={href.collections({ status: "want" })}>{statusNames.want}</a>
        </p>
        <ul className="rows" role="list">
          {stories.data.items.map(book => <li key={book.id}>
            <BookRow book={book} reading={library.readings[book.id]}
              search="sort=rating" />
          </li>)}
        </ul>
      </section>}
    </>
  );
}

export function Shelf({ search }: { search: URLSearchParams }) {
  const collection = search.get("collection") ?? "";
  // Twelve thousand short stories read better as a list. Books default to their covers.
  const [bookView, setBookView] = usePreference("bookshelf.view", views);
  const [storyView, setStoryView] = usePreference("bookshelf.view.yukkuri", ["list", "grid"]);
  const [view, setView] = collection === "yukkuri" ? [storyView, setStoryView] : [bookView, setBookView];
  const [limit, setLimit] = usePreference("bookshelf.limit", pageSizes);
  const [status, setStatus] = useState("");
  const [scanning, setScanning] = useState(false);
  const [revision, setRevision] = useState(0);
  const library = useLibrary();
  const home = search.size === 0;
  async function rescan() {
    setScanning(true);
    setStatus("索引を読み直しています…");
    try {
      const response = await request("/api/scan", { method: "POST" });
      const { updated, removed } = parse(scan, await response.json());
      setStatus(`索引を読み直しました。更新 ${updated} 件、削除 ${removed} 件。`);
      forget("/api/");
      forgetBooks();
      setRevision(n => n + 1);
    } catch (error) {
      setStatus(message(error));
    } finally {
      setScanning(false);
    }
  }
  return (
    <div className="page">
      <Filters search={search} />
      <nav className="tabs" aria-label="本の種類">
        {["", ...collections].map(name => (
          <a key={name} href={withParam(search, "collection", name)} aria-current={name === collection ? "page" : undefined}>
            {name ? collectionNames[name as Collection] : "すべて"}
          </a>
        ))}
      </nav>
      {home ? <Home library={library} revision={revision} /> : <>
        <div className="result-head">
          <h1>{search.get("author") ?? (collection ? collectionNames[collection as Collection] : "検索結果")}</h1>
          <div className="row view-options">
            <span className="segmented" role="group" aria-label="表示形式">
              <button aria-pressed={view === "grid"} onClick={() => setView("grid")}>表紙</button>
              <button aria-pressed={view === "list"} onClick={() => setView("list")}>リスト</button>
            </span>
            <label className="inline">表示件数 <select value={limit}
              onChange={event => setLimit(pageSizes[event.currentTarget.selectedIndex])}>
              {pageSizes.map(size => <option value={size} key={size}>{size} 件</option>)}
            </select></label>
          </div>
        </div>
        <Results key={`${revision} ${limit} ${search}`} search={search} limit={limit} view={view} library={library} />
      </>}
      <footer className="shelf-foot row">
        <button className="button small" disabled={scanning} onClick={rescan}>索引をいま読み直す</button>
        <span role="status" className="quiet">{status}</span>
        <a className="quiet end" href={href.reviews(true)}>本が見つからない感想</a>
      </footer>
    </div>
  );
}
