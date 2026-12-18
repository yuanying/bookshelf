import { render } from "preact";
import { useState } from "preact/hooks";
import { item, itemURL, useRequest } from "./api";
import { Reviews } from "./reviews";
import { firstPage, Metadata, searchParams, Shelf } from "./shelf";
import "./style.css";

function Book({ id }: { id: string }) {
  const result = useRequest(itemURL(id), item);
  if (result.kind === "loading") return <p role="status">本を読み込んでいます…</p>;
  if (result.kind === "error") return <p role="alert">{result.message}</p>;
  const book = result.data;
  return (
    <>
      <p className="eyebrow">{book.collection}</p>
      <h1>{book.title}</h1>
      {book.sub && <p>{book.sub}</p>}
      <Metadata book={book} />
      {book.publisher && <p>{book.publisher}</p>}
      {book.tags && <p className="notice">{book.tags.join(" · ")}</p>}
      {book.files?.length ? (
        <div className="actions">
          <span className="notice">原本をダウンロード</span>
          {book.files.map(file => (
            <a className="action primary" key={file.format} href={itemURL(id) + "/download?format=" + file.format}>
              {file.format.toUpperCase()}
            </a>
          ))}
        </div>
      ) : <p className="notice">ダウンロードできる原本はありません。</p>}
      {book.synopsis && <>
        <div className="grid-head"><h2>あらすじ</h2></div>
        <p className="prose">{book.synopsis}</p>
      </>}
      {book.parts && (
        <details className="panel">
          <summary>目次 · {book.parts.length} 件</summary>
          <ol>{book.parts.map(part => <li>{part.title}</li>)}</ol>
        </details>
      )}
      <Reviews id={id} />
    </>
  );
}

function App() {
  const params = new URLSearchParams(location.search);
  const [search, setSearch] = useState(() => searchParams(params));
  function resetPage() {
    if (!search.has("cursor")) return;
    const first = firstPage(search);
    history.replaceState(null, "", "/?" + first);
    setSearch(first);
  }
  const id = params.get("item");
  const missing = params.has("missing");
  return (
    <>
      <a href="#main" className="skip">本文へ</a>
      <header className="topbar">
        <div className="bar-inner">
          <a href="/" className="brand"><span aria-hidden="true">▥</span> bookshelf</a>
          <span className="edition">資料室</span>
          <a className="notice" href={`/?missing&${search}`}>本が見つからない感想</a>
        </div>
      </header>
      <main className="catalog-view" id="main">
        {id || missing ? (
          <div className="detail">
            <nav aria-label="パンくず"><ol className="breadcrumbs">
              <li><a href={"/?" + search}>本棚に戻る</a></li>
              <li aria-current="page">{missing ? "感想" : "本の詳細"}</li>
            </ol></nav>
            {missing ? <><h1>本が見つからない感想</h1><Reviews /></> : id && <Book id={id} />}
          </div>
        ) : <Shelf search={search} onFirstPage={resetPage} />}
      </main>
    </>
  );
}

const root = document.getElementById("app");
if (root) render(<App />, root);
