# 0005. 書斎の MCP は中継を認証し住人の身元を受け取る

- Date: 2026-12-18
- Status: Accepted

## Context

家には本を読むための書斎があり、部屋にいる住人に道具を出せる。mcp-relay の OAuth 上流には住人 ID が渡らず、本棚は感想の書き手を区別できない。内部サービス上流には道具の呼び出し時だけ住人 ID と部屋 ID が届く。初期化や道具の一覧取得にはどちらも付かない。

中継のトークンと両 ID、応答に含まれる本の本文を通信経路で守る必要がある。Web の入口で使う gated は、ServiceAccount のトークンを TokenReview で確認し、署名付きで主体を本棚に伝えられる。

## Decision

1. **家との契約。** 本棚の MCP は書斎 `study` の道具として mcp-relay 経由で出す。公開する道具は `search`、`get_item`、`bundle_url`、`get_text`、`list_reviews`、`write_review`、`delete_review` とする。検索結果には項目 ID とメタデータ、ADR-0010 の Decision 項 1（書斎に渡す情報）で定めたダウンロード情報を含める。原本のバイト列は返さない。
2. **中継の認証。** Web と同じポートの `https://books.fraction.jp/mcp` を使う。中継は gated 向けの ServiceAccount トークンを Bearer で送り、gated が TokenReview を行う。本棚はすべての要求で `Gated-Assertion` の署名、発行者、対象ホスト、有効期間を検証する。`sub` が設定した中継の主体と一致したときだけ要求を受け付ける。設定漏れや検証失敗なら拒否する。
   - mcp-relay の ADR-0006 が定める上流専用の audience とは異なり、本棚には gated の audience を使う。このトークンは gated 全体で認証に使える。中継の ServiceAccount に許可するのは `books.fraction.jp` の `/mcp` だけとし、専用の NetworkRoleBinding 以外にこの主体への NetworkRoleBinding を追加しない。
   - 本棚は中継の認証後にだけ `Kutara-Resident` と `Kutara-Room` を信頼する。初期化や一覧取得には住人 ID と部屋 ID を求めない。読み取りを含むすべての道具の呼び出しでは、両 ID が一意に確かめられ、部屋が書斎のときだけ実行する。書き手はその呼び出しの住人 ID とし、道具の引数では指定させない。ADR-0006 の Decision 項 1（Web の入口）で本人に割り当てた `yuanying` は住人 ID として受け付けない。
3. **接続条件。** 部屋と住人の確認は家が行い、中継は識別子を内部サービス上流だけに渡す。OAuth 上流には渡さない。中継が内部サービスとして接続でき、トークンと識別子を保護できる経路がそろうまで、家には本棚の道具を登録しない。

### 本 ADR で決定しないこと

- 感想の読み書きの権限は ADR-0004 の Decision 項 2（身元と公開範囲）で扱う。
- 中継のヘッダ名と内部通信の設定は mcp-relay の担当に委ねる。本棚の認証要件を緩めて既存の OAuth 上流に登録しない。

## Consequences

中継から gated までの通信を公開証明書による HTTPS で保護でき、本棚に TokenReview の権限を与えずに済む。一方、gated が停止すると Web に加えて MCP も使えない。

本棚が OAuth 認可サーバーを運用せず、住人ごとの感想を扱える。中継だけで一覧を取得できる一方、中継が住人と部屋を伝えられなければ本の検索もできない。

## Alternatives Considered

- **住人ごとの個人用 MCP。** 住人を識別できるが、書斎にいるときだけ使える道具にはならない。

## Related ADRs

- Related: [ADR-0019 作者が作品ごとに読者を増やし、本人が感想ごとに相手を選ぶ](0019-choose-work-readers.md)
- Related: [ADR-0018 作者が作品を渡す相手を選び、家の全員に広げられるようにする](0018-open-published-works-to-residents.md)
- Superseded in part by: [ADR-0014 住人の作品を git で受け取り、作者が渡した版だけを棚に並べる](0014-publish-resident-works-from-git.md)
- Superseded in part by: [ADR-0017 作品の感想と点数を読んだ版に付け、作者に知らせる](0017-review-resident-works-by-version.md)
- Related: [ADR-0015 住人の作品を見せる相手を一か所で判定する](0015-limit-who-sees-resident-works.md)
- Superseded in part by: [ADR-0010 住人に原本と EPUB のダウンロード URL を渡す](0010-download-books-by-url.md)

- Related: [mcp-relay ADR-0006 内部サービスには中継の ServiceAccount で接続し、道具の呼び出しに住人と部屋を添える](https://github.com/yuanying/mcp-relay/blob/v0.1.4/docs/adr/0006-authenticate-internal-services.md)（2026-12-18 確認）
- Related: [ADR-0001 Go の単一バイナリに Preact の画面を埋め込む](0001-go-and-preact.md)
- Related: [ADR-0004 感想を本棚の中で書き手ごとに保存する](0004-keep-reviews-in-bookshelf.md)
- Related: [ADR-0006 Web は gated を通し本人にだけ公開する](0006-gate-web-access.md)
- Related: [ADR-0007 MCP は本文を連結できる平文で返す](0007-return-paged-plain-text.md)

## References

- fleet-infra の `apps/penelope/house/house.json` の `study` と `mcp.servers`（2026-12-18 確認）
- mcp-relay v0.1.4 の [README「内部サービス（本棚）」](https://github.com/yuanying/mcp-relay/blob/v0.1.4/README.md#内部サービス本棚) と [internalService.tools](https://github.com/yuanying/mcp-relay/blob/v0.1.4/internal/relay/internal.go)（2026-12-18 確認）
- Penelope の [residentId](https://github.com/yuanying/penelope/blob/75cae14e78c0a4bbfa1f4fb4f676e510541e33ea/packages/house/src/input.ts)（2026-12-18 確認）
- gated v0.6.4 の [ServiceAccount の認証「受け付けた token は落とし、主体を `Gated-Assertion` で伝える」](https://github.com/yuanying/gated/blob/v0.6.4/docs/adr/0039-serviceaccount-subject-and-tokenreview.md)、[転送時の `rewrite`](https://github.com/yuanying/gated/blob/v0.6.4/internal/proxy/proxy.go)、[パス認可の `pathMatches`](https://github.com/yuanying/gated/blob/v0.6.4/internal/authz/authz.go)（2026-12-18 確認）
- [Kubernetes 認証の TokenReview](https://kubernetes.io/docs/reference/access-authn-authz/authentication/#webhook-token-authentication)（2026-12-18 確認）
