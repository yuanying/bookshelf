import { render } from "preact";
import { useEffect } from "preact/hooks";
import { Book } from "./book";
import { Collections } from "./collections";
import { SyncStatus } from "./sync-status";
import { librarySync, usePreference } from "./library";
import { Reader } from "./reader/reader";
import { ReviewsPage } from "./reviews";
import { href, useRoute } from "./router";
import { Shelf } from "./shelf";
import "./style.css";

const appearances = ["auto", "light", "dark"] as const;
const appearanceNames = { auto: "自動", light: "明るい", dark: "暗い" };

function App() {
  const route = useRoute();
  const [appearance, setAppearance] = usePreference("bookshelf.appearance", appearances);
  useEffect(() => {
    document.documentElement.dataset.appearance = appearance;
  }, [appearance]);
  const ready = librarySync.useReady();
  if (!ready) return <p className="page" role="status">読書記録を読み込んでいます… <button className="button small" onClick={librarySync.retry}>再試行</button></p>;
  if (route.page === "read") return <Reader id={route.id} at={route.at} />;
  const section = route.page === "item" ? "shelf" : route.page;
  return (
    <>
      <a href="#main" className="skip">本文へ</a>
      <header className="topbar">
        <a href="/" className="brand"><span className="brand-mark" aria-hidden="true" />本棚</a>
        <nav className="sections" aria-label="画面">
          <a href="/" aria-current={section === "shelf" ? "page" : undefined}>本棚</a>
          <a href={href.collections()} aria-current={section === "collections" ? "page" : undefined}>コレクション</a>
          <a href={href.reviews()} aria-current={section === "reviews" ? "page" : undefined}>感想</a>
        </nav>
        <SyncStatus />
        <button className="button small appearance" title="画面の明るさ"
          onClick={() => setAppearance(appearances[(appearances.indexOf(appearance) + 1) % appearances.length])}>
          {appearanceNames[appearance]}
        </button>
      </header>
      <main id="main">
        {route.page === "item" ? <Book key={route.id} id={route.id} />
          : route.page === "collections" ? <Collections {...route} />
            : route.page === "reviews" ? <ReviewsPage missing={route.missing} />
              : <Shelf search={route.search} />}
      </main>
    </>
  );
}

const root = document.getElementById("app");
if (root) render(<App />, root);
