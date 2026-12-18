# bookshelf

`~/shared/data/books` の本を検索・ダウンロードし、感想を残すための個人用本棚です。本人は Web から、家の住人は MCP から使います。本の原本には書き込みません。

この段階で動くのは Web の起動確認用ページと `GET /healthz` です。検索、ダウンロード、感想、認証、MCP はまだ実装していません。

## ローカルで動かす

`go.mod` と `.node-version` に記載の Go と Node.js を用意します。`make` が Web の依存をインストールし、ビルドしたアセットを Go バイナリに埋め込みます。

```sh
make build
./bin/bookshelf
```

[http://127.0.0.1:8080](http://127.0.0.1:8080) を開きます。`curl --fail http://127.0.0.1:8080/healthz` は `ok` を返します。別のアドレスで待ち受けるには `BOOKSHELF_LISTEN` または `-listen` を使います。両方指定した場合は `-listen` が優先されます。`./bin/bookshelf -version` でバイナリの版を表示できます。

## 開発とリリース

- `make help` で開発コマンドを表示します。`make test lint` で Go のテストと静的検査、TypeScript の型チェックを実行します。
- `vX.Y.Z` タグで GitHub Release と `ghcr.io/yuanying/bookshelf` の Linux amd64 イメージを発行します。イメージのタグは `X.Y.Z`、`X.Y`、`latest` です。初回リリース後、週次ワークフローは Renovate だけによるリリース対象の変更をパッチ版として発行します。
- 設計の理由は [ADR](docs/adr/) を参照してください。
