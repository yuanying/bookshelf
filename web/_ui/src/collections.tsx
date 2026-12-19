import { useState } from "preact/hooks";
import { authorList, formatDate, useRequest, type Hit } from "./api";
import { useBooks } from "./books";
import {
  createShelf, deleteShelf, editShelf, statuses, statusNames, toggleShelfBook, useLibrary, type Brief, type Library, type Status,
} from "./library";
import { BookTile, Cover, Empty, Progress } from "./parts";
import { href, navigate } from "./router";
import { SeriesTile } from "./shelf";
import { plainTitle, volumeLabel } from "./series";

function BriefList({ books, library, remove }: { books: Brief[]; library: Library; remove?: (book: Brief) => void }) {
  return (
    <ul className="rows" role="list">
      {books.map(book => (
        <li key={book.id} className="brief-row">
          <a className="book-row brief" href={href.item(book.id)}>
            <Cover book={book} width={160} />
            <span className="row-main"><strong className="tile-title">{plainTitle(book.title)}</strong></span>
            <span className="row-author">{book.authors.join("、")}</span>
            <span className="row-state"><Progress reading={library.readings[book.id]} /></span>
          </a>
          {remove && <button className="button small" onClick={() => remove(book)}>外す</button>}
        </li>
      ))}
    </ul>
  );
}

function SeriesPage({ name, library }: { name: string; library: Library }) {
  const { books, error } = useBooks();
  if (error) return <p role="alert">{error}</p>;
  if (!books) return <p role="status" className="quiet">本棚を読み込んでいます…</p>;
  const series = books.series.find(found => found.key === name);
  if (!series) return <Empty>このシリーズは見つかりません。本が増減すると、自動のまとめは変わります。</Empty>;
  const next = series.volumes.find(volume => library.readings[volume.id]?.status !== "finished");
  return (
    <>
      <p className="eyebrow"><a href={href.collections()}>コレクション</a> · シリーズ（自動）</p>
      <h1>{series.name}</h1>
      <p className="row byline">
        <span>{series.author}</span>
        <span className="quiet">全 {series.volumes.length} 冊</span>
        {next && <a className="button primary" href={href.read(next.id)}>
          {library.readings[next.id]?.last ? "続きから読む" : "次に読む"}：{volumeLabel(series.name, next.title)}
        </a>}
      </p>
      <ol className="grid" role="list">
        {series.volumes.map(volume => (
          <li key={volume.id}>
            <BookTile book={volume} reading={library.readings[volume.id]}>
              <span className="quiet">{volumeLabel(series.name, volume.title)}</span>
            </BookTile>
          </li>
        ))}
      </ol>
      <p className="quiet note">著者と書名から自動でまとめています。同じ著者で、書名の先頭が同じで巻数や副題が続く本、または末尾のシリーズ名が同じ本を 1 つにします。</p>
    </>
  );
}

function ShelfPage({ id, library }: { id: string; library: Library }) {
  const shelf = library.shelves.find(found => found.id === id);
  if (!shelf) return <Empty>このコレクションは見つかりません。</Empty>;
  return (
    <>
      <p className="eyebrow"><a href={href.collections()}>コレクション</a> · 自分で作ったコレクション</p>
      <h1><input className="title-input" aria-label="コレクションの名前" value={shelf.name}
        onInput={event => editShelf(id, { name: event.currentTarget.value })} /></h1>
      <textarea className="note-input" aria-label="メモ" rows={2} placeholder="このコレクションのメモ" value={shelf.note}
        onInput={event => editShelf(id, { note: event.currentTarget.value })} />
      {shelf.books.length === 0
        ? <Empty>まだ本がありません。本の詳細の「コレクションに追加」から入れられます。</Empty>
        : <BriefList books={shelf.books} library={library} remove={book => toggleShelfBook(id, book)} />}
      <p className="more"><button className="button small" onClick={() => {
        if (!confirm(`「${shelf.name}」を削除しますか？本は消えません。`)) return;
        deleteShelf(id);
        navigate(href.collections(), { replace: true });
      }}>このコレクションを削除</button></p>
    </>
  );
}

function StatusPage({ status, library }: { status: Status; library: Library }) {
  const records = Object.values(library.readings).filter(record => record.status === status)
    .sort((a, b) => (b.finished ?? b.opened ?? "").localeCompare(a.finished ?? a.opened ?? ""));
  return (
    <>
      <p className="eyebrow"><a href={href.collections()}>コレクション</a> · 読書の状態</p>
      <h1>{statusNames[status]}</h1>
      {records.length === 0 ? <Empty>「{statusNames[status]}」の本はありません。</Empty>
        : <BriefList books={records.map(record => record.book)} library={library} />}
    </>
  );
}

const authorSorts = { count: "話数", rating: "good の合計", latest: "新しい投稿" } as const;

