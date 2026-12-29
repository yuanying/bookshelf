import { SyncStatus } from "../sync-status";
import { useEffect, useRef, useState } from "preact/hooks";
import type { View } from "foliate-js/view.js";
import * as CFI from "foliate-js/epubcfi.js";
import { item, itemURL, message, readableURL, useRequest, type Item } from "../api";
import { useBooks } from "../books";
import {
  addBookmark, moved, opened, removeBookmark, setStatus, toBrief, useLibrary, useReaderPrefs,
  type Bookmark,
} from "../library";
import type { Quote } from "../reviews";
import { neighbors, storyHref, type Neighbors } from "../queue";
import { goBack, href, navigate } from "../router";
import { plainTitle, volumeLabel } from "../series";
import { applyPrefs, flattenTOC, openView, restoreLocation, themes, type Gesture, type Place } from "./engine";
import { WorkReviews, feedback, workURL, type Passage } from "../works";
import { bodyIndex, workFraction } from "./work-location";
import { Icon } from "./icons";
import { linkStories } from "./story-links";
import { MarksPanel, ReviewPanel, SearchPanel, SettingsPanel, TOCPanel } from "./panels";
import "./reader.css";

const panels = { toc: "目次", marks: "しおり", search: "検索", review: "感想", settings: "設定" } as const;
export type Panel = keyof typeof panels;

const shelfCache = "bookshelf-books-v1";
const keptBooks = 6;

/**
 * Fetches the EPUB, reporting progress. An original is kept in the browser's cache
 * and only revalidated on the next visit, so a 10 MB book is transferred once.
 */
async function download(url: string, signal: AbortSignal, progress: (fraction: number) => void) {
  const cache = "caches" in globalThis ? await caches.open(shelfCache).catch(() => null) : null;
  const kept = await cache?.match(url);
  const stamp = kept?.headers.get("Last-Modified");
  const response = await fetch(url, { signal, headers: stamp ? { "If-Modified-Since": stamp } : undefined, cache: "no-store" });
  if (kept && response.status === 304) return kept.blob();
  if (!response.ok) throw new Error("download failed: " + response.status);
  const total = Number(response.headers.get("Content-Length"));
  let blob: Blob;
  if (!response.body || !total) blob = await response.blob();
  else {
    const chunks: Uint8Array<ArrayBuffer>[] = [];
    let received = 0;
    for (const reader = response.body.getReader(); ;) {
      const { done, value } = await reader.read();
      if (done) break;
      chunks.push(value);
      received += value.length;
      progress(received / total);
    }
    blob = new Blob(chunks);
  }
  const modified = response.headers.get("Last-Modified");
  if (cache && modified) {
    await cache.put(url, new Response(blob, { headers: { "Last-Modified": modified } })).catch(() => undefined);
    const urls = await cache.keys();
    await Promise.all(urls.slice(0, Math.max(0, urls.length - keptBooks)).map(old => cache.delete(old)));
  }
  return blob;
}

function onPage(mark: Bookmark, place: Place) {
  try {
    const at = CFI.collapse(mark.cfi);
    return CFI.compare(at, CFI.collapse(place.cfi)) >= 0 && CFI.compare(at, CFI.collapse(place.cfi, true)) <= 0;
  } catch {
    return false;
  }
}

export function Reader({ id, at, version, review }: { id: string; at: string | null; version?: number; review?: string }) {
  const result = useRequest(itemURL(id), item);
  const comments = useRequest(review ? workURL(id) + "/reviews" : null, feedback);
  if (result.kind === "loading") return <p role="status" className="reader-note">本を開いています…</p>;
  if (result.kind === "error") return <p role="alert" className="reader-note">{result.message} <a href="/">本棚に戻る</a></p>;
  const url = readableURL(result.data);
  if (!url) {
    return <p className="reader-note">この本はここでは読めません。<a href={href.item(id)}>詳細に戻る</a></p>;
  }
  const edition = result.data.version && (version ?? result.data.version);
  let passage: Passage | undefined;
  if (review) {
    if (comments.kind === "loading") return <p role="status">感想を読み込んでいます…</p>;
    const entry = comments.kind === "ready" && comments.data.reviews.find(e => e.id === review && e.version === edition);
    if (!entry || entry.version_missing || !entry.quote || !entry.position) {
      return <p role="alert">引用した版を開けません。<a href={href.item(id)}>詳細に戻る</a></p>;
    }
    passage = { quote: entry.quote, position: entry.position };
  }
  return <Book key={JSON.stringify([id, edition, review])} book={result.data} url={edition ? url + "?version=" + edition : url}
    version={edition} at={at} passage={passage} />;
}

