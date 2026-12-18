# 0001. Go の単一バイナリに Preact の画面を埋め込む

- Date: 2026-12-18
- Status: Accepted

## Context

本棚は同じデータをブラウザと家の住人へ提供する。既存の hshelf は Web アセットを埋め込んだバイナリをコンテナとして配布している。本棚も実行時に別のアセットサーバーや変換コマンドを置かない。

## Decision

1. **配布。** `yuanying/bookshelf` でコードを MIT ライセンスで公開する。Go の単一バイナリを distroless nonroot イメージに入れ、GHCR で配布する。本と感想は公開しない。
2. **実行時の構成。** フラグと環境変数で設定し、フラグを優先する。Web と MCP はポートを分ける。MCP には公式 Go SDK の Streamable HTTP を使う。
3. **Web アセット。** Preact、TypeScript、Vite で作り、Go バイナリに埋め込む。画面は hshelf の「資料室」を見本にする。
4. **保存と EPUB。** SQLite には pure Go の `modernc.org/sqlite` を使う。EPUB のメタデータを読む処理は ZIP と XML の Go 標準ライブラリで書く。

### 本 ADR で決定しないこと

- Web と MCP の認証は ADR-0005 の Decision 項 2（中継の認証）と ADR-0006 の Decision 項 1（Web の入口）で扱う。
- EPUB を合成する目的と範囲は ADR-0008 の Decision 項 1（まとめる対象）で扱う。

## Consequences

Web と MCP で項目の処理を共有でき、実行環境に Node は要らない。Go をビルドする前に Web アセットのビルドが必要になり、Web だけの変更でもイメージを作り直す。

## Alternatives Considered

- **React と Astryx。** hshelf と同じ Preact と「資料室」の見た目を採るため、別のデザインシステムは入れない。

## Related ADRs

- Related: [ADR-0005 書斎の MCP は中継を認証し住人の身元を受け取る](0005-serve-mcp-in-study.md)
- Related: [ADR-0006 Web は gated を通し本人にだけ公開する](0006-gate-web-access.md)
- Related: [ADR-0008 選んだ yukkuri の SS を縦書き EPUB にまとめる](0008-bundle-yukkuri-epub.md)

## References

- [hshelf ADR-0001](https://github.com/yuanying/hshelf/blob/v2.0.0/docs/adr/0001-rewrite-as-go-and-preact.md) の Decision 項 2（サーバー）と項 3（ブラウザ）、[`Dockerfile`](https://github.com/yuanying/hshelf/blob/v2.0.0/Dockerfile) のビルド段と実行段、[`go.mod`](https://github.com/yuanying/hshelf/blob/v2.0.0/go.mod) の `modernc.org/sqlite`（2026-12-18 確認）
- [MCP Go SDK の `NewStreamableHTTPHandler`](https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk/mcp#NewStreamableHTTPHandler)（2026-12-18 確認）
