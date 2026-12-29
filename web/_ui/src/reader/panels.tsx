import { useEffect, useState } from "preact/hooks";
import type { SearchExcerpt, View } from "foliate-js/view.js";
import { editBookmark, removeBookmark, setReaderPrefs, type Bookmark, type ReaderPrefs } from "../library";
import { Reviews, type Quote } from "../reviews";
import { themes } from "./engine";

export function TOCPanel({ items, current, go }: {
  items: { label: string; href: string; depth: number }[];
  current: string;
  go: (href: string) => void;
}) {
  const [term, setTerm] = useState("");
  if (items.length === 0) return <p className="quiet">この本には目次がありません。</p>;
  return (
    <>
      {items.length > 10 && <input type="search" aria-label="章を探す" placeholder="章を探す"
        value={term} onInput={event => setTerm(event.currentTarget.value)} />}
      <ol className="toc" role="list">
        {items.filter(entry => entry.label.includes(term.trim())).map(entry => (
          <li key={entry.href + entry.label} style={{ paddingInlineStart: entry.depth + "em" }}>
            <button aria-current={entry.label === current ? "true" : undefined} onClick={() => go(entry.href)}>{entry.label}</button>
          </li>
        ))}
      </ol>
    </>
  );
}

export function MarksPanel({ bookID, marks, here, toggle, go }: {
  bookID: string;
  marks: Bookmark[];
  here: Bookmark[];
  toggle: () => void;
  go: (mark: Bookmark) => void;
}) {
  const sorted = [...marks].sort((a, b) => a.fraction - b.fraction);
  return (
    <>
      <button className="button primary block" onClick={toggle}>
        {here.length > 0 ? "この頁のしおりを外す" : "この頁にしおりを挟む"}
      </button>
      {sorted.length === 0 && <p className="quiet">しおりは何枚でも挟めます。名前とメモを付けておくと、あとで探しやすくなります。</p>}
      <ul className="mark-list" role="list">
        {sorted.map(mark => (
          <li key={mark.id} className="mark-card" data-here={here.includes(mark) ? "" : undefined}>
            <input className="mark-name" aria-label="しおりの名前" value={mark.name} placeholder="しおりの名前"
              onInput={event => editBookmark(bookID, mark.id, { name: event.currentTarget.value })} />
            <button className="mark-jump" onClick={() => go(mark)}>
              <span className="mark-percent">{Math.round(mark.fraction * 100)}%</span>
              <span className="quiet">{mark.excerpt}…</span>
            </button>
            <textarea aria-label="しおりのメモ" rows={2} placeholder="メモ" value={mark.note}
              onInput={event => editBookmark(bookID, mark.id, { note: event.currentTarget.value })} />
            <div className="row">
              <time className="quiet" dateTime={mark.created}>{new Date(mark.created).toLocaleDateString("ja-JP")}</time>
              <button className="button small end" onClick={() => removeBookmark(bookID, mark.id)}>外す</button>
            </div>
          </li>
        ))}
      </ul>
    </>
  );
}

type Found = { label: string; hits: { cfi: string; excerpt: SearchExcerpt }[] };

