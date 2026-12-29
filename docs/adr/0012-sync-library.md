# 0012. 読書記録をサーバーに保存して書き手ごとに同期する

- Date: 2026-12-20
- Status: Accepted

## Context

本棚は本人が Web で読む本と感想をサーバーから取り寄せる。一方、読書状態、最後の位置、しおり、手動のコレクション、正規表現の規則はブラウザにしか保存していなかった。PC でしおりを挟んでもスマホには現れず、別々に使ってきた端末にはそれぞれ記録がある。

## Decision

1. **正本と持ち主。** Web の読書記録、手動のコレクション、規則の正本を感想と同じ永続領域に置く。感想と同じ認証で書き手を確かめ、本人の記録だけを読み書きさせる。認証や書き手の対応付けに失敗したら読み書きさせない。MCP には公開しない。読む画面の設定は画面の大きさに合わせるため、感想の下書きは保存前のため端末に残す。
2. **競合の単位。** 本ごとの読書状態と最後の位置、開いた日、読了日を一組とする。しおり、手動のコレクション、規則はそれぞれ一つずつ扱う。単位ごとに端末での変更時刻が新しい変更だけを採る。サーバーより大幅に進んだ時刻はサーバーの時刻に丸める。削除も変更として残し、古い再送では復活させない。変更の配信順は端末の時計に依存させない。
3. **端末の写し。** ブラウザは変更をすぐに送り、送れなかった変更を再送できるように残す。本棚を開いたときとタブに戻ったときに正本を取り直す。以前の端末ごとの記録は初回だけ取り込み、記録の日付がなければ取り込み時刻を使う。これは ADR-0009 の Decision 項 4（読書記録）と ADR-0011 の Decision 項 3（保存）で期限を同期 API の導入までとした保存方法の後を定める。

### 本 ADR で決定しないこと

- 変更の形式と大きさの上限は README の「読書記録の同期の JSON API」で扱う。

## Consequences

端末を替えても同じ位置から読める。片方でページを進め、もう片方でしおりを直しても両方残る。一方、同じコレクションを二つの端末で編集すると、別々の本を加えても片方の編集しか残らない。端末の時計のずれは競合の結果に影響する。削除の印も永続領域を使う。

## Related ADRs

- Related: [ADR-0015 住人の作品を見せる相手を一か所で判定する](0015-limit-who-sees-resident-works.md)
- Related: [ADR-0017 作品の感想と点数を読んだ版に付け、作者に知らせる](0017-review-resident-works-by-version.md)
- Related: [ADR-0009 小説を本棚のブラウザ画面で読む](0009-read-novels-in-the-browser.md)
- Related: [ADR-0011 コレクションの規則をシリーズの自動推定より優先する](0011-prefer-collection-rules.md)

## References

- [同期前の読書記録](https://github.com/yuanying/bookshelf/blob/725a59d743b0e314ed37c98265c1db65c17f9dda/web/_ui/src/library.ts) の `changeReading`、`changeShelves`、`saveRule`（2026-12-20 確認）
- [Web の配信](../../cmd/bookshelf/main.go) の `newHandler`、[感想の保存](../../internal/reviews/store.go) の `Store.Put`（2026-12-20 確認）
- [同期 API](../../cmd/bookshelf/library.go) の `registerLibrary`、[読書記録の保存](../../internal/reviews/library.go) の `Store.Apply`、[端末の写し](../../web/_ui/src/library-sync.ts) の `syncLibrary`（2026-12-20 確認）
- [README の読書記録の同期の JSON API](../../README.md#読書記録の同期の-json-api)（2026-12-20 確認）
