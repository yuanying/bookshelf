# 0005. 書斎の MCP は中継を認証し住人の身元を受け取る

- Date: 2026-12-18
- Status: Accepted

## Context

家には本を読むための書斎があり、部屋にいる住人に道具を出せる。既存の mcp-relay の OAuth 上流への呼び出しでは、上流に住人 ID が渡らない。その経路のままでは、本棚は感想の書き手を区別できない。

## Decision

1. **家との契約。** 本棚の MCP は書斎 `study` の道具として mcp-relay 経由で出す。公開する道具は `search`、`get_item`、`get_text`、`list_reviews`、`write_review`、`delete_review` とする。検索結果には項目 ID とメタデータ、利用できる原本の本棚ルート相対パスを含める。原本のバイト列は返さない。
2. **中継の認証。** 本棚専用の audience を指定した、中継の projected ServiceAccount トークンを Bearer で受け取る。TokenReview が認証済みであることと、audience と中継の ServiceAccount が設定と一致することを確かめる。本棚は認証を通った要求の住人 ID・部屋 ID だけを信頼し、書斎の住人 ID を書き手にする。道具の引数では書き手を指定させない。照合不能、設定漏れ、識別子の欠落、書斎以外からの呼び出しは拒否する。
3. **接続条件。** 部屋と住人の確認は家が行い、中継は識別子を内部サービス上流だけに渡す。OAuth 上流には渡さない。中継が内部サービスとして接続でき、トークンと識別子を保護できる経路がそろうまで、家には本棚の道具を登録しない。

### 本 ADR で決定しないこと

- 感想の読み書きの権限は ADR-0004 の Decision 項 2（身元と公開範囲）で扱う。
- 中継のヘッダ名と内部通信の設定は mcp-relay の担当に委ねる。本棚の認証要件を緩めて既存の OAuth 上流に登録しない。

## Consequences

本棚が OAuth 認可サーバーを運用せず、住人ごとの感想を扱える。家との接続には mcp-relay 側の内部サービス対応が必要で、それまでは書斎に道具を出せない。

## Alternatives Considered

- **住人ごとの個人用 MCP。** 住人を識別できるが、書斎にいるときだけ使える道具にはならない。

## Related ADRs

- Related: [ADR-0001 Go の単一バイナリに Preact の画面を埋め込む](0001-go-and-preact.md)
- Related: [ADR-0004 感想を本棚の中で書き手ごとに保存する](0004-keep-reviews-in-bookshelf.md)
- Related: [ADR-0007 MCP は本文を連結できる平文で返す](0007-return-paged-plain-text.md)

## References

- fleet-infra の `apps/penelope/house/house.json` の `study` と `mcp.servers`（2026-12-18 確認）
- mcp-relay v0.1.2 の `cmd/mcp-relay/main.go` の `config.valid` と `internal/relay/mcp.go` の上流要求（2026-12-18 確認）
- [Kubernetes 認証の TokenReview](https://kubernetes.io/docs/reference/access-authn-authz/authentication/#webhook-token-authentication)（2026-12-18 確認）