export function SearchPanel({ view, index, close }: { view: View; index?: number; close: () => void }) {
  const [query, setQuery] = useState("");
  const [asked, setAsked] = useState("");
  const [found, setFound] = useState<Found[]>([]);
  const [state, setState] = useState<"idle" | "searching" | "done">("idle");
  useEffect(() => {
    if (!asked) return;
    let current = true;
    setFound([]);
    setState("searching");
    (async () => {
      const hits: Found["hits"] = [];
      for await (const result of view.search({ query: asked, index })) {
        if (!current) return;
        if (result === "done") {
          if (hits.length) setFound([{ label: "", hits }]);
          setState("done");
        } else if ("cfi" in result) hits.push(result);
        else if ("subitems" in result) setFound(list => [...list, { label: result.label, hits: result.subitems }]);
      }
    })().catch(() => { if (current) setState("done"); });
    return () => {
      current = false;
      view.clearSearch();
    };
  }, [view, asked]);
  const total = found.reduce((sum, group) => sum + group.hits.length, 0);
  return (
    <>
      <form className="row" onSubmit={event => {
        event.preventDefault();
        setAsked(query.trim());
      }}>
        <input type="search" aria-label="本文を検索" placeholder="本文を検索" value={query} autofocus
          onInput={event => setQuery(event.currentTarget.value)} />
        <button className="button primary" disabled={!query.trim()}>検索</button>
      </form>
      <p role="status" className="quiet">
        {state === "searching" ? `探しています… ${total} 件` : state === "done" ? `${total} 件` : "この本の本文から探します。"}
      </p>
      {found.map((group, index) => (
        <section key={index} className="found">
          <h3>{group.label}</h3>
          <ul role="list">
            {group.hits.map(hit => (
              <li key={hit.cfi}>
                <button onClick={() => { void view.goTo(hit.cfi); close(); }}>
                  {hit.excerpt.pre}<mark>{hit.excerpt.match}</mark>{hit.excerpt.post}
                </button>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </>
  );
}

export function ReviewPanel({ id, story, quote }: { id: string; story: boolean; quote?: Quote }) {
  return (
    <>
      <p className="quiet">{story ? "この話の感想です。" : "この本の感想です。"}本文を選ぶと、引用を持ってこられます。</p>
      <Reviews id={id} heading={false} quote={quote} />
    </>
  );
}

function Choice<T extends string>({ label, value, options, change }: {
  label: string;
  value: T;
  options: [T, string][];
  change: (value: T) => void;
}) {
  return (
    <div className="setting">
      <span className="setting-label">{label}</span>
      <span className="segmented" role="group" aria-label={label}>
        {options.map(([option, name]) => (
          <button key={option} aria-pressed={value === option} onClick={() => change(option)}>{name}</button>
        ))}
      </span>
    </div>
  );
}

export function SettingsPanel({ prefs }: { prefs: ReaderPrefs }) {
  return (
    <div className="settings">
      <Choice label="組み方" value={prefs.writing} change={writing => setReaderPrefs({ writing })}
        options={[["vertical", "縦書き"], ["horizontal", "横書き"]]} />
      <Choice label="送り" value={prefs.flow} change={flow => setReaderPrefs({ flow })}
        options={[["paginated", "ページ"], ["scrolled", "スクロール"]]} />
      <div className="setting">
        <label className="setting-label" htmlFor="reader-size">文字の大きさ <output>{prefs.size}px</output></label>
        <input id="reader-size" type="range" min="13" max="32" step="1" value={prefs.size}
          onInput={event => setReaderPrefs({ size: Number(event.currentTarget.value) })} />
      </div>
      <div className="setting">
        <label className="setting-label" htmlFor="reader-leading">行間 <output>{prefs.leading.toFixed(1)}</output></label>
        <input id="reader-leading" type="range" min="1.3" max="2.6" step="0.1" value={prefs.leading}
          onInput={event => setReaderPrefs({ leading: Number(event.currentTarget.value) })} />
      </div>
      <Choice label="書体" value={prefs.font} change={font => setReaderPrefs({ font })}
        options={[["mincho", "明朝"], ["gothic", "ゴシック"], ["book", "本の指定"]]} />
      <Choice label="余白" value={prefs.margin} change={margin => setReaderPrefs({ margin })}
        options={[["narrow", "狭い"], ["normal", "標準"], ["wide", "広い"]]} />
      <div className="setting">
        <span className="setting-label">紙の色</span>
        <span className="swatches" role="group" aria-label="紙の色">
          {(Object.keys(themes) as ReaderPrefs["theme"][]).map(name => (
            <button key={name} aria-pressed={prefs.theme === name} onClick={() => setReaderPrefs({ theme: name })}
              style={{ background: themes[name].page, color: themes[name].ink }}>{themes[name].name}</button>
          ))}
        </span>
      </div>
      <dl className="keys">
        <dt>← →</dt><dd>ページ送り（縦書きは ← で進む）</dd>
        <dt>Space</dt><dd>次のページ</dd>
        <dt>b</dt><dd>しおりを挟む・外す</dd>
        <dt>t m / r s</dt><dd>目次・しおり・検索・感想・設定</dd>
        <dt>[ ]</dt><dd>前の話・次の話（ゆっくり）</dd>
      </dl>
    </div>
  );
}
