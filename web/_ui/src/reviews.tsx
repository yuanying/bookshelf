import { useEffect, useState } from "preact/hooks";
import { parse } from "valibot";
import { forget, item, itemURL, message, request, review, reviewList, useRequest, type ReviewList } from "./api";
import { drafts } from "./library";
import { href } from "./router";

function when(date: string) {
  return new Date(date).toLocaleString("ja-JP", { timeZone: "Asia/Tokyo", dateStyle: "medium", timeStyle: "short" });
}

/** Everyone's reviews of one item, with the owner's own review editable in place. */
export type Quote = { text: string; consumed: () => void };

export function Reviews({ id, heading = true, quote }: { id: string; heading?: boolean; quote?: Quote }) {
  const result = useRequest(itemURL(id) + "/reviews", reviewList);
  if (result.kind === "loading") return <p role="status" className="quiet">感想を読み込んでいます…</p>;
  if (result.kind === "error") return <p role="alert">{result.message}</p>;
  return <Entries key={id} id={id} initial={result.data} heading={heading} quote={quote} />;
}

function Entries({ id, initial, heading, quote }: { id: string; initial: ReviewList; heading: boolean; quote?: Quote }) {
  const writer = initial.current_writer_id;
  const [entries, setEntries] = useState(initial.reviews);
  const mine = entries.find(entry => entry.writer_id === writer);
  const [draft, setDraft] = useState(() => drafts.get(id));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const editing = !mine || draft !== null;

  useEffect(() => {
    if (!quote || busy) return;
    const base = draft ?? mine?.body ?? "";
    write((base ? base.trimEnd() + "\n\n" : "") + quote.text + "\n\n");
    quote.consumed();
  }, [quote, busy]);

  function write(body: string | null) {
    setDraft(body);
    drafts.set(id, body);
  }

  async function change(body: string | null) {
    if (body === null && !confirm("自分の感想を削除しますか？")) return;
    setBusy(true);
    setError("");
    setStatus("");
    const url = itemURL(id) + "/review";
    const others = entries.filter(entry => entry.writer_id !== writer);
    try {
      if (body === null) {
        await request(url, { method: "DELETE" });
        setEntries(others);
        setStatus("感想を削除しました。");
      } else {
        const response = await request(url, {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ body }),
        });
        const saved = parse(review, await response.json());
        setEntries([{ ...saved, item_missing: false }, ...others]);
        setStatus("感想を保存しました。");
      }
      write(null);
      forget("/api/reviews");
      forget("/api/writers/");
      forget(itemURL(id) + "/reviews");
    } catch (error) {
      setError(message(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="reviews" aria-label="感想">
      {heading && <h2 className="section-title">感想 <span className="count">{entries.length}</span></h2>}
      {editing && (
        <form className="review-editor" onSubmit={event => {
          event.preventDefault();
          if (draft?.trim()) void change(draft);
        }}>
          <textarea aria-label="自分の感想" rows={5} value={draft ?? ""} disabled={busy}
            placeholder="読んで思ったことを、ひとことでも。"
            onInput={event => write(event.currentTarget.value)} />
          <div className="row">
            <button className="button primary" disabled={busy || !draft?.trim()}>保存</button>
            {mine && <button className="button" type="button" disabled={busy} onClick={() => {
              write(null);
              setError("");
            }}>キャンセル</button>}
            <span className="quiet">{writer} として書きます。下書きはこのブラウザに残ります。</span>
          </div>
        </form>
      )}
      {error && <p role="alert">{error}</p>}
      <p role="status" className="quiet">{status}</p>
      {entries.map(entry => (
        <article key={entry.writer_id} className={entry.writer_id === writer ? "review mine" : "review"}>
          <header className="row">
            <strong className="writer">{entry.writer_id}</strong>
            <time className="quiet" dateTime={entry.updated_at}>{when(entry.updated_at)}</time>
            {entry.writer_id === writer && !editing && <span className="row end">
              <button className="button small" disabled={busy} onClick={() => { write(entry.body); setStatus(""); }}>編集</button>
              <button className="button small" disabled={busy} onClick={() => change(null)}>削除</button>
            </span>}
          </header>
          <p className="prose">{entry.body}</p>
        </article>
      ))}
      {entries.length === 0 && !editing && <p className="quiet">まだ感想はありません。</p>}
    </section>
  );
}

function BookTitle({ id }: { id: string }) {
  const result = useRequest(itemURL(id), item);
  return <a className="review-book" href={href.item(id)}>{result.kind === "ready" ? result.data.title : id}</a>;
}

function Feed({ url, empty, missing = false }: { url: string; empty: string; missing?: boolean }) {
  const result = useRequest(url, reviewList);
  const [removed, setRemoved] = useState<string[]>([]);
  const [error, setError] = useState("");
  if (result.kind === "loading") return <p role="status" className="quiet">感想を読み込んでいます…</p>;
  if (result.kind === "error") return <p role="alert">{result.message}</p>;
  const writer = result.data.current_writer_id;
  const entries = result.data.reviews.filter(entry => !removed.includes(entry.item_id + "\n" + entry.writer_id));
  async function remove(id: string) {
    if (!confirm("自分の感想を削除しますか？")) return;
    try {
      await request(itemURL(id) + "/review", { method: "DELETE" });
      setRemoved([...removed, id + "\n" + writer]);
      forget("/api/reviews");
      forget("/api/writers/");
    } catch (error) {
      setError(message(error));
    }
  }
  return (
    <div className="reviews">
      {error && <p role="alert">{error}</p>}
      {entries.length === 0 && <p className="quiet">{empty}</p>}
      {entries.map(entry => (
        <article key={entry.review_id ?? entry.item_id + "\n" + entry.writer_id} className={entry.writer_id === writer ? "review mine" : "review"}>
          <header className="row">
            {entry.item_missing ? <span className="review-book gone">{entry.item_id}</span> : <BookTitle id={entry.item_id} />}
            <strong className="writer">{entry.writer_id}</strong>
            {entry.version && <span>第{entry.version}版</span>}
            {entry.audience === "owner" && <span className="tag">作者だけが読めます</span>}
            <time className="quiet" dateTime={entry.updated_at}>{when(entry.updated_at)}</time>
            {missing && entry.writer_id === writer && <span className="row end">
              <button className="button small" onClick={() => remove(entry.item_id)}>削除</button>
            </span>}
          </header>
          <p className="prose">{entry.body}</p>
        </article>
      ))}
    </div>
  );
}

export function ReviewsPage({ missing }: { missing: boolean }) {
  const everyone = useRequest("/api/reviews", reviewList);
  const [mine, setMine] = useState(false);
  const writer = everyone.kind === "ready" ? everyone.data.current_writer_id : null;
  return (
    <div className="page narrow">
      <h1>感想</h1>
      <nav className="tabs" aria-label="感想の種類">
        <a href={href.reviews()} aria-current={!missing && !mine ? "page" : undefined} onClick={() => setMine(false)}>みんなの感想</a>
        <a href={href.reviews()} aria-current={!missing && mine ? "page" : undefined} onClick={() => setMine(true)}>自分の感想</a>
        <a href={href.reviews(true)} aria-current={missing ? "page" : undefined}>本が見つからない感想</a>
      </nav>
      {missing ? <>
        <p className="quiet">本棚から消えた本に付いていた感想です。同じ場所に別の本を置いても引き継ぎません。</p>
        <Feed url="/api/reviews/missing" empty="元の本が見つからない感想はありません。" missing />
      </> : mine
        ? writer && <Feed url={"/api/writers/" + encodeURIComponent(writer) + "/reviews"} empty="まだ感想を書いていません。本の詳細か、読んでいる画面から書けます。" />
        : <Feed url="/api/reviews" empty="まだ感想はありません。" />}
    </div>
  );
}
