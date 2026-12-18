# bookshelf

`~/shared/data/books` の本を検索・ダウンロードし、感想を残すための個人用本棚です。本人は Web から、家の住人は MCP から使います。本の原本には書き込みません。

起動時に本棚を索引し、1 時間ごとに更新します。Web の認証を接続するまでは、[ADR-0006](docs/adr/0006-gate-web-access.md) に従い、サーバーは検索・詳細・手動更新に `401` を返します。起動確認用ページと `GET /healthz` は認証なしで使えます。

## ローカルで動かす

`go.mod` と `.node-version` に記載の Go と Node.js を用意します。`make` が Web の依存をインストールし、ビルドしたアセットを Go バイナリに埋め込みます。

```sh
make build
./bin/bookshelf -books "$HOME/shared/data/books" -index ./bookshelf-index.db
```

`-books` は本棚のルートです。既定は `/books` で、環境変数は `BOOKSHELF_BOOKS` です。`-index` は SQLite の索引ファイルです。既定は `bookshelf-index.db` で、環境変数は `BOOKSHELF_INDEX` です。フラグを優先します。本棚の外にある書き込み可能なディレクトリを使ってください。索引は原本から再作成できます。

[http://127.0.0.1:8080](http://127.0.0.1:8080) を開きます。`curl --fail http://127.0.0.1:8080/healthz` は `ok` を返します。別のアドレスで待ち受けるには `BOOKSHELF_LISTEN` または `-listen` を使います。両方指定した場合は `-listen` が優先されます。`./bin/bookshelf -version` でバイナリの版を表示できます。

## 目録の JSON API

`cmd/bookshelf` のハンドラと同じ検索・詳細取得を Go から `catalog.Index.Search` と `GetItem` で呼び出せます。

- `GET /api/search` は `items` と、続きがあれば `next_cursor` を返します。各項目には `id`、`collection`、`title`、`authors`、`date`、`rating`、`files` が入ります。ファイルの `path` は本棚ルートからの相対パスです。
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

## 本文の JSON API

- `GET /api/items/{id}/text` は EPUB、narou、yukkuri の本文を返します。PDF とコミック ZIP は `422` です。原本や本文が見つからない場合は `404` です。
- `GET /api/text?collection=yukkuri&sort=rating&limit=10` は評価上位 10 件の SS を順につなぎます。検索条件は目録と同じですが、対象は yukkuri のみです。`limit` は 1〜500 件です。省略時は全件を対象とし、500 件を超える場合は `400` を返します。

どちらも `text` に UTF-8 の平文を最大 1 MiB 返します。続きがあれば `next_cursor` が入ります。同じ URL に `cursor` として渡し、各ページの `text` を改行を足さずにつないでください。本文や検索結果が変わってカーソルが無効になった場合は `400` です。先頭から取り直してください。

## 開発とリリース

- `make help` で開発コマンドを表示します。`make test lint` で Go のテストと静的検査、TypeScript の型チェックを実行します。
- `vX.Y.Z` タグで GitHub Release と `ghcr.io/yuanying/bookshelf` の Linux amd64 イメージを発行します。イメージのタグは `X.Y.Z`、`X.Y`、`latest` です。初回リリース後、週次ワークフローは Renovate だけによるリリース対象の変更をパッチ版として発行します。
- 設計の理由は [ADR](docs/adr/) を参照してください。
