import { useState } from "preact/hooks";
import { collectionNames, formatDate, item, itemURL, readableURL, useRequest, type Item } from "./api";
import { useBooks } from "./books";
import {
  createShelf, removeBookmark, setStatus, statuses, statusNames, toBrief, toggleShelfBook, useLibrary, type Library,
} from "./library";
import { Cover, Rating } from "./parts";
import { Contest, WorkReviews } from "./works";
import { Reviews } from "./reviews";
import { href } from "./router";
import { plainTitle, volumeLabel } from "./series";

export function ShelfMenu({ book, library }: { book: Item; library: Library }) {
  const [name, setName] = useState("");
  const brief = toBrief(book);
  return (
    <details className="menu">
      <summary className="button">コレクションに追加</summary>
      <div className="menu-body">
        {library.shelves.map(shelf => (
          <label key={shelf.id}>
            <input type="checkbox" checked={shelf.books.some(other => other.id === book.id)}
              onChange={() => toggleShelfBook(shelf.id, brief)} /> {shelf.name}
          </label>
        ))}
        <form className="row" onSubmit={event => {
          event.preventDefault();
          if (!name.trim()) return;
          toggleShelfBook(createShelf(name.trim()).id, brief);
          setName("");
        }}>
          <input aria-label="新しいコレクションの名前" placeholder="新しいコレクション" value={name}
            onInput={event => setName(event.currentTarget.value)} />
          <button className="button small" disabled={!name.trim()}>作る</button>
        </form>
      </div>
    </details>
  );
}

export function Book({ id }: { id: string }) {
  const result = useRequest(itemURL(id), item);
  const library = useLibrary();
  const { books } = useBooks();
  if (result.kind === "loading") return <p role="status" className="page quiet">本を読み込んでいます…</p>;
  if (result.kind === "error") return <p role="alert" className="page">{result.message}</p>;
  const book = result.data;
  const reading = library.readings[id];
  const series = books?.seriesOf.get(id);
  const readable = readableURL(book) !== null;
  const percent = Math.round((reading?.last?.fraction ?? 0) * 100);
  const authorSearch = (author: string) => href.shelf({ collection: book.collection, author, sort: "date" });
  return (
    <div className="page detail">
      <div className="detail-head">
        <Cover book={book} width={640} />
        <div className="detail-main">
          <p className="eyebrow">
            <a href={href.shelf(book.version ? { collection: "works", sort: "date" } : { collection: book.collection })}>{collectionNames[book.collection]}</a>
            {series && <> · <a href={href.collections({ series: series.key })}>{series.name}</a></>}
          </p>
          <h1>{plainTitle(book.title, book.collection)}</h1>
          {book.sub && <p className="quiet">{book.sub}</p>}
          <p className="row byline">
            {book.authors?.map(author => <a key={author} href={authorSearch(author)}>{author}</a>)}
            {book.collection === "yukkuri" && !book.authors?.length && <span>匿名</span>}
            {book.publisher && <span className="quiet">{book.publisher}</span>}
            {book.date && <time className="quiet" dateTime={book.date}>{formatDate(book.date)}</time>}
            <Rating value={book.rating} />
            {book.size && <span className="quiet">{book.size}</span>}
          </p>
          {book.version ? <p className="row">
            {book.theme && <span>お題：{book.theme}</span>}
            {book.contest && <span>競作：{book.contest}</span>}
            {book.series && <span>連作：{book.series}</span>}
          </p> : book.tags && book.tags.length > 0 && <p className="row">
            {book.tags.map(tag => <a className="tag" key={tag} href={href.shelf({ collection: book.collection, query: tag })}>{tag}</a>)}
          </p>}
          <div className="row actions">
            {readable && <a className="button primary large" href={book.version ? href.edition(id, book.version) : href.read(id)}>
              {reading?.last && reading.status !== "finished" ? `続きから読む（${percent}%）` : reading?.status === "finished" ? "もう一度読む" : "読む"}
            </a>}
            <span className="segmented" role="group" aria-label="読書の状態">
              {statuses.map(status => (
                <button key={status} aria-pressed={reading?.status === status}
                  onClick={() => setStatus(toBrief(book), reading?.status === status ? undefined : status)}>
                  {statusNames[status]}
                </button>
              ))}
            </span>
            <ShelfMenu book={book} library={library} />
          </div>
          {!readable && (book.collection === "narou" || book.collection === "kindle") &&
            <p className="quiet">EPUB が本棚にないため、ここでは読めません。</p>}
          {book.files?.length ? (
            <p className="row downloads">
              <span className="quiet">{book.version ? `第${book.version}版をダウンロード` : book.collection === "yukkuri" ? "この話を持ち出す" : "原本をダウンロード"}</span>
              {book.files.map(file => (
                <a className="button small" key={file.format} href={book.version ? file.url + "?version=" + book.version : file.url}>
                  {file.format.toUpperCase()}
                </a>
              ))}
            </p>
          ) : <p className="quiet">ダウンロードできる原本はありません。</p>}
        </div>
      </div>
      {book.version && reading?.last?.version && reading.last.version < book.version &&
        <p role="status">新しい版が届きました（第{book.version}版）。前回は第{reading.last.version}版を読みました。</p>}
      {book.synopsis && (book.version ? <details className="contents">
        <summary>あらすじ</summary><p className="prose">{book.synopsis}</p>
      </details> : <section>
        <h2 className="section-title">あらすじ</h2>
        <p className="prose">{book.synopsis}</p>
      </section>)}
      {reading && reading.bookmarks.length > 0 && <section>
        <h2 className="section-title">しおり <span className="count">{reading.bookmarks.length}</span></h2>
        <ul className="marks" role="list">
          {reading.bookmarks.map(mark => (
            <li key={mark.id} className="mark">
              <a href={href.read(id, mark.cfi)}>
                <strong>{mark.name || "しおり"}</strong>
                <span className="quiet">{Math.round(mark.fraction * 100)}% · {mark.excerpt}…</span>
                {mark.note && <span className="mark-note">{mark.note}</span>}
              </a>
              <button className="button small" onClick={() => removeBookmark(id, mark.id)}>外す</button>
            </li>
          ))}
        </ul>
      </section>}
      {series && <section>
        <h2 className="section-title">
          <a href={href.collections({ series: series.key })}>{series.name}</a> <span className="count">{series.volumes.length}</span>
        </h2>
        <ol className="volumes" role="list">
          {series.volumes.map(volume => (
            <li key={volume.id}>
              <a className="volume" href={href.item(volume.id)} aria-current={volume.id === id ? "true" : undefined}>
                <Cover book={volume} width={160} />
                <span>{volumeLabel(series.name, volume.title)}</span>
                {library.readings[volume.id]?.status && <span className="quiet">{statusNames[library.readings[volume.id].status!]}</span>}
              </a>
            </li>
          ))}
        </ol>
      </section>}
      {book.parts && book.parts.length > 0 && (
        <details className="contents">
          <summary>目次 <span className="count">{book.parts.length}</span></summary>
          <ol>{book.parts.map(part => {
            const target = book.collection === "kindle" ? part.id : part.epub_href;
            return <li>{readable && target
              ? <a href={href.read(id, "toc:" + target)}>{part.title}</a>
              : part.title}</li>;
          })}</ol>
        </details>
      )}
      {book.version ? <>
        {book.contest && <Contest id={id} />}
        <WorkReviews id={id} version={book.version} />
      </> : <Reviews id={id} />}
    </div>
  );
}
