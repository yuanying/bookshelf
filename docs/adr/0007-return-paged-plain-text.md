# 0007. MCP は本文を連結できる平文で返す

- Date: 2026-12-18
- Status: Accepted

## Context

住人は選んだ本の本文を自分の作業場に保存し、あとから grep して感想を書く。家と中継の応答にはサイズ上限があり、原本や長い作品を一度の応答で返せない。

## Decision

1. **本文の出典。** EPUB は spine の読書順に、narou は各話の本文 YAML にある HTML を目次順に、yukkuri は SS の Base64 化された HTML を読む。narou の変換済み TXT は使わない。PDF とコミック ZIP は平文化しない。
2. **連結できる平文。** `get_text` は項目 ID か検索条件を受け取り、UTF-8 の平文を約 1 MiB ずつ返す。見出しは `# ` で始め、段落は一行にし、ルビは「漢字（かんじ）」とする。続きがあるときの `next_cursor` を使い、結果を順につなげば一つのテキストにできる。

### 本 ADR で決定しないこと

- 検索条件が参照するメタデータは ADR-0003 の Decision 項 1（検索の対象）で扱う。

## Consequences

住人は必要な範囲だけを取り出し、書式に依存せず本文を検索できる。原本の組版は失われる。長い本文は複数回の呼び出しが必要になる。

## Related ADRs

- Related: [ADR-0002 出典ごとに取り込んだ本を共通の項目として扱う](0002-model-library-items.md)
- Related: [ADR-0003 メタデータを検索し NFS の索引を定期更新する](0003-index-item-metadata.md)
- Related: [ADR-0005 書斎の MCP は中継を認証し住人の身元を受け取る](0005-serve-mcp-in-study.md)

## References

- [EPUB 3.3 の spine](https://www.w3.org/TR/epub-33/#sec-spine-elem)（2026-12-18 確認）
- [narou.rb ストレージ形式](https://github.com/yuanying/narou-go/blob/6dc5caa4bb30091f6249d45db5ba6c2dd6c3ac7c/docs/narou-storage-format.md) の「本文ファイルの命名規則」と `本文/{index} {file_subtitle}.yaml`（2026-12-18 確認）
- yukkuri の `lib/anko.rb` の `Anko::SS` の本文読み込みと、mcp-relay v0.1.2 の `internal/relay/handler.go` の `maxResponse`（2026-12-18 確認）
