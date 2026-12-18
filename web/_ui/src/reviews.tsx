import { useState } from "preact/hooks";
import { parse } from "valibot";
import { itemURL, message, request, review, reviewList, useRequest, type ReviewList } from "./api";

export function Reviews({ id }: { id?: string }) {
  const result = useRequest(id ? itemURL(id) + "/reviews" : "/api/reviews/missing", reviewList);
  if (result.kind === "loading") return <p role="status">感想を読み込んでいます…</p>;
  if (result.kind === "error") return <p role="alert">{result.message}</p>;
  return <Entries id={id} initial={result.data} />;
}

function Entries({ id, initial }: { id?: string; initial: ReviewList }) {
  const writer = initial.current_writer_id;
  const [entries, setEntries] = useState(initial.reviews);
  const mine = entries.find(entry => entry.writer_id === writer);
  const [draft, setDraft] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");

  async function change(itemID: string, body: string | null) {
    if (body === null && !confirm("自分の感想を削除しますか？")) return;
    setBusy(true);
    setError("");
    setStatus("");
    const url = itemURL(itemID) + "/review";
    const others = entries.filter(entry => entry.item_id !== itemID || entry.writer_id !== writer);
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
      setDraft(null);
    } catch (error) {
      setError(message(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="reviews" aria-label="感想">
      {id && <div className="grid-head"><h2>感想</h2><span>{entries.length} 件</span></div>}
      {id && (!mine || draft !== null) && (
        <form className="panel" onSubmit={e => {
          e.preventDefault();
          if (draft?.trim()) void change(id, draft);
        }}>
          <label>自分の感想 <span className="notice">{writer}</span>
            <textarea aria-label="自分の感想" rows={4} value={draft ?? ""} disabled={busy}
              onInput={e => setDraft(e.currentTarget.value)} />
          </label>
          <div className="actions">
            <button className="action primary" disabled={busy || !draft?.trim()}>保存</button>
            {mine && <button className="action" type="button" disabled={busy} onClick={() => {
              setDraft(null);
              setError("");
            }}>キャンセル</button>}
          </div>
        </form>
      )}
      {error && <p role="alert">{error}</p>}
      <p role="status" className="notice">{status}</p>
      {!id && entries.length === 0 && <p className="notice">元の本が見つからない感想はありません。</p>}
      {entries.map(entry => (
        <article key={entry.item_id + "/" + entry.writer_id} className="panel">
          <header className="actions">
            <strong>{entry.writer_id}</strong>
            <time className="notice" dateTime={entry.updated_at}>
              {new Date(entry.updated_at).toLocaleString("ja-JP", { timeZone: "Asia/Tokyo" })}
            </time>
            {entry.item_missing && <span className="notice">{entry.item_id}</span>}
            {entry.writer_id === writer && draft === null && <>
              {id && !entry.item_missing && <button className="action" disabled={busy}
                onClick={() => { setDraft(entry.body); setStatus(""); }}>編集</button>}
              <button className="action" disabled={busy} onClick={() => change(entry.item_id, null)}>削除</button>
            </>}
          </header>
          <p className="prose">{entry.body}</p>
        </article>
      ))}
    </section>
  );
}
