import { useLayoutEffect, useState } from "preact/hooks";
import * as v from "valibot";
import { AudienceChanged, audience, formatDate, load, message, request, useRequest } from "./api";
import { drafts } from "./library";
import { Audience } from "./parts";
import { href } from "./router";

const editions = v.array(v.object({ version: v.number(), published_at: v.string() }));
const readers = v.optional(v.array(v.object({ id: v.string(), name: v.string(), first_version: v.number() })));
export const feedback = v.object({
  readers, author: v.optional(v.string()), house: v.optional(v.array(v.string())),
  first_house_version: v.optional(v.number()),
  reviews: v.array(v.object({
    id: v.string(), audience, readers, version: v.number(), body: v.string(), updated_at: v.string(),
    quote: v.optional(v.string()), position: v.optional(v.string()), version_missing: v.optional(v.boolean()),
    reply: v.optional(v.object({ body: v.string(), updated_at: v.string() })),
  })),
  scores: v.optional(v.array(v.object({ version: v.number(), score: v.number() }))),
});
type Feedback = v.InferOutput<typeof feedback>;
type Entry = Feedback["reviews"][number];
export type Passage = { quote: string; position: string };
export const workURL = (id: string) => "/api/works/" + encodeURIComponent(id);

function send(url: string, method: string, data?: unknown) {
  return request(url, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) });
}

function Score({ id, version, initial }: { id: string; version: number; initial?: number }) {
  const [saved, setSaved] = useState(initial);
  const [input, setInput] = useState(String(initial ?? ""));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const label = `第${version}版の点数`;
  async function save(score?: number) {
    setBusy(true);
    setError("");
    try {
      const url = workURL(id) + "/scores/" + version;
      if (score === undefined) await send(url, "DELETE");
      else await send(url, "PUT", { score });
      setSaved(score);
      setInput(String(score ?? ""));
    } catch (e) { setError(message(e)); }
    finally { setBusy(false); }
  }
  return <form className="row" onSubmit={event => { event.preventDefault(); void save(Number(input)); }}>
    <span role="status">{saved === undefined ? "点数なし" : `${saved} 点`}</span>
    <input type="number" min="0" max="100" required inputMode="numeric" placeholder="0〜100" aria-label={label}
      value={input} disabled={busy} onInput={event => setInput(event.currentTarget.value)} />
    <button className="button small" aria-label={label + "を保存"} disabled={busy || !input || Number(input) === saved}>保存</button>
    {saved !== undefined && <button type="button" className="button small" disabled={busy} onClick={() => save()}>点数なしに戻す</button>}
    {error && <p role="alert">{error}</p>}
  </form>;
}

const draftSchema = v.object({ author_only: v.optional(v.boolean()), body: v.string(), quote: v.optional(v.string()), position: v.optional(v.string()) });
type Draft = v.InferOutput<typeof draftSchema>;

function readDraft(key: string, body = ""): Draft {
  try { return v.parse(draftSchema, JSON.parse(drafts.get(key) ?? "null")); }
  catch { return { body }; }
}

function Editor({ id, version, entry, passage, consumed, done, cancel, scope, changed, people }: {
  people: Feedback;
  scope: Entry["audience"]; changed?: () => Promise<void>;
  id: string; version: number; entry?: Entry; passage?: Passage; consumed?: () => void;
  done: (body: string, created?: Entry) => void; cancel?: () => void;
}) {
  const key = JSON.stringify([id, version, entry?.id]);
  const [draft, setDraft] = useState(() => readDraft(key, entry?.body));
  const selected = entry?.readers ?? people.readers?.filter(r => r.first_version <= version) ?? [];
  const target = !entry && draft.author_only ? "owner" : scope;
  const others = target === "house" ? people.house ?? [] : target === "chosen" ? selected.map(r => r.name) : [];
  const names = ["あなた", people.author ?? "作者", ...others].join("・");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  function write(next: Draft) {
    setDraft(next);
    drafts.set(key, next.body || next.quote ? JSON.stringify(next) : null);
  }
  useLayoutEffect(() => {
    if (!passage || busy) return;
    if (!draft.quote || confirm("下書きの引用を選んだ文に置き換えますか？")) write({ ...draft, ...passage });
    consumed?.();
  }, [passage, busy]);
  async function save() {
    setBusy(true);
    setError("");
    const url = workURL(id) + "/reviews";
    try {
      let created: Entry | undefined;
      if (entry) await send(url + "/" + encodeURIComponent(entry.id), "PUT", { body: draft.body });
      else {
        const response = await send(url, "POST", { ...draft, version, audience: scope,
          readers: scope === "chosen" ? selected.map(r => r.id) : undefined });
        created = v.parse(feedback.entries.reviews.item, await response.json());
      }
      write({ body: "" });
      done(draft.body, created);
    } catch (e) {
      if (e instanceof AudienceChanged && changed) {
        try {
          await changed();
          setError("公開範囲が変わりました。下書きと読める相手を確認して、もう一度送ってください。");
        } catch (error) { setError(message(error)); }
      } else setError(message(e));
    }
    finally { setBusy(false); }
  }
  return <form className="review-editor" onSubmit={event => { event.preventDefault(); void save(); }}>
    {!entry && <label>感想の公開範囲
      <select value={draft.author_only ? "author" : "all"} disabled={busy}
        onChange={event => write({ ...draft, author_only: event.currentTarget.value === "author" })}>
        <option value="all">読める人全員</option>
        <option value="author">作者だけ</option>
      </select>
    </label>}
    <div aria-live="polite">
      {target !== "chosen" && <strong>{target === "house" ? "家の全員が読めます" : "作者だけが読めます"}</strong>}
      {(target !== "house" || people.house) && <div>{names}が読めます</div>}
    </div>
    {!entry && <p className="quiet">第{version}版への感想です。下書きはこのブラウザに残ります。</p>}
    {draft.quote && <blockquote className="prose">{draft.quote} <button type="button" className="button small" disabled={busy}
      onClick={() => write({ body: draft.body, author_only: draft.author_only })}>引用を外す</button></blockquote>}
    <textarea aria-label={entry ? "感想を編集" : "自分の感想"} rows={3} value={draft.body} disabled={busy}
      placeholder="読んで思ったことを、ひとことでも。" onInput={event => write({ ...draft, body: event.currentTarget.value })} />
    <div className="row">
      <button className="button primary" disabled={busy || !draft.body.trim()}>{entry ? "変更を保存" : "感想を送る"}</button>
      {cancel && <button type="button" className="button" disabled={busy} onClick={() => { write({ body: "" }); cancel(); }}>キャンセル</button>}
    </div>
    {error && <p role="alert">{error}</p>}
  </form>;
}

