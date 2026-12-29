# 0006. Web は gated を通し本人にだけ公開する

- Date: 2026-12-18
- Status: Accepted

## Context

本棚には公開しない原本と感想がある。本人はブラウザで本を探し、原本を落とし、自分の感想を管理する。既存の hshelf の配置は gated Ingress を使っている。

## Decision

1. **Web の入口。** `books.fraction.jp` は gated Ingress を通し、Web は `github:yuanying` にのみ許可する。同じホストとポートの `/mcp` は中継専用とする。本人には `/mcp` を許可せず、中継には `/api/` を許可しない。原本、メタデータ、感想と更新操作を直接のサービス経路で公開しない。本棚は署名済みの `Gated-Assertion` を検証し、許可した `sub` を設定の対応表から書き手 ID に変換する。対応表では `github:yuanying` を `yuanying` に対応させる。署名検証やマッピングができなければ、保護された操作を拒否する。データに触れない稼働確認は認証の対象にしない。
2. **画面の役割。** 検索と絞り込み、表紙とあらすじを含む詳細、原本の形式の選択、全員の感想の閲覧と本人の感想の編集・削除、まとめ EPUB、索引の手動更新を提供する。読む画面は ADR-0009 の Decision 項 2（読む画面）で追加した。
3. **ダウンロード。** ADR-0010 の Decision 項 2（取得先）で定めた URL から項目に登録された形式の原本を変換せず返す。指定した形式がなければ別形式の変換やパスの推測をしない。

### 本 ADR で決定しないこと

- 書斎からの接続は ADR-0005 の Decision 項 1（家との契約）と項 2（中継の認証）で扱う。
- まとめ EPUB の対象は ADR-0008 の Decision 項 1（まとめる対象）で扱う。

## Consequences

本人は既存の認証経路で利用でき、住人の MCP の身元と Web の身元を混同しない。gated を使わず本棚のデータを操作する Web クライアントは対象外になる。

## Related ADRs

- Related: [ADR-0014 住人の作品を git で受け取り、作者が渡した版だけを棚に並べる](0014-publish-resident-works-from-git.md)
- Superseded in part by: [ADR-0010 住人に原本と EPUB のダウンロード URL を渡す](0010-download-books-by-url.md)

- Superseded in part by: [ADR-0009 小説を本棚のブラウザ画面で読む](0009-read-novels-in-the-browser.md)

- Related: [ADR-0001 Go の単一バイナリに Preact の画面を埋め込む](0001-go-and-preact.md)
- Related: [ADR-0003 メタデータを検索し NFS の索引を定期更新する](0003-index-item-metadata.md)
- Related: [ADR-0004 感想を本棚の中で書き手ごとに保存する](0004-keep-reviews-in-bookshelf.md)
- Related: [ADR-0005 書斎の MCP は中継を認証し住人の身元を受け取る](0005-serve-mcp-in-study.md)
- Related: [ADR-0008 選んだ yukkuri の SS を縦書き EPUB にまとめる](0008-bundle-yukkuri-epub.md)

## References

- [本棚の認証](../../cmd/bookshelf/gated.go) の `gatedProtection`（2026-12-18 確認）
- [Web のルーティング](../../cmd/bookshelf/main.go) の `newHandler` と [原本のダウンロード](../../cmd/bookshelf/downloads.go) の `registerDownloads`（2026-12-18 確認）
- fleet-infra の `apps/aphrael/prod/ingress.yaml` の `ingressClassName`（2026-12-18 確認）
- [gated のバックエンド向けアサーション](https://github.com/yuanying/gated/blob/3316d85068736def6747669553cd23844579d3d3/docs/backend-assertion.md)（2026-12-18 確認）
