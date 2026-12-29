# 0009. 小説を本棚のブラウザ画面で読む

- Date: 2026-12-19
- Status: Accepted

## Context

本棚では項目ごとに感想を残す。原本を別のアプリで読む方法では、本文の一節を引用するたびに本棚に戻り、同じ項目を開き直す。特に `yukkuri` は一話ずつに感想が付くが、まとめてダウンロードした EPUB は複数の話を含む。

本人が本棚で探して読む対象は小説である。Kindle の本と変換済みのなろう系小説には EPUB がある。`yukkuri` は一話の本文と挿絵から縦書き EPUB を生成できる。平文ではルビや挿絵を含む紙面を再現できない。

## Decision

1. **取り込みの範囲。** Web と MCP の共通の索引を `kindle`、`narou`、`yukkuri` に限る。技術書とコミックは原本の形式にかかわらず取り込まない。既存の感想は項目が見つからない感想として残す。ADR-0002 の Decision 項 1（取り込みの範囲）と項 4（項目 ID）のうち、`tech` と `comics` に関する決定だけを置き換える。
2. **読む画面。** ADR-0006 の Decision 項 2（画面の役割）のうち、リーダーを作らない決定を置き換える。原本の EPUB と一話分の生成 EPUB を同じリーダーで開く。縦書きの組版、本文検索、本文中の位置の指定を一つの仕組みで扱える foliate-js を使う。感想と読書記録は表示中の項目に結び付ける。
3. **本と画面の境界。** 本棚の認証済みセッションと読書記録を守る。EPUB のページは本棚と同じオリジンのフレームに表示するため、画面の Content Security Policy でスクリプトの取得元を本棚に限る（`script-src 'self'`）。書籍内のスクリプトは許可しない。表示できない本でも制限を緩めず、原本のダウンロードを残す。本人の認証に失敗したら原本も生成 EPUB も渡さない。
4. **読書記録。** 本棚の同期 API を導入するまでは、しおり、読書位置、読書状態、手動のコレクションをブラウザの `localStorage` に保存する。感想の下書きも項目別にブラウザに置く。保存した感想は従来どおりサーバーに置く。

### 本 ADR で決定しないこと

- 端末間の同期 API と競合の扱いは、後で本棚の Web API の設計時に決める。利用できる API は README の「目録の JSON API」と「感想の JSON API」に記す。
- Web の認証は ADR-0006 の Decision 項 1（Web の入口）、感想の保存は ADR-0004 の Decision 項 1（保存単位）で扱う。

## Consequences

本人は本棚を離れずに読み進め、選択した一節をその話の感想に追記できる。読みかけの本を同じブラウザで再開できる一方、別の端末には読書記録が移らない。サイトデータを消すと記録と下書きは失われる。EPUB の描画にはブラウザ側で本を展開するメモリが必要になる。変換済み EPUB がない `narou` の作品も検索と感想の対象だが、読む画面では開けない。

## Related ADRs

- Superseded in part by: [ADR-0014 住人の作品を git で受け取り、作者が渡した版だけを棚に並べる](0014-publish-resident-works-from-git.md)
- Related: [ADR-0016 住人の原稿を縦書き EPUB に変換し、覚え書きを読む順から外す](0016-render-resident-works.md)
- Related: [ADR-0017 作品の感想と点数を読んだ版に付け、作者に知らせる](0017-review-resident-works-by-version.md)
- Related: [ADR-0012 読書記録をサーバーに保存して書き手ごとに同期する](0012-sync-library.md)
- Supersedes in part: [ADR-0002 出典ごとに取り込んだ本を共通の項目として扱う](0002-model-library-items.md)
- Supersedes in part: [ADR-0006 Web は gated を通し本人にだけ公開する](0006-gate-web-access.md)
- Related: [ADR-0004 感想を本棚の中で書き手ごとに保存する](0004-keep-reviews-in-bookshelf.md)
- Related: [ADR-0008 選んだ yukkuri の SS を縦書き EPUB にまとめる](0008-bundle-yukkuri-epub.md)

## References

- [索引の更新](../../internal/catalog/index.go) の `Index.Scan`、[感想の保存](../../internal/reviews/store.go) の `Store.Missing`（2026-12-19 確認）
- [読む画面の API](../../cmd/bookshelf/reading.go) の `registerReading`、[Web の配信](../../cmd/bookshelf/main.go) の `withoutForeignScripts` と `newHandler`（2026-12-19 確認）
- [EPUB の表示](../../web/_ui/src/reader/engine.ts) の `openView` と `restoreLocation`、[読書記録](../../web/_ui/src/library.ts) の `changeReading` と `changeShelves`（2026-12-19 確認）
- [読む画面の検証](../../web/_ui/e2e/reader.e2e.ts) の「本に入っているスクリプトは読む画面で動かない」「引用は保存済みの自分の感想の末尾に足す」（2026-12-19 確認）
- [README の目録の JSON API](../../README.md#目録の-json-api) と [感想の JSON API](../../README.md#感想の-json-api)（2026-12-19 確認）
