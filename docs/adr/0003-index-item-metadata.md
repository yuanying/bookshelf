# 0003. メタデータを検索し NFS の索引を定期更新する

- Date: 2026-12-18
- Status: Accepted

## Context

本棚は読み取り専用の NFS にあり、アプリが書き込みを観測して索引を更新する構成ではない。検索で本を見つける用途と、住人が選んだ本文を取得して手元で調べる用途は別にある。

yukkuri の作品を同期するツール `anko` は一覧ページの保存をやめ、作品と作者を SQLite の目録に保存する。本棚が一覧ページの不在を空の目録として扱ったため、再走査で yukkuri の全項目が索引から消えた。

## Decision

1. **検索の対象。** 題、著者、あらすじ、タグを SQLite FTS5 の trigram で検索する。collection、著者、日付範囲、最低評価で絞り込み、整列とページ送りを提供する。本文は索引に入れない。
2. **更新の契機。** 起動時と一時間ごとに走査し、更新時刻とファイルサイズを使って差分を取り込む。Web に手動更新の操作を用意する。ファイル監視に依存しない。
3. **再構築。** 索引は本棚の原本から再生成できる派生データとする。感想とは別の SQLite ファイルに保存する。
4. **yukkuri の更新。** NFS 上の SQLite を直接ロックしないように、走査ごとに `anko` の目録をローカルにコピーして読み取り専用で開く。目録を読めないときは、前回の項目と添付一覧を残し、ログと Web の本棚に理由を出す。他の collection の更新と起動は続ける。次に読めた走査で警告を解消する。

### 本 ADR で決定しないこと

- 本文を取得して手元で調べる流れは ADR-0007 の Decision 項 2（連結できる平文）で扱う。
- 項目のメタデータは ADR-0002 の Decision 項 2（項目の境界）で扱う。

## Consequences

検索のために原本を毎回開かなくてよい。原本の変更が次の走査まで見えない時間を許容する。trigram の索引にはディスク領域が要り、三文字未満の検索語は trigram の一致検索だけでは扱えない。

`anko` の表の構成に依存し、コピーの領域も必要になる。読み取りに失敗した間は yukkuri の情報が古いまま残る。

## Related ADRs

- Related: [ADR-0014 住人の作品を git で受け取り、作者が渡した版だけを棚に並べる](0014-publish-resident-works-from-git.md)
- Related: [ADR-0002 出典ごとに取り込んだ本を共通の項目として扱う](0002-model-library-items.md)
- Related: [ADR-0004 感想を本棚の中で書き手ごとに保存する](0004-keep-reviews-in-bookshelf.md)
- Related: [ADR-0006 Web は gated を通し本人にだけ公開する](0006-gate-web-access.md)
- Related: [ADR-0007 MCP は本文を連結できる平文で返す](0007-return-paged-plain-text.md)

## References

- yukkuri の `docs/adr/0002-sync-catalog-into-local-db.md` の Decision、`db/` の配置、本棚 v0.5.0 の `internal/catalog/yukkuri.go` の `scan.yukkuri` と `internal/catalog/index.go` の `Index.Scan`（2026-12-20 確認）

- 本棚の NFS マウント設定（2026-12-18 確認）
- [SQLite FTS5 の The Trigram Tokenizer](https://sqlite.org/fts5.html#the_trigram_tokenizer)（2026-12-18 確認）
