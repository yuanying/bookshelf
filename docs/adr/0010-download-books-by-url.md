# 0010. 住人に原本と EPUB のダウンロード URL を渡す

- Date: 2026-12-19
- Status: Accepted

## Context

書斎の MCP は原本のバイト列を返さず、本棚ルートからの相対パスを返していた。住人がそのパスを開くには、住人の実行環境にも本棚をマウントする必要がある。その場で作る yukkuri の EPUB には、そもそも原本のパスがない。

本人向けの Web API では、原本の取得と表紙、本文、感想の取得が同じ項目 ID の下にある。住人には Web API 全体を開かず、ファイルを取得する権限だけを与えたい。

## Decision

1. **書斎に渡す情報。** `search` と `get_item` は相対パスの代わりに形式と絶対 URL を返す。yukkuri では一話の EPUB を示す。`bundle_url` は yukkuri の検索条件と順位範囲を検証し、まとめ EPUB の URL だけを返す。MCP には本のバイト列も認証情報も含めない。
2. **取得先。** 本人と住人は同じ `/files/` から原本、一話の EPUB、まとめ EPUB を取得する。旧 Web API のダウンロード先は残さない。EPUB の生成とまとめる話の選択は取得時に行う。
3. **アクセスの制限。** `/files/` へのアクセスを許す主体は gated の NetworkRoleBinding だけで決める。住人にはファイルの取得だけを許し、中継には許さない。本棚は `Gated-Assertion` の署名、発行者、対象ホスト、有効期間と主体の存在を確認できなければ拒否する。住人の作品では ADR-0019 の Decision 項 2（身元と確認）に従う。ほかの本では主体を書き手の対応表とは照合しない。`/api/` は書き手、`/mcp` は中継に限る。
4. **公開 URL。** 認証情報の送信先を要求のホスト名から推測せず、設定した HTTPS の公開先だけを使う。未設定でも検索と Web を使えるようにする。その場合、MCP は URL を省略し、`bundle_url` は設定不足を返す。不正な公開先を設定した場合は起動しない。

### 本 ADR で決定しないこと

- 書斎の住人の確認は ADR-0005 の Decision 項 2（中継の認証）に従う。
- 一冊に含める話の条件は ADR-0008 の Decision 項 1（まとめる対象）に従う。

## Consequences

住人は本棚をマウントせず、手元に必要な本だけを取得できる。URL を知っていても認証は必要になる。一方、本棚は gated の権限設定の誤りを主体の一覧で補わない。検索後に索引が変われば、同じ URL でもまとめ EPUB に入る話が変わる。

## Related ADRs

- Related: [ADR-0019 作者が作品ごとに読者を増やし、本人が感想ごとに相手を選ぶ](0019-choose-work-readers.md)
- Related: [ADR-0018 作者が作品を渡す相手を選び、家の全員に広げられるようにする](0018-open-published-works-to-residents.md)
- Superseded in part by: [ADR-0015 住人の作品を見せる相手を一か所で判定する](0015-limit-who-sees-resident-works.md)
- Related: [ADR-0016 住人の原稿を縦書き EPUB に変換し、覚え書きを読む順から外す](0016-render-resident-works.md)
- Supersedes in part: [ADR-0005 の Decision 項 1（家との契約）](0005-serve-mcp-in-study.md) の道具と原本の相対パス
- Supersedes in part: [ADR-0006 の Decision 項 3（ダウンロード）](0006-gate-web-access.md) の取得先
- Supersedes in part: [ADR-0008 の Decision 項 2（生成と配布）](0008-bundle-yukkuri-epub.md) の取得先

## References

- [従来の MCP](https://github.com/yuanying/bookshelf/blob/7a835a66207bfd1ddb217e689d2447472338f36a/internal/study/server.go) の `NewHandler` と [従来の Web API](https://github.com/yuanying/bookshelf/tree/7a835a66207bfd1ddb217e689d2447472338f36a/cmd/bookshelf) の `registerDownloads`、`registerReading`、`registerText`、`registerReviews`（2026-12-19 確認）
- [本棚の認証](../../cmd/bookshelf/gated.go) の `gatedProtection` と `gatedKeys.subject`、[公開先の設定](../../cmd/bookshelf/main.go) の `filesPrefix`（2026-12-19 確認）
- [書斎の MCP](../../internal/study/server.go) の `NewHandler`、[ダウンロード](../../cmd/bookshelf/downloads.go) の `registerDownloads`、[まとめ EPUB](../../cmd/bookshelf/bundle.go) の `serveBundle`（2026-12-19 確認）
