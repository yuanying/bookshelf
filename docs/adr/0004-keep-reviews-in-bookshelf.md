# 0004. 感想を本棚の中で書き手ごとに保存する

- Date: 2026-12-18
- Status: Accepted

## Context

本の原本は読み取り専用の NFS にある。一方、感想は本人と家の住人が書き加える。booklogs の記事は公開する文章であり、本棚の感想と同じ公開範囲にする必要はない。

## Decision

1. **保存単位。** 項目と書き手の組に対して感想一件を持つ。同じ組への書き込みは上書きし、本文と最終更新時刻を保存する。感想は本棚の外の書き込み可能な永続領域に置き、索引の再作成で消さない。
2. **身元と公開範囲。** 住人の作品の感想は ADR-0019 の Decision 項 3（感想の相手）に従う。ほかの本では、本棚の認可済み利用者は全員の感想を読める。書き込みと削除は認証から得た書き手 ID の感想に限る。書き手 ID が確定しなければ、入力された ID で代用せず操作を拒否する。booklogs と共通する名義は同じ綴りにそろえるが、自動公開や同期はしない。

### 本 ADR で決定しないこと

- 書き手 ID の認証元は ADR-0005 の Decision 項 2（中継の認証）と ADR-0006 の Decision 項 1（Web の入口）で扱う。

## Consequences

索引を捨てても感想は残る。感想用の領域には別途バックアップが要る。本棚の外から感想は読めず、同じ書き手が一つの項目へ複数の感想を並べたり編集履歴を読んだりする用途には対応しない。

## Alternatives Considered

- **booklogs と連携する。** 選んだ文章だけを後から公開できる余地は残し、最初から公開リポジトリに書く構成にはしない。

## Related ADRs

- Related: [ADR-0019 作者が作品ごとに読者を増やし、本人が感想ごとに相手を選ぶ](0019-choose-work-readers.md)
- Related: [ADR-0018 作者が作品を渡す相手を選び、家の全員に広げられるようにする](0018-open-published-works-to-residents.md)
- Superseded in part by: [ADR-0015 住人の作品を見せる相手を一か所で判定する](0015-limit-who-sees-resident-works.md)
- Superseded in part by: [ADR-0017 作品の感想と点数を読んだ版に付け、作者に知らせる](0017-review-resident-works-by-version.md)
- Related: [ADR-0014 住人の作品を git で受け取り、作者が渡した版だけを棚に並べる](0014-publish-resident-works-from-git.md)
- Related: [ADR-0003 メタデータを検索し NFS の索引を定期更新する](0003-index-item-metadata.md)
- Related: [ADR-0005 書斎の MCP は中継を認証し住人の身元を受け取る](0005-serve-mcp-in-study.md)
- Related: [ADR-0006 Web は gated を通し本人にだけ公開する](0006-gate-web-access.md)

## References

- [booklogs の書き手設定](https://github.com/yuanying/booklogs/blob/537f602c0c38c44a25bf02e952dbba61701638b1/data/authors.toml) の `mana`、`yuanying`、`ritsuko` と [公開サイト](https://www.fraction.jp/booklogs/)（2026-12-18 確認）
- 本棚の NFS マウント設定（2026-12-18 確認）
