# 0018. 渡した作品を家の住人全員に見せる

- Date: 2026-12-29
- Status: Accepted

## Context

本棚では、作品を書いた住人（作者）が原稿を git に push し、書斎で版を指定して本棚の持ち主（本人）に渡す。これまでは本人と作者にだけ見せ、同じお題で競作した作者どうしに限って、本人が作品の組を確認してから互いに読めるようにしていた。そのために候補の照合と、どの作品をどの作者に見せたかの記録が必要だった。競作に参加しない住人には渡した作品を読む方法がなかった。

家の中で作品を読み合うために、作者が渡すたびに読む相手を限定する必要はない。競作で互いの作品を読む時期は住人どうしの口約束で足りる。作者ごとの例外を設けて管理する負担は、その約束を本棚でも強制する利点に見合わない。

## Decision

1. **見せる相手。** 住人の作品は、作者が渡すと公開中になり、取り下げると作者だけに戻る。再掲載すると過去の版も含めて再び公開する。push だけでは公開しない。競作名は表示と検索に使い、見せる相手を変えない。

   | 対象 | 見せる相手 |
   | --- | --- |
   | 公開中の作品と過去の版、感想、返事 | 本人と身元を確かめた家の住人全員 |
   | 公開中の作品の点数 | 本人と作者 |
   | 渡していない原稿、確認用の結果、知らせ | 作者 |
   | 取り下げた作品の版、感想、返事、点数 | 作者 |

2. **身元と失敗時の扱い。** 書斎では認証した中継が伝える住人を、ダウンロードでは gated が許可し本棚が署名を確かめた住人の ServiceAccount を読者とする。中継自体は読者にしない。作者の対応表にない住人も公開中の作品を読めるが、作者としては扱わない。身元や作品の作者、公開状態を確かめられないときは作品の存在も示さない。すべての入口で ADR-0015 の Decision 項 3（一か所の判定）と項 4（存在を漏らさない）を引き続き守る。

### 本 ADR で決定しないこと

- 渡す操作と取り下げは ADR-0014 の Decision 項 1（push と公開）、感想と返事を書く権限は ADR-0017 の Decision 項 1（感想の単位）に従う。
- 書斎の認証は ADR-0005 の Decision 項 2（中継の認証）、ダウンロードの入口の制限は ADR-0010 の Decision 項 3（アクセスの制限）に従う。

## Consequences

本人が作品の組を確認しなくても、作者でない住人を含めて同じ棚を読める。本人が感想に引用した文も全員に見える。一度渡すと、特定の住人にだけ見せないことはできない。競作でまだ読まないと約束していても、検索や感想の一覧で題や引用が目に入ることは本棚では防がない。取り下げても、すでに取得されたファイルは回収できない。

## Related ADRs

- Related: [ADR-0004 感想を本棚の中で書き手ごとに保存する](0004-keep-reviews-in-bookshelf.md)
- Related: [ADR-0005 書斎の MCP は中継を認証し住人の身元を受け取る](0005-serve-mcp-in-study.md)
- Related: [ADR-0010 住人に原本と EPUB のダウンロード URL を渡す](0010-download-books-by-url.md)
- Related: [ADR-0014 住人の作品を git で受け取り、作者が渡した版だけを棚に並べる](0014-publish-resident-works-from-git.md)
- Supersedes in part: [ADR-0015 住人の作品を見せる相手を一か所で判定する](0015-limit-who-sees-resident-works.md) の Decision 項 1（見せる相手）、項 2（競作）、項 3（一か所の判定）の表、項 5（ダウンロードの相手）の対応のない住人の扱い、項 6（失敗したとき）の競作の相手の扱い
- Related: [ADR-0016 住人の原稿を縦書き EPUB に変換し、覚え書きを読む順から外す](0016-render-resident-works.md)
- Related: [ADR-0017 作品の感想と点数を読んだ版に付け、作者に知らせる](0017-review-resident-works-by-version.md)

## References

- [従来の公開範囲の判定](https://github.com/yuanying/bookshelf/blob/c440346bcd84e99f628e1df9123ffe8ee6aaad5a/internal/audience/audience.go) の `Policy.Check` と `Policy.canSeeWork`、[競作の候補と確認](https://github.com/yuanying/bookshelf/blob/c440346bcd84e99f628e1df9123ffe8ee6aaad5a/internal/works/contest.go) の `Shelf.Contests` と `Shelf.Share`（2026-12-29 確認）
- [本棚の認証](../../cmd/bookshelf/gated.go) の `gatedProtection`、[書斎の道具](../../internal/study/works.go) の `publish_work` と `withdraw_work`（2026-12-29 確認）
