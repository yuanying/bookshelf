# 0008. 選んだ yukkuri の SS を縦書き EPUB にまとめる

- Date: 2026-12-18
- Status: Accepted

## Context

yukkuri の既存の生成物は作者別、匿名作品、月別で、評価順や任意の日付範囲を組み合わせた一冊は置かれていない。作品を同期するツール `anko` は本の生成時に未取得の作品をダウンロードする。本棚の原本は読み取り専用とする。

## Decision

1. **まとめる対象。** 最初の版は `collection=yukkuri` だけを対象とする。著者や日付範囲の条件と、評価（`good`）の最低値、上位件数、順位範囲を組み合わせて SS を選べる。一冊にまとめる件数に上限を設ける。
2. **生成と配布。** ADR-0010 の Decision 項 2（取得先）への要求で、選んだ SS を結果の順に一話一章の縦書き EPUB に組み立てる。手元の本文と画像を読み取るだけとし、`anko` の実行、原本への書き戻し、外部への取得をしない。挿絵は ADR-0007 の Decision 項 3（挿絵の位置と取得先）と同じ順で載せる。生成した EPUB は本人と住人が HTTP で受け取り、MCP には EPUB のバイト列を返さない。

### 本 ADR で決定しないこと

- テキストでの一括取得は ADR-0007 の Decision 項 2（連結できる平文）で扱う。
- Web の操作を誰に許すかは ADR-0006 の Decision 項 1（Web の入口）で扱う。

## Consequences

よく読む条件ごとに原本や生成済み EPUB を管理しなくてよい。生成のコストはダウンロード要求にかかる。本棚にまだない本文や画像は取り寄せない。

## Alternatives Considered

- **既存の作者別・月別 EPUB を出す。** 保存済みの本を返すだけで済むが、任意の日付範囲や評価で絞り込んだ一冊にはならない。

## Related ADRs

- Related: [ADR-0016 住人の原稿を縦書き EPUB に変換し、覚え書きを読む順から外す](0016-render-resident-works.md)
- Superseded in part by: [ADR-0010 住人に原本と EPUB のダウンロード URL を渡す](0010-download-books-by-url.md)

- Related: [ADR-0002 出典ごとに取り込んだ本を共通の項目として扱う](0002-model-library-items.md)
- Related: [ADR-0006 Web は gated を通し本人にだけ公開する](0006-gate-web-access.md)
- Related: [ADR-0007 MCP は本文を連結できる平文で返す](0007-return-paged-plain-text.md)

## References

- yukkuri の `docs/requirements.md` の「作品の取得」と「作者別の本・匿名作品の本」（2026-12-20 確認）

- [Web のルーティング](../../cmd/bookshelf/main.go) の `newHandler` と [ダウンロードの登録](../../cmd/bookshelf/downloads.go) の `registerDownloads`（2026-12-18 確認）
- yukkuri の `lib/anko.rb` の `Anko::AbstractEPub#create`、`Anko::DateEPub#create`、`Anko::SSDownloader` と、`book/authors/`、`book/date/` の生成物の区分（2026-12-18 に読み取り専用で確認）
