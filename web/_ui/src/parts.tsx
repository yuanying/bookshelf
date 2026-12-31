import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";
import { collectionNames, coverURL, formatDate, type Collection, type Hit } from "./api";
import { statusNames, type Reading } from "./library";
import { storyHref } from "./queue";
import { href } from "./router";
import { plainTitle } from "./series";

type Covered = { id: string; collection: Collection; title: string; authors: string[] | null; cover?: string | boolean };

function artwork(id: string) {
  let hash = 0;
  for (let i = 0; i < id.length; i++) hash = (hash * 31 + id.charCodeAt(i)) >>> 0;
  return 1 + hash % 7;
}

/** The cover taken from the EPUB, over a drawn one that shows while it loads and when the book has none. */
export function Cover({ book, width = 320 }: { book: Covered; width?: 160 | 320 | 640 }) {
  const [failed, setFailed] = useState("");
  const title = plainTitle(book.title, book.collection);
  const showCover = book.cover && failed !== book.id;
  return (
    <span className="cover" aria-hidden="true">
      {showCover
        ? <img key={book.id} src={coverURL(book.id, width)} alt="" loading="lazy" decoding="async" onError={() => setFailed(book.id)} />
        : <span className={"cover-face art" + artwork(book.id)}>
          <span className="cover-title" data-long={[...title].length > 24}>{title}</span>
          <i>栞</i>
        </span>}
    </span>
  );
}

export function Progress({ reading }: { reading?: Reading }) {
  if (!reading?.status && !reading?.last) return null;
  const percent = Math.round((reading.status === "finished" ? 1 : reading.last?.fraction ?? 0) * 100);
  return (
    <span className="progress" data-status={reading.status}>
      {reading.status !== "want" && <span className="progress-bar"><span style={{ inlineSize: percent + "%" }} /></span>}
      <span className="progress-text">
        {reading.status === "reading" ? `${percent}%` : reading.status ? statusNames[reading.status] : `${percent}%`}
      </span>
    </span>
  );
}

export function Rating({ value }: { value: number | null }) {
  return value == null ? null : <span className="rating" title="good の数">★ {value}</span>;
}

// A short story opens in the reader at once. Its review and its neighbors are there.
function open(book: Hit, search?: string) {
  return book.collection === "yukkuri" ? storyHref(book.id, search) : href.item(book.id);
}

export function Audience({ scope }: { scope: Hit["audience"] }) {
  return scope ? <span className="tag">{scope === "house" ? "家の全員" : scope === "chosen" ? "選んだ住人" : "あなただけ"}</span> : null;
}

export function BookTile({ book, reading, children, search }: { book: Hit; search?: string; reading?: Reading; children?: ComponentChildren }) {
  return (
    <a className="tile" href={open(book, search)}>
      <Cover book={book} />
      <span className="tile-text">
        <strong className="tile-title">{plainTitle(book.title, book.collection)}</strong>
        <span className="tile-author">{book.authors?.join("、")}</span>
        <Audience scope={book.audience} />
        {book.collection === "works" && book.date && <time className="quiet" dateTime={book.date}>{formatDate(book.date)}</time>}
        {children}
        <Rating value={book.rating} />
        <Progress reading={reading} />
      </span>
    </a>
  );
}

export function BookRow({ book, reading, search }: { book: Hit; reading?: Reading; search?: string }) {
  return (
    <a className={book.collection === "yukkuri" ? "book-row story" : "book-row"} href={open(book, search)}>
      {book.collection !== "yukkuri" && <span className="row-cover"><Cover book={book} width={160} /></span>}
      <span className="row-main">
        <strong className="tile-title">{plainTitle(book.title, book.collection)}</strong>
        <span className="row-tags"><Audience scope={book.audience} />{book.collection !== "works" && book.tags?.slice(0, 4).map(tag => <span className="tag" key={tag}>{tag}</span>)}</span>
      </span>
      <span className="row-author">{book.authors?.join("、") || (book.collection === "yukkuri" ? "匿名" : "")}</span>
      <span className="row-kind">{collectionNames[book.collection]}</span>
      <span className="row-date">{book.date && <time dateTime={book.date}>{formatDate(book.date)}</time>}</span>
      <span className="row-rating"><Rating value={book.rating} /></span>
      <span className="row-state"><Progress reading={reading} /></span>
    </a>
  );
}

export function Empty({ children }: { children: ComponentChildren }) {
  return <p className="empty">{children}</p>;
}
