# 0003. メタデータを検索し NFS の索引を定期更新する

- Date: 2026-12-18
- Status: Accepted

## Context

本棚は読み取り専用の NFS にあり、アプリが書き込みを観測して索引を更新する構成ではない。検索で本を見つける用途と、住人が選んだ本文を取得して手元で調べる用途は別にある。

## Decision

1. **検索の対象。** 題、著者、あらすじ、タグを SQLite FTS5 の trigram で検索する。collection、著者、日付範囲、最低評価で絞り込み、整列とページ送りを提供する。本文は索引に入れない。
2. **更新の契機。** 起動時と一時間ごとに走査し、更新時刻とファイルサイズを使って差分を取り込む。Web に手動更新の操作を用意する。ファイル監視に依存しない。
3. **再構築。** 索引は本棚の原本から再生成できる派生データとする。感想とは別の SQLite ファイルに保存する。

### 本 ADR で決定しないこと

- 本文を取得して手元で調べる流れは ADR-0007 の Decision 項 2（連結できる平文）で扱う。
- 項目のメタデータは ADR-0002 の Decision 項 2（項目の境界）で扱う。

## Consequences

検索のために原本を毎回開かなくてよい。原本の変更が次の走査まで見えない時間を許容する。trigram の索引にはディスク領域が要り、三文字未満の検索語は trigram の一致検索だけでは扱えない。

## Related ADRs

- Related: [ADR-0002 出典ごとに取り込んだ本を共通の項目として扱う](0002-model-library-items.md)
- Related: [ADR-0004 感想を本棚の中で書き手ごとに保存する](0004-keep-reviews-in-bookshelf.md)
- Related: [ADR-0006 Web は gated を通し本人にだけ公開する](0006-gate-web-access.md)
- Related: [ADR-0007 MCP は本文を連結できる平文で返す](0007-return-paged-plain-text.md)

## References

- 本棚の NFS マウント設定（2026-12-18 確認）
- [SQLite FTS5 の The Trigram Tokenizer](https://sqlite.org/fts5.html#the_trigram_tokenizer)（2026-12-18 確認）