function Book({ book, url, at, version, passage }: {
  book: Item; url: string; at: string | null; version?: number; passage?: Passage;
}) {
  const id = book.id;
  const brief = toBrief(book);
  const story = book.collection === "yukkuri";
  const prefs = useReaderPrefs();
  const library = useLibrary();
  const reading = library.readings[id];
  const { books } = useBooks();
  const [file, setFile] = useState<Blob | null>(null);
  const [received, setReceived] = useState(0);
  const [error, setError] = useState("");
  const [place, setPlace] = useState<Place | null>(null);
  const [wide] = useState(() => matchMedia("(min-width: 1100px)").matches);
  const [panel, setPanel] = useState<Panel | null>(story && wide ? "review" : null);
  const [chrome, setChrome] = useState(true);
  const [pending, setPending] = useState<Quote>();
  const [selected, setSelected] = useState("");
  const [position, setPosition] = useState<string>();
  const [quoted, setQuoted] = useState<Passage>();
  const [notes, setNotes] = useState(false);
  const [missing, setMissing] = useState(false);
  const [previous] = useState(reading?.last?.version);
  const [ended, setEnded] = useState(false);
  const [around, setAround] = useState<Neighbors | null>(null);
  const [view, setView] = useState<View | null>(null);
  const stage = useRef<HTMLDivElement>(null);
  const last = useRef<Place | null>(null);
  const turning = useRef(false);
  const queued = useRef<"next" | "prev" | null>(null);
  const vertical = prefs.writing === "vertical";
  const series = books?.seriesOf.get(id);
  const nextVolume = series?.volumes[series.volumes.findIndex(volume => volume.id === id) + 1];
  const marksHere = place ? (reading?.bookmarks ?? []).filter(mark => onPage(mark, place)) : [];

  useEffect(() => {
    document.title = plainTitle(book.title, book.collection) + " · 本棚";
    return () => { document.title = "本棚"; };
  }, [book.title]);

  useEffect(() => {
    const controller = new AbortController();
    download(url, controller.signal, setReceived).then(setFile, error => {
      if (!controller.signal.aborted) setError(message(error));
    });
    return () => controller.abort();
  }, [url]);

  useEffect(() => {
    if (wide || !view) return;
    const timer = setTimeout(() => setChrome(false), 3000);
    return () => clearTimeout(timer);
  }, [view]);

  useEffect(() => {
    if (!story) return;
    const controller = new AbortController();
    neighbors(book, controller.signal).then(setAround, () => setAround(null));
    return () => controller.abort();
  }, [id]);

  // The view ignores a turn that arrives while it is still turning, so the newest request waits for it.
  async function turn(direction: "next" | "prev") {
    if (!view) return;
    if (turning.current) {
      queued.current = direction;
      return;
    }
    if (!notes && direction === "next" && view.renderer.atEnd) {
      setEnded(true);
      return;
    }
    setEnded(false);
    if (!wide) setChrome(false);
    turning.current = true;
    try {
      await (direction === "next" ? view.next() : view.prev());
    } finally {
      turning.current = false;
    }
    const next = queued.current;
    queued.current = null;
    if (next) void act.current.turn(next);
  }

  function toggleBookmark() {
    if (!place || notes) return;
    if (marksHere.length > 0) marksHere.forEach(mark => removeBookmark(id, mark.id));
    else addBookmark(brief, { version, cfi: place.cfi, fraction: place.fraction, label: place.label || plainTitle(book.title, book.collection) }, place.excerpt);
  }

  function quote() {
    const lines = selected.split(/\n+/).map(line => "> " + line.trim()).join("\n");
    if (version && position) setQuoted({ quote: selected, position });
    else setPending({ text: lines, consumed: () => setPending(undefined) });
    view?.deselect();
    setSelected("");
    setPanel("review");
  }

  // Moving between stories replaces the page, so "back" returns to the list they came from.
  function leave(to: string) {
    navigate(to, { replace: true });
  }

  function nextStory() {
    if (!around?.next) return;
    if (place?.atEnd) setStatus(brief, "finished");
    leave(storyHref(around.next.id));
  }

  const act = useRef({ turn, toggleBookmark, setPanel, panel, vertical, chrome, around, nextStory });
  act.current = { turn, toggleBookmark, setPanel, panel, vertical, chrome, around, nextStory };

  useEffect(() => {
    const host = stage.current;
    if (!file || !host) return;
    let current = true;
    let opening: View | null = null;
    const gesture = (gesture: Gesture) => {
      const now = act.current;
      if (gesture === "center") setChrome(shown => !shown);
      else if (gesture === "next" || gesture === "prev") void now.turn(gesture);
      else void now.turn((gesture === "left") === now.vertical ? "next" : "prev");
    };
    const key = (event: KeyboardEvent) => {
      const now = act.current;
      const target = event.target;
      if (event.metaKey || event.ctrlKey || event.altKey) return;
      if (target instanceof HTMLElement && target.matches("input, textarea, select")) {
        if (event.key === "Escape") target.blur();
        return;
      }
      if (target instanceof HTMLElement && target.matches("button, summary, a") && (event.key === " " || event.key === "Enter")) return;
      const open = (name: Panel) => now.setPanel(now.panel === name ? null : name);
      switch (event.key) {
        case "ArrowLeft": void now.turn(now.vertical ? "next" : "prev"); break;
        case "ArrowRight": void now.turn(now.vertical ? "prev" : "next"); break;
        case " ": void now.turn(event.shiftKey ? "prev" : "next"); break;
        case "ArrowDown": case "PageDown": case "j": void now.turn("next"); break;
        case "ArrowUp": case "PageUp": case "k": void now.turn("prev"); break;
        case "b": now.toggleBookmark(); break;
        case "t": open("toc"); break;
        case "m": open("marks"); break;
        case "/": open("search"); break;
        case "r": open("review"); break;
        case "s": open("settings"); break;
        case "]": now.nextStory(); break;
        case "[": if (now.around?.prev) navigate(storyHref(now.around.prev.id), { replace: true }); break;
        case "Escape": if (now.panel) now.setPanel(null); else setChrome(shown => !shown); break;
        default: return;
      }
      event.preventDefault();
    };
    addEventListener("keydown", key);
    const target = !version && at?.startsWith("toc:") ? at.slice(4)
      : at ? reading?.bookmarks.find(mark => mark.cfi === at) ?? { cfi: at, fraction: reading?.last?.fraction ?? 0 }
      : version && version !== book.version ? undefined : reading?.last;
    const start = last.current ?? target ?? (version ? bodyIndex : story ? 1 : null);
    openView(host, file, prefs, start, {
      place(next) {
        if (!current) return;
        last.current = next;
        setPlace(next);
        setEnded(false);
        moved(brief, { version, cfi: next.cfi, fraction: next.fraction, label: next.label });
      },
      gesture,
      key,
      load: story ? linkStories : undefined,
      work: version ? {
        notes: open => { if (current) { setNotes(open); setEnded(false); } },
        passage: last.current ? undefined : passage,
        missing: () => { if (current) setMissing(true); },
      } : undefined,
      selected: (text, cfi) => { if (current) { setSelected(text); setPosition(cfi); } },
    }).then(opened => {
      opening = opened;
      if (!current) {
        opened.close();
        return;
      }
      setView(opened);
      if (at) navigate(version ? href.edition(id, version) : href.read(id), { replace: true });
    }, () => {
      if (current) setError("この EPUB を開けませんでした。原本をダウンロードして別のアプリで確かめてください。");
    });
    opened(brief);
    return () => {
      current = false;
      removeEventListener("keydown", key);
      opening?.close();
      opening?.remove();
      setView(null);
    };
  }, [file, prefs.writing]);

  useEffect(() => {
    if (view) applyPrefs(view, prefs);
  }, [view, prefs]);

  const theme = themes[prefs.theme];
  const percent = Math.round((place?.fraction ?? reading?.last?.fraction ?? 0) * 100);
  const finished = reading?.status === "finished";
  const atEnd = place?.atEnd ?? false;

  return (
    <div className="reader" data-theme={prefs.theme} data-chrome={chrome ? "shown" : "hidden"} data-panel={panel ?? undefined}
      data-story={story ? "" : undefined} style={{ "--page": theme.page, "--ink": theme.ink, "--link": theme.link }}>
      <header className="reader-top">
        <button className="icon-button" aria-label="戻る" title="戻る" onClick={() => goBack(href.item(id))}><Icon name="back" /></button>
        <a className="reader-title" href={href.item(id)} title="本の詳細">
          <strong>{plainTitle(book.title, book.collection)}</strong>
          {version ? <span className="edition-label">第{version}版{version !== book.version ? ` · 最新は第${book.version}版` :
            previous && previous < version ? " · 新しい版" : ""}</span> : <span>{story ? book.authors?.join("、") || "匿名" : place?.label}</span>}
        </a>
        <SyncStatus />
        <nav className="reader-tools" aria-label="読書の道具">
          {(Object.keys(panels) as Panel[]).map(name => (
            <button key={name} className="icon-button" aria-pressed={panel === name} aria-label={panels[name]} title={panels[name]}
              onClick={() => setPanel(panel === name ? null : name)}><Icon name={name} /></button>
          ))}
          <button className="icon-button ribbon-button" aria-pressed={marksHere.length > 0} disabled={!place || notes}
            aria-label={marksHere.length > 0 ? "この頁のしおりを外す" : "この頁にしおりを挟む"}
            title={marksHere.length > 0 ? "この頁のしおりを外す (b)" : "この頁にしおりを挟む (b)"} onClick={toggleBookmark}>
            <Icon name="ribbon" />
          </button>
        </nav>
      </header>

      <div className="reader-body">
        <div className="reader-stage">
          {marksHere.length > 0 && <span className="ribbon" aria-hidden="true" />}
          <div className="reader-view" ref={stage} />
          <span className="reader-mini" aria-hidden="true">{percent}%</span>
          {!view && !error && <p role="status" className="reader-note">
            {file ? "組版しています…" : `本を取り寄せています… ${received ? Math.round(received * 100) + "%" : ""}`}
          </p>}
          {error && <p role="alert" className="reader-note">{error} <a href={href.item(id)}>詳細に戻る</a></p>}
          {notes && <div className="selection-bar">
            <button className="button small primary" onClick={() => { if (view && place) void restoreLocation(view, place, true); }}>本文に戻る</button>
          </div>}
          {missing && <div role="status" className="end-card">
            <p>引用した行を特定できないため、この版の先頭を開きました。</p>
            <blockquote className="prose">{passage?.quote}</blockquote>
            <button className="button small" onClick={() => setMissing(false)}>閉じる</button>
          </div>}
          {!notes && selected && <div className="selection-bar">
            <button className="button small primary" onClick={quote}>引用して感想へ</button>
            <button className="button small" onClick={() => {
              if (place) addBookmark(brief, { version, cfi: place.cfi, fraction: place.fraction, label: place.label || plainTitle(book.title, book.collection) }, selected.slice(0, 48));
              view?.deselect();
              setSelected("");
            }}>しおりにする</button>
          </div>}
          {!notes && !missing && !selected && (ended || (atEnd && !version)) && view && <aside className="end-card" data-open={ended ? "" : undefined} aria-label="読み終わり">
            <p className="end-title">{story ? "この話はここまで" : "この本はここまで"}</p>
            <div className="row">
              <button className="button small" aria-pressed={finished}
                onClick={() => setStatus(brief, finished ? "reading" : "finished")}>{finished ? "読了 ✓" : "読了にする"}</button>
              <button className="button small" onClick={() => setPanel("review")}>感想を書く</button>
              {story && around?.next && <button className="button small primary" onClick={nextStory}>次の話へ</button>}
              {nextVolume && series && <a className="button small primary" href={href.read(nextVolume.id)}
                onClick={() => setStatus(brief, "finished")}>次の巻へ：{volumeLabel(series.name, nextVolume.title)}</a>}
            </div>
            {story && around?.next && <p className="quiet">次：{around.next.title}</p>}
          </aside>}
        </div>

        {panel && <aside className="reader-panel" aria-label={panels[panel]}>
          <header className="row">
            <h2>{panels[panel]}</h2>
            <button className="icon-button end" aria-label="閉じる" title="閉じる (Esc)" onClick={() => setPanel(null)}><Icon name="close" /></button>
          </header>
          <div className="panel-scroll">
            {panel === "toc" && <TOCPanel items={flattenTOC(view?.book.toc)} current={place?.label ?? ""}
              go={target => { void view?.goTo(target); if (!wide) setPanel(null); }} />}
            {panel === "marks" && <MarksPanel bookID={id} marks={reading?.bookmarks ?? []} here={marksHere}
              toggle={toggleBookmark} go={mark => { if (view) void restoreLocation(view, mark, !!version); if (!wide) setPanel(null); }} />}
            {panel === "search" && view && <SearchPanel view={view} index={version ? bodyIndex : undefined} close={() => { if (!wide) setPanel(null); }} />}
            {panel === "review" && (version
              ? <WorkReviews id={id} version={version} panel passage={quoted} consumed={() => setQuoted(undefined)} />
              : <ReviewPanel id={id} story={story} quote={pending} />)}
            {panel === "settings" && <SettingsPanel prefs={prefs} />}
          </div>
        </aside>}
      </div>

      <footer className="reader-bottom">
        {story && <button className="button small" disabled={!around?.prev}
          onClick={() => around?.prev && leave(storyHref(around.prev.id))} title="前の話 ([)">前の話</button>}
        <label className="reader-progress">
          <span className="visually-hidden">読んでいる位置</span>
          <input type="range" min="0" max="1000" dir={vertical ? "rtl" : "ltr"} disabled={!view}
            value={Math.round((place?.fraction ?? 0) * 1000)}
            onChange={event => {
              const value = Number(event.currentTarget.value) / 1000;
              if (version && view) void workFraction(view, value);
              else void view?.goToFraction(value);
            }} />
        </label>
        <span className="reader-percent">{percent}%{story && around && <> · {around.position} / {around.total}</>}</span>
        {story && <button className="button small" disabled={!around?.next} onClick={nextStory} title="次の話 (])">次の話</button>}
      </footer>
    </div>
  );
}