function Authors() {
  const result = useRequest("/api/authors?collection=yukkuri", authorList);
  const [filter, setFilter] = useState("");
  const [sort, setSort] = useState<keyof typeof authorSorts>("count");
  const [all, setAll] = useState(false);
  if (result.kind === "loading") return <p role="status" className="quiet">作者を読み込んでいます…</p>;
  if (result.kind === "error") return <p role="alert">{result.message}</p>;
  const authors = result.data.authors
    .filter(author => author.name.includes(filter.trim()))
    .sort((a, b) => sort === "count" ? b.count - a.count
      : sort === "rating" ? (b.rating ?? 0) - (a.rating ?? 0)
        : (b.latest ?? "").localeCompare(a.latest ?? ""));
  const shown = all || filter ? authors : authors.slice(0, 24);
  if (result.data.authors.length === 0) return <Empty>作者のいる短編がありません。</Empty>;
  return (
    <>
      <div className="row">
        <input type="search" aria-label="作者を絞る" placeholder="作者を絞る" value={filter}
          onInput={event => setFilter(event.currentTarget.value)} />
        <span className="segmented" role="group" aria-label="作者の並び順">
          {(Object.keys(authorSorts) as (keyof typeof authorSorts)[]).map(name =>
            <button key={name} aria-pressed={sort === name} onClick={() => setSort(name)}>{authorSorts[name]}</button>)}
        </span>
        <span className="quiet">{authors.length} 人</span>
      </div>
      <ul className="authors" role="list">
        {shown.map(author => (
          <li key={author.name}>
            <a className="author" href={href.shelf({ collection: "yukkuri", author: author.name, sort: "date" })}>
              <strong>{author.name}</strong>
              <span className="quiet">{author.count} 話 · ★ {author.rating ?? 0}{author.latest && ` · ${formatDate(author.latest)}`}</span>
            </a>
          </li>
        ))}
      </ul>
      {shown.length < authors.length && <p className="more">
        <button className="button" onClick={() => setAll(true)}>残りの {authors.length - shown.length} 人も表示</button>
      </p>}
    </>
  );
}

function Overview({ library }: { library: Library }) {
  const { books, error } = useBooks();
  const [name, setName] = useState("");
  const count = (status: Status) => Object.values(library.readings).filter(record => record.status === status).length;
  const covers = (shelfBooks: Brief[]) => shelfBooks.slice(0, 3).reverse();
  return (
    <>
      <h1>コレクション</h1>
      <section className="shelf-section">
        <h2 className="section-title">読書の状態</h2>
        <ul className="status-cards" role="list">
          {statuses.map(status => (
            <li key={status}><a className="status-card" href={href.collections({ status })}>
              <strong>{count(status)}</strong><span>{statusNames[status]}</span>
            </a></li>
          ))}
        </ul>
      </section>
      <section className="shelf-section">
        <h2 className="section-title">自分で作ったコレクション <span className="count">{library.shelves.length}</span></h2>
        <ul className="grid" role="list">
          {library.shelves.map(shelf => (
            <li key={shelf.id}>
              <a className="tile stack" href={href.collections({ shelf: shelf.id })}>
                <span className="stack-covers" data-empty={shelf.books.length === 0 ? "" : undefined}>
                  {covers(shelf.books).map(book => <Cover key={book.id} book={book} />)}
                </span>
                <span className="tile-text">
                  <strong className="tile-title">{shelf.name}</strong>
                  <span className="quiet">{shelf.books.length} 冊</span>
                </span>
              </a>
            </li>
          ))}
        </ul>
        <form className="row" onSubmit={event => {
          event.preventDefault();
          if (!name.trim()) return;
          navigate(href.collections({ shelf: createShelf(name.trim()).id }));
        }}>
          <input aria-label="新しいコレクションの名前" placeholder="例: 冬に読み返す" value={name}
            onInput={event => setName(event.currentTarget.value)} />
          <button className="button" disabled={!name.trim()}>コレクションを作る</button>
        </form>
      </section>
      <section className="shelf-section">
        <h2 className="section-title">シリーズ <span className="auto">自動</span> {books && <span className="count">{books.series.length}</span>}</h2>
        <p className="quiet">著者と書名からまとめています。EPUB にシリーズの情報が無いためです。</p>
        {error && <p role="alert">{error}</p>}
        {books && (books.series.length === 0 ? <Empty>シリーズになる本はまだありません。</Empty>
          : <ul className="grid" role="list">
            {books.series.map((found: { key: string; name: string; author: string; volumes: Hit[] }) =>
              <li key={found.key}><SeriesTile series={found} library={library} /></li>)}
          </ul>)}
      </section>
      <section className="shelf-section" id="authors">
        <h2 className="section-title">ゆっくりの作者 <span className="auto">自動</span></h2>
        <p className="quiet">作者を選ぶと、その作者の短編が新しい順に並びます。そこから 1 冊の EPUB にもまとめられます。</p>
        <Authors />
      </section>
    </>
  );
}

export function Collections({ series, shelf, status }: { series: string | null; shelf: string | null; status: string | null }) {
  const library = useLibrary();
  const known = statuses.find(name => name === status);
  return (
    <div className="page">
      {series ? <SeriesPage name={series} library={library} />
        : shelf ? <ShelfPage id={shelf} library={library} />
          : known ? <StatusPage status={known} library={library} />
            : <Overview library={library} />}
    </div>
  );
}
