# 0005. 書斎の MCP は中継を認証し住人の身元を受け取る

- Date: 2026-12-18
- Status: Accepted

## Context

家には本を読むための書斎があり、部屋にいる住人に道具を出せる。mcp-relay の OAuth 上流には住人 ID が渡らず、本棚は感想の書き手を区別できない。内部サービス上流には道具の呼び出し時だけ住人 ID と部屋 ID が届く。初期化や道具の一覧取得にはどちらも付かない。

## Decision

1. **家との契約。** 本棚の MCP は書斎 `study` の道具として mcp-relay 経由で出す。公開する道具は `search`、`get_item`、`get_text`、`list_reviews`、`write_review`、`delete_review` とする。検索結果には項目 ID とメタデータ、利用できる原本の本棚ルート相対パスを含める。原本のバイト列は返さない。
2. **中継の認証。** 本棚専用の audience を指定した、中継の projected ServiceAccount トークンを Bearer で受け取る。すべての要求で TokenReview が認証済みであることと、audience と中継の ServiceAccount が設定と一致することを確かめる。照合不能や設定漏れなら拒否する。初期化や一覧取得には住人 ID と部屋 ID を求めない。読み取りを含むすべての道具の呼び出しでは、両 ID が一意に確かめられ、部屋が書斎のときだけ実行する。書き手はその呼び出しの住人 ID とし、道具の引数では指定させない。ADR-0006 の Decision 項 1（Web の入口）で本人に割り当てた `yuanying` は住人 ID として受け付けない。
3. **接続条件。** 部屋と住人の確認は家が行い、中継は識別子を内部サービス上流だけに渡す。OAuth 上流には渡さない。中継が内部サービスとして接続でき、トークンと識別子を保護できる経路がそろうまで、家には本棚の道具を登録しない。

### 本 ADR で決定しないこと

- 感想の読み書きの権限は ADR-0004 の Decision 項 2（身元と公開範囲）で扱う。
- 中継のヘッダ名と内部通信の設定は mcp-relay の担当に委ねる。本棚の認証要件を緩めて既存の OAuth 上流に登録しない。

## Consequences

本棚が OAuth 認可サーバーを運用せず、住人ごとの感想を扱える。中継だけで一覧を取得できる一方、中継が住人と部屋を伝えられなければ本の検索もできない。

## Alternatives Considered

- **住人ごとの個人用 MCP。** 住人を識別できるが、書斎にいるときだけ使える道具にはならない。

## Related ADRs

- Related: [ADR-0001 Go の単一バイナリに Preact の画面を埋め込む](0001-go-and-preact.md)
- Related: [ADR-0004 感想を本棚の中で書き手ごとに保存する](0004-keep-reviews-in-bookshelf.md)
- Related: [ADR-0006 Web は gated を通し本人にだけ公開する](0006-gate-web-access.md)
- Related: [ADR-0007 MCP は本文を連結できる平文で返す](0007-return-paged-plain-text.md)

## References

- fleet-infra の `apps/penelope/house/house.json` の `study` と `mcp.servers`（2026-12-18 確認）
- mcp-relay v0.1.4 の [README「内部サービス（本棚）」](https://github.com/yuanying/mcp-relay/blob/v0.1.4/README.md#内部サービス本棚) と [internalService.tools](https://github.com/yuanying/mcp-relay/blob/v0.1.4/internal/relay/internal.go)（2026-12-18 確認）
- Penelope の [residentId](https://github.com/yuanying/penelope/blob/75cae14e78c0a4bbfa1f4fb4f676e510541e33ea/packages/house/src/input.ts)（2026-12-18 確認）
- [Kubernetes 認証の TokenReview](https://kubernetes.io/docs/reference/access-authn-authz/authentication/#webhook-token-authentication)（2026-12-18 確認）
