# 0002. 出典ごとに取り込んだ本を共通の項目として扱う

- Date: 2026-12-18
- Status: Accepted

## Context

本棚には電子書籍ファイルだけでなく、なろう系小説の作品ディレクトリと、ゆっくり SS の索引・本文がある。同じ作品の EPUB と MOBI が並ぶ一方、コードの ZIP や画像資料も置かれている。ファイルの拡張子だけでは、何を一冊とするか決められない。

感想は項目 ID に結び付く。ファイルのパスを ID の基準にすると、Kindle の本をサブディレクトリに整理しただけで、元の感想を引けなくなる。索引は捨てて再作成できるため、索引内の採番にも依存できない。

## Decision

1. **取り込みの範囲。**

   | collection | 項目とする単位 |
   | --- | --- |
   | `kindle` | EPUB 一冊。サブディレクトリも対象。 |
   | `tech` | EPUB または PDF 一冊。コード ZIP は除く。 |
   | `narou` | 一作品。索引と目次から認識し、変換済みファイルがなくても項目になる。 |
   | `yukkuri` | 一つの SS（短編）。生成済みのまとめ EPUB は項目にしない。 |
   | `comics` | ZIP または EPUB 一冊。 |

   `refs`、macOS の補助ファイルやディレクトリ、変換道具とその作業データは対象外とする。
2. **項目の境界。** 項目は collection、項目 ID、題、著者、日付、評価、あらすじ、タグを持つ。日付や評価がないことと、評価が 0 であることを区別する。評価は yukkuri の `good` とし、著者は本の著者を指す。
3. **原本と目次。** EPUB と MOBI が同じ本なら、一つの項目の別形式として扱う。ダウンロードできる原本のパスは本棚ルートからの相対パスとする。章や話の目次は項目の一部とし、章を個別の項目にはしない。本棚の原本は読み取り専用とする。
4. **項目 ID。** collection と次の出典ごとの識別情報で決める。索引を再作成しても同じ ID にする。
   - `kindle`、`tech`、`comics` は主となる EPUB、PDF、ZIP のファイル内容で識別する。同じ collection で内容が同一の複製は一項目とする。パス、別形式の MOBI、書誌情報にある識別子の一意性には依存しない。
   - `narou` はサイト名と作品コード、`yukkuri` は SS 番号で識別する。

### 本 ADR で決定しないこと

- 共通型のフィールド名は項目と感想の Go の型で定義する。索引と平文化は ADR-0003 の Decision 項 1（検索の対象）と ADR-0007 の Decision 項 1（本文の出典）で扱う。

## Consequences

Web と MCP は出典をまたいで同じ項目 ID を使える。データごとの取り込み規則は必要で、変換済みファイルを持たない項目では原本をダウンロードできない。

同じ collection 内の移動・改名で感想との結び付きは変わらない。別の collection への移動や、ファイル本の内容の差し替えは別項目になる。書誌情報だけの修正でもファイル内容が変わるため、旧項目の感想を自動では引き継がない。

## Related ADRs

- Related: [ADR-0003 メタデータを検索し NFS の索引を定期更新する](0003-index-item-metadata.md)
- Related: [ADR-0004 感想は本棚の中で書き手ごとに保存する](0004-keep-reviews-in-bookshelf.md)
- Related: [ADR-0007 MCP は本文を連結できる平文で返す](0007-return-paged-plain-text.md)
- Related: [ADR-0008 選んだ yukkuri の SS を縦書き EPUB にまとめる](0008-bundle-yukkuri-epub.md)

## References

- [項目と感想の Go の型](../../internal/model/model.go) の `ItemID` と `Review`（2026-12-18 確認）
- [ファイル本の取り込み](../../internal/catalog/books.go) の `scan.books` と [移動・改名と索引再作成の検証](../../internal/catalog/epub_test.go) の `TestMovedAndRenamedKindleBookRetainsIDAfterRebuild`（2026-12-18 確認）
- 本棚の `kindle/`、`tech/`、`comics/`、`refs/` のファイル形式と、yukkuri の `lib/anko.rb` の `Anko::IndexParser`（2026-12-18 に読み取り専用で確認）
- [narou.rb ストレージ形式](https://github.com/yuanying/narou-go/blob/6dc5caa4bb30091f6249d45db5ba6c2dd6c3ac7c/docs/narou-storage-format.md) の「ディレクトリ構造」「ファイルフォーマット詳細」（2026-12-18 確認）
