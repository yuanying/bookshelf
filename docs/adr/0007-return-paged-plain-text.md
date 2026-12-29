# 0007. MCP は本文を連結できる平文で返す

- Date: 2026-12-18
- Status: Accepted

## Context

住人は選んだ本の本文を自分の作業場に保存し、あとから grep して感想を書く。家と中継の応答にはサイズ上限があり、原本や長い作品を一度の応答で返せない。

従来の平文化では画像を読み飛ばしていた。住人は本文のどこに挿絵があるか分からず、挿絵を一枚見るためにも EPUB を丸ごと取得して探す必要があった。

住人のホームは翌日も残る。一冊を何日かに分けて読むなら、平文と読み終えた行番号をそこに保存できる。

## Decision

1. **本文の出典。** EPUB は spine の読書順に、narou は各話の本文 YAML にある HTML を目次順に、yukkuri は SS の Base64 化された HTML を読む。narou の変換済み TXT は使わない。PDF とコミック ZIP は平文化しない。
2. **連結できる平文。** `get_text` は項目 ID か検索条件を受け取り、UTF-8 の平文を約 1 MiB ずつ返す。見出しは `# ` で始め、段落は一行にし、ルビは「漢字（かんじ）」とする。続きがあるときの `next_cursor` を使い、結果を順につなげば一つのテキストにできる。
3. **挿絵の位置と取得先。** 平文の挿絵の位置に一行の印を置く。EPUB と narou は本文中の出現順、yukkuri は各話の本文の後に作品ページのリンク順で、項目ごとに 1 から数える。yukkuri では投稿後に付く挿絵もある。作品ページがリンクしない添付画像はその後に名前順で加える。添付一覧がなければリンクだけを使い、手元にない画像には番号を付けない。ページをまたいでも番号を振り直さない。公開先を設定したときだけ、印に本棚の取得 URL を添える。取得時は項目 ID と番号で本棚内の挿絵を一枚に絞る。パスは受け付けず、外部の画像も取りに行かない。
4. **閲覧用の大きさ。** JPEG・PNG・GIF は長辺を最大 1600 ピクセルとする。縦横比が 3 対 2 の挿絵なら短辺に約 1000 ピクセルを残し、細部を見られるようにする。横幅だけを制限すると縦長の絵の転送量を抑えにくい。SVG と WebP は表紙と同じく元のまま返す。
5. **区切り読み。** 本棚の役割は本を渡すところまでとする。MCP の検索結果と詳細に、一冊分の平文の取得先を加える。公開先が未設定なら URL は省く。取得できるのは一項目分で、挿絵の印を含めて `get_text` の全ページを連結した UTF-8 の平文とする。住人はホームに保存した平文を行で区切って読み、読んだ位置を自分で記録する。本棚は区切りや読んだ位置を管理しない。

### 本 ADR で決定しないこと

- 平文と挿絵の取得は ADR-0010 の Decision 項 3（アクセスの制限）と ADR-0010 の Decision 項 4（公開 URL）に従う。認証できなければどちらも返さない。
- 検索条件が参照するメタデータは ADR-0003 の Decision 項 1（検索の対象）で扱う。

## Consequences

住人は必要な範囲だけを取り出し、書式に依存せず本文を検索できる。原本の組版は失われる。長い本文でも一冊なら一度で保存できる。複数の SS をまとめた平文は引き続き `get_text` で取得する。保存した平文は原本の変更を反映しない。

挿絵だけを選んで取得できる一方、原本の挿絵の順序が変われば同じ番号が別の絵を指す。縮小した絵では原寸の細部が失われる。

## Related ADRs

- Related: [ADR-0016 住人の原稿を縦書き EPUB に変換し、覚え書きを読む順から外す](0016-render-resident-works.md)
- Related: [ADR-0002 出典ごとに取り込んだ本を共通の項目として扱う](0002-model-library-items.md)
- Related: [ADR-0003 メタデータを検索し NFS の索引を定期更新する](0003-index-item-metadata.md)
- Related: [ADR-0005 書斎の MCP は中継を認証し住人の身元を受け取る](0005-serve-mcp-in-study.md)
- Related: [ADR-0010 住人に原本と EPUB のダウンロード URL を渡す](0010-download-books-by-url.md)

## References

- yukkuri の `internal/library/library.go` の `Library.Images` と `internal/site/parse.go` の `ParseImages`（2026-12-20 確認）

- [Penelope の Pod の形の仕様](https://github.com/yuanying/penelope/blob/bef19541206fdc1e147f9f6a59b1813c2ea562e6/docs/pod.md#volume) の「volume」（2026-12-19 確認）
- [平文のダウンロード](../../internal/text/text.go) の `Reader.WriteItem` と [MCP の道具](../../internal/study/server.go) の `NewHandler`（2026-12-19 確認）
- [従来の平文化](https://github.com/yuanying/bookshelf/blob/b36001deb48009a0b19c9d1faf1f3ff9fa8a1269/internal/text/html.go) の `plain` と [従来の取得先](https://github.com/yuanying/bookshelf/blob/b36001deb48009a0b19c9d1faf1f3ff9fa8a1269/cmd/bookshelf/downloads.go) の `registerDownloads`（2026-12-19 確認）
- [挿絵の読み出し](../../internal/text/illustration.go) の `Image`、[画像の取得](../../cmd/bookshelf/downloads.go) の `registerDownloads`、[表紙の縮小](../../cmd/bookshelf/cover.go) の `shrink`（2026-12-19 確認）
- [EPUB 3.3 の spine](https://www.w3.org/TR/epub-33/#sec-spine-elem)（2026-12-18 確認）
- [narou.rb ストレージ形式](https://github.com/yuanying/narou-go/blob/6dc5caa4bb30091f6249d45db5ba6c2dd6c3ac7c/docs/narou-storage-format.md) の「本文ファイルの命名規則」と `本文/{index} {file_subtitle}.yaml`（2026-12-18 確認）
- yukkuri の `lib/anko.rb` の `Anko::SS` の本文読み込みと、mcp-relay v0.1.2 の `internal/relay/handler.go` の `maxResponse`（2026-12-18 確認）
