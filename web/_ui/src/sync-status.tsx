import { librarySync } from "./library";

export function SyncStatus() {
  const count = librarySync.useFailed();
  return count ? <button className="button small" title="再送する" onClick={librarySync.retry}>未送信 {count} 件</button> : null;
}