type Props = { id: string; version: number; panel?: boolean; passage?: Passage; consumed?: () => void };

export function WorkReviews(props: Props) {
  const url = workURL(props.id);
  const list = useRequest(props.panel ? null : url + "/versions", editions);
  const result = useRequest(url + "/reviews", feedback);
  // Keep the editor mounted, including when local storage isn't available.
  const [updated, setUpdated] = useState<{ id: string; data: Feedback }>();
  async function refreshScope() {
    const current = await load(url + "/reviews", feedback);
    setUpdated({ id: props.id, data: current });
  }
  if (result.kind === "error") return <p role="alert">{result.message}</p>;
  if (result.kind !== "ready") return <p role="status">感想を読み込んでいます…</p>;
  const data = result.data;
  const people = updated?.id === props.id ? updated.data : data;
  const first = people.first_house_version;
  const chosen = people.readers?.some(r => r.first_version <= props.version);
  return <>
    {list.kind === "error" && <p role="alert">{list.message}</p>}
    <section className="reviews">
      {!props.panel && <h2 className="section-title">版と点数 <Audience scope={first ? "house" : people.readers?.length ? "chosen" : "owner"} /></h2>}
      {!props.panel && people.readers?.map(r => <div className="quiet" key={r.id}>{r.name}は第{r.first_version}版から読めます</div>)}
      {(props.panel ? [{ version: props.version, published_at: "" }] : list.kind === "ready" ? list.data : []).map(({ version, published_at }) =>
        <div className="row edition" key={version}>
          {published_at && <><a href={href.edition(props.id, version)}>第{version}版を読む</a>
            <time className="quiet" dateTime={published_at}>{formatDate(published_at)}</time></>}
          <Score id={props.id} version={version} initial={data.scores?.find(s => s.version === version)?.score} />
        </div>)}
    </section>
    <Comments {...props} initial={data.reviews} changed={refreshScope}
      people={people} scope={first && props.version >= first ? "house" : chosen ? "chosen" : "owner"} />
  </>;
}

function Comments({ id, version, panel, passage, consumed, initial, scope, changed, people }: Props & {
  people: Feedback;
  initial: Entry[]; scope: Entry["audience"]; changed: () => Promise<void>;
}) {
  const [entries, setEntries] = useState(initial);
  const [editing, edit] = useState("");
  const [error, setError] = useState("");
  async function remove(entry: Entry) {
    if (!confirm("この感想を返事ごと削除しますか？")) return;
    try {
      await send(workURL(id) + "/reviews/" + encodeURIComponent(entry.id), "DELETE");
      drafts.set(JSON.stringify([id, entry.version, entry.id]), null);
      setEntries(all => all.filter(e => e.id !== entry.id));
    } catch (e) { setError(message(e)); }
  }
  return <section className="reviews" aria-label="作品の感想">
    {!panel && <h2 className="section-title">感想 <span className="count">{entries.length}</span></h2>}
    <Editor key={version} people={people} id={id} version={version} scope={scope} changed={changed} passage={passage} consumed={consumed}
      done={(_, created) => { if (created) setEntries(all => [created, ...all]); }} />
    {error && <p role="alert">{error}</p>}
    {entries.map(entry => <article key={entry.id} className="review mine">
      <header className="row">
        <strong>第{entry.version}版</strong>
        {entry.audience === "chosen" && <span>選んだ住人：{entry.readers?.map(r => r.name).join("・")}</span>}
        {entry.audience === "owner" && <span className="tag">作者だけが読めます</span>}
        <time className="quiet" dateTime={entry.updated_at}>{formatDate(entry.updated_at)}</time>
        {entry.version_missing ? <span>この版は開けません</span> : <a href={href.edition(id, entry.version, entry.quote ? entry.id : undefined)}>
          {entry.quote ? "引用した行へ" : "この版を読む"}</a>}
      </header>
      {entry.quote && <blockquote className="prose">{entry.quote}</blockquote>}
      {editing === entry.id ? <Editor people={people} id={id} version={entry.version} entry={entry} scope={entry.audience} cancel={() => edit("")} done={body => {
        setEntries(all => [{ ...entry, body, updated_at: new Date().toISOString() }, ...all.filter(e => e.id !== entry.id)]);
        edit("");
      }} /> : <>
        <p className="prose">{entry.body}</p>
        <div className="row">
          {!entry.version_missing && <button className="button small" onClick={() => edit(entry.id)}>編集</button>}
          <button className="button small" onClick={() => remove(entry)}>削除</button>
        </div>
      </>}
      {entry.reply && <div className="reply"><strong>作者の返事</strong> · {formatDate(entry.reply.updated_at)}<p className="prose">{entry.reply.body}</p></div>}
    </article>)}
  </section>;
}
