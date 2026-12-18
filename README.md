# bookshelf

`~/shared/data/books` の本を検索・ダウンロードし、感想を残すための個人用本棚です。本人は Web から、家の住人は MCP から使います。本の原本には書き込みません。

起動時に本棚を索引し、1 時間ごとに更新します。[ADR-0006](docs/adr/0006-gate-web-access.md) に従い、`/api/` 全体で gated の署名と書き手を確認します。書き手の設定がない場合も `401` を返します。起動確認用ページと `GET /healthz` は認証なしで使えます。

## ローカルで動かす

`go.mod` と `.node-version` に記載の Go と Node.js を用意します。`make` が Web の依存をインストールし、ビルドしたアセットを Go バイナリに埋め込みます。

```sh
make build
./bin/bookshelf -books "$HOME/shared/data/books" -index ./bookshelf-index.db
```

`-books` は本棚のルートです。既定は `/books` で、環境変数は `BOOKSHELF_BOOKS` です。`-index` は SQLite の索引ファイルです。既定は `bookshelf-index.db` で、環境変数は `BOOKSHELF_INDEX` です。フラグを優先します。本棚の外にある書き込み可能なディレクトリを使ってください。索引は原本から再作成できます。

[http://127.0.0.1:8080](http://127.0.0.1:8080) を開きます。`curl --fail http://127.0.0.1:8080/healthz` は `ok` を返します。別のアドレスで待ち受けるには `BOOKSHELF_LISTEN` または `-listen` を使います。両方指定した場合は `-listen` が優先されます。`./bin/bookshelf -version` でバイナリの版を表示できます。

`-reviews` は感想を保存する SQLite ファイルです。既定は `bookshelf-reviews.db` で、環境変数は `BOOKSHELF_REVIEWS` です。索引とは別のファイルを本棚の外の永続領域に置き、バックアップしてください。原本から感想は復元できません。

## Web の認証

`books.fraction.jp` の gated Ingress で `github:yuanying` だけを許可し、本棚にも `BOOKSHELF_GATED_WRITERS=github:yuanying=yuanying` を設定します。`-gated-writers` を指定すると環境変数より優先します。値は `sub=書き手ID` の対応をカンマで区切ったものです。

本棚は [gated の検証手順](https://github.com/yuanying/gated/blob/3316d85068736def6747669553cd23844579d3d3/docs/backend-assertion.md) に従います。`Gated-Assertion` の `kid` に対応する Ed25519 公開鍵を `https://auth.fraction.jp/__gated/jwks.json` から取得し、5 分間保存します。未知の `kid` による再取得は 15 秒に 1 回までです。署名、`iss` が `https://auth.fraction.jp`、`aud` が `books.fraction.jp`、発行時刻と期限、`sub` の対応を確認できなければ `401` を返します。

## 目録の JSON API

`cmd/bookshelf` のハンドラと同じ検索・詳細取得を Go から `catalog.Index.Search` と `GetItem` で呼び出せます。

- `GET /api/search` は `items` と、続きがあれば `next_cursor` を返します。各項目には `id`、`collection`、`title`、`authors`、`date`、`rating`、`files` が入り、タグがあれば `tags` も返します。ファイルの `path` は本棚ルートからの相対パスです。
- `GET /api/items/{id}` は、あらすじ、タグ、目次などを含む詳細を返します。該当項目がなければ `404` です。
- `POST /api/scan` は差分を取り込み、collection ごとの `counts`、追加と更新の合計 `updated`、削除件数 `removed` を返します。走査中なら `409` です。

検索条件はクエリパラメータで指定します。条件はすべて省略できます。

| 名前 | 意味 |
| --- | --- |
| `query` | 題、著者、あらすじ、タグに含まれる文字列。3 文字以上は FTS5 trigram、短い語は部分一致で検索します。 |
| `collection` | `kindle`、`tech`、`comics`、`narou`、`yukkuri` のいずれか |
| `author` | 著者名の完全一致 |
| `date_from`、`date_to` | 日本時間の年月日 `YYYY-MM-DD`。両端を含みます。 |
| `min_rating` | 評価の下限。0 でも未評価は除きます。 |
| `sort` | 関連度順 `relevance` が既定。新しい順は `date`、高評価順は `rating` です。 |
| `limit`、`cursor` | 1 ページ 1〜100 件、既定は 20 件。次のページでは同じ条件で `next_cursor` を `cursor` に渡します。 |

## ダウンロード

- `GET /api/items/{id}/download?format=epub` は原本をそのまま返します。`files` にある形式（`epub`、`mobi`、`pdf`、`zip`）を指定します。指定の形式がなければ `404` です。途中から再開するには `Range` を使います。
- `GET /api/bundle.epub?collection=yukkuri&sort=rating&limit=100` は評価上位 100 件の SS を一冊の縦書き EPUB にまとめます。`collection=yukkuri` は必須です。語、著者、日付、最低評価、並び順は目録と同じです。
- `limit` の代わりに `rank_from=101&rank_to=200` を指定すると、絞り込み後の 101 位から 200 位までを含めます。`cursor` は使えません。件数も順位も省略すると全件を対象にします。

一冊の上限は 500 件です。501 件以上を指定した場合や、全件取得で 500 件を超える場合は `400`、該当なしは `404` を返します。手元に本文のない SS は章に「本文未取得」と表示します。

## 本文の JSON API

- `GET /api/items/{id}/text` は EPUB、narou、yukkuri の本文を返します。PDF とコミック ZIP は `422` です。原本や本文が見つからない場合は `404` です。
- `GET /api/text?collection=yukkuri&sort=rating&limit=10` は評価上位 10 件の SS を順につなぎます。検索条件は目録と同じですが、対象は yukkuri のみです。`limit` は 1〜500 件です。省略時は全件を対象とし、500 件を超える場合は `400` を返します。

どちらも `text` に UTF-8 の平文を最大 1 MiB 返します。続きがあれば `next_cursor` が入ります。同じ URL に `cursor` として渡し、各ページの `text` を改行を足さずにつないでください。本文や検索結果が変わってカーソルが無効になった場合は `400` です。先頭から取り直してください。

## 感想の JSON API

- `GET /api/items/{id}/reviews` はその項目への全員の感想を返します。
- `GET /api/writers/{writer}/reviews` はその書き手の感想を返します。
- `PUT /api/items/{id}/review` に `{"body":"読んだ感想"}` を送ると、自分の感想を追加または上書きし、保存した感想を返します。本文は UTF-8 で 65,536 バイトまでです。空白だけの本文や書き手などの余分なフィールドは `400`、索引にない項目は `404` です。
- `DELETE /api/items/{id}/review` は自分の感想だけを削除して `204` を返します。元の本がなくても削除できます。

一覧はログイン中の `current_writer_id` と更新の新しい順の `reviews` 配列を返します。各感想は `item_id`、`writer_id`、`body`、`updated_at` を持ちます。一覧にはさらに `item_missing` が付きます。索引から消えた項目の感想は `item_missing: true` で残り、同じパスに置いた別の本には引き継ぎません。

## 書斎の MCP

Web とは別のポートで Streamable HTTP の `/mcp` を提供します。既定では無効です。Kubernetes 内で次の値を設定してください。フラグは環境変数より優先します。

| 環境変数 | フラグ | 設定例 |
| --- | --- | --- |
| `BOOKSHELF_MCP_LISTEN` | `-mcp-listen` | `:8081` |
| `BOOKSHELF_MCP_AUDIENCE` | `-mcp-audience` | `bookshelf` |
| `BOOKSHELF_MCP_SUBJECT` | `-mcp-subject` | `system:serviceaccount:natsumi:mcp-relay` |

本棚の ServiceAccount にクラスタ全体で `authentication.k8s.io` の `tokenreviews` を `create` する権限を付けます。本棚は Pod にマウントされた CA と ServiceAccount トークンで Kubernetes API に接続します。すべての要求で中継の Bearer トークンを TokenReview にかけ、認証済みの audience と主体が設定に一致しなければ `401` を返します。

[mcp-relay の内部サービス](https://github.com/yuanying/mcp-relay/blob/v0.1.4/README.md#内部サービス本棚) に本棚を登録し、中継に本棚専用の audience のトークンを投影します。MCP のポートは内部 Service だけに公開し、Web の Ingress には載せません。本棚の待ち受けは HTTP です。トークンと本文を守るため、TLS 終端などで通信経路を保護してから接続してください。

初期化と一覧取得には中継の認証だけが必要です。道具を使うときは [ADR-0005](docs/adr/0005-serve-mcp-in-study.md) に従い、`Kutara-Room: study` と `Kutara-Resident` の住人 ID も確認します。

- `search` は目録と同じ検索条件で本を探します。`get_item` は検索結果の `id` から詳細を返します。
- `get_text` は `id` または yukkuri の検索条件を受け取ります。`next_cursor` がなくなるまで同じ条件で `cursor` に続きを指定し、各ページの `text` を順につなぎます。
- `list_reviews` は `item_id` または `writer_id` で感想を一覧します。`write_review` は `item_id` と `body` で自分の感想を保存し、`delete_review` は `item_id` で自分の感想だけを削除します。

## 開発とリリース

- `make help` で開発コマンドを表示します。`make test lint` で Go のテストと静的検査、TypeScript の型チェックを実行します。
- `vX.Y.Z` タグで GitHub Release と `ghcr.io/yuanying/bookshelf` の Linux amd64 イメージを発行します。イメージのタグは `X.Y.Z`、`X.Y`、`latest` です。初回リリース後、週次ワークフローは Renovate だけによるリリース対象の変更をパッチ版として発行します。
- 設計の理由は [ADR](docs/adr/) を参照してください。
