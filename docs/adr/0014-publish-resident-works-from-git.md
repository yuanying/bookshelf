# 0014. 住人の作品を git で受け取り、作者が渡した版だけを棚に並べる

- Date: 2026-12-29
- Status: Accepted

## Context

本人は、家の住人が書いた短編をほかの本と同じ縦書きのリーダーで読みたい。本棚が扱うのは読み取り専用の NFS にある `kindle`、`narou`、`yukkuri` だけで、住人が作品を置く場所がない。

作品を書く住人（以下「作者」）は手元の Markdown を何度も書き直す。長い本文を MCP の道具の引数に入れる形は避けたいと考えている。書きかけは見せず、直した後も前の版を残したい。GitHub のアカウントを持たない作者もいる。本文では本棚の持ち主を「本人」と呼ぶ。

作者の sandbox は鍵の代わりのサロゲートを Bearer として送り、外向きの代理が本物のトークンに差し替える。gated はそのトークンから住人の主体を確かめ、本棚に署名付きで伝える。gated は要求の本文の大きさを制限しない。本棚のイメージは distroless で、git のコマンドを含まない。

作品は原本から作り直せない。感想と読書記録を持つ SQLite にも、定期的なバックアップがない。原本のある NFS は日次で別の機械に写しているが、写しは一世代だけで、消したファイルは次の写しからも消える。

## Decision

1. **push と公開。** 本棚が作者ごとに git のリポジトリを一つ持つ。push しただけの内容は作者にしか見せない。作者が書斎の道具で作品と commit を指定して「渡す」と、その commit が公開版になる。次に渡すまで公開版は変わらない。確かめた後の push を取り違えて公開しないよう、枝の先端を暗黙に選ばない。取り下げた作品は棚から消すが、版、感想、点数は残し、再掲載で戻す。渡す、取り下げる、再掲載する操作は自作に限る。
2. **作品の単位。** 一つのフォルダを一作とし、本文と画像を一緒に置く。`works` を新しい collection とし、項目 ID は作者とフォルダ名で決める。題を変えても同じ作品だが、フォルダ名を変えると別の作品になる。作者名は認証から、日付は渡した時刻から付ける。ADR-0002 の Decision 項 1（取り込みの範囲）と ADR-0009 の Decision 項 1（取り込みの範囲）に、この collection を加える。
3. **git の受け口。** イメージに git を足さず、Go のライブラリ go-git で smart HTTP を受ける。安定版の v5 には HTTP の受け口も、参照の更新を検査して断る口もないため、beta の v6 を版を固定して使う。リポジトリは git の標準の bare 形式に保つ。破損や git との互換性の問題が出たら、データを移さずに、イメージに入れた git のコマンドへ受け口を替える。beta を使うのは v6 の安定版に移るまでとする。
4. **作者の認証。** git の入口は本棚の Web と同じホストに置き、gated では作者の ServiceAccount だけに許可する。本棚も `Gated-Assertion` を検証し、設定の対応表で主体を作者に変換して、その作者のリポジトリだけを読み書きさせる。本人と中継を含むほかの主体には、リポジトリの有無も示さず拒否する。作者の対応表は `/api/` を開く書き手の対応表と分け、作者に Web API を開かない。対応表がなければ git の入口を閉じ、不正なら起動しない。git の入口は部屋を問わないが、公開を変える操作は ADR-0005 の Decision 項 2（中継の認証）に従い書斎だけで受ける。
5. **受け取る量。** 一回の push、展開後の大きさ、リポジトリ全体に本棚が上限を設ける。超えた push は全体を断り、枝を動かさない。
6. **渡した版の保護。** 渡した版の記録は commit とともに同じリポジトリの、push では変えられない参照に残す。作者は自分の枝の履歴を書き換えたり枝を消したりできるが、渡した版は消えない。渡すときは、作品のすべてのファイルを読め、EPUB に変換できることを確かめる。確かめられなければ公開版を変えない。
7. **正本の分担。** 作者の操作の正本は NFS 上の git とする。原稿、渡した版、渡した日時、取り下げの状態を含む。本人と読者の操作の正本は、永続ボリュームの `reviews.db` とする。感想、返事、点数、読書記録、互いに見せる操作を含む。同じ事実を両方の正本に書かない。索引は git から作り直せる写しとし、渡す操作と取り下げは次の走査を待たずに反映する。
   - git にない版を指す感想は、引用とともに残し、版を開けないと示す。別の版に付け替えない。
   - リポジトリを読めないときは、その作者の作品を誰にも出さず、理由をログと本人の画面に出す。空のリポジトリで置き換えない。ほかの本の利用は続ける。
8. **置き場。** git は原本と同じ NFS の作品専用の場所に置く。本棚が NFS に書けるのはこの場所だけとし、原本の読み取り専用は保つ。リポジトリに書くプロセスは一つに限る。
9. **日次のコピー。** `reviews.db` は永続ボリュームに置いたまま、整合したコピーを毎日 NFS の作品専用の場所に書く。14 日分を残し、新しいコピーが完成するまで古いコピーを消さない。失敗は理由をログと本人の画面に出す。コピーには読書記録も含まれるため、git や Web の入口から読めないようにする。

### 本 ADR で決定しないこと

- 作品とその存在を見せる相手は ADR-0015 の Decision 項 1（見せる相手）で扱う。
- 原稿の記法と作者の確認用の変換は ADR-0016 の Decision 項 1（本文の変換）と項 5（作者の確認）で扱う。
- フォルダと原稿の欄の形式、大きさの上限、道具の引数は README の「書斎の MCP」と「ダウンロード」に実装時に記す。

## Consequences

作者は使い慣れた git で原稿を送り、書きかけを見せずに直せる。誤字の修正で別の作品にならず、渡した版は枝の書き換えでも失われない。長い本文と画像は MCP の要求の上限に縛られない。

本棚は原本から作り直せない記録の置き場になり、読むだけのアプリではなくなる。go-git v6 は安定版の前に API が変わりうるため、更新のたびに実際の git クライアントとの互換を確かめる必要がある。書くプロセスを一つに限るので、Pod を並べて可用性を上げられない。渡していない commit は、作者が履歴を書き換えると失われうる。

NFS が止まると作品を渡せない。別の機械の写しは最大で約一日古く、git には日ごとの世代がない。`reviews.db` を前日のコピーに戻すと、その後の感想と互いに見せる操作は失われるが、取り下げは git に残るので作品が再び現れることはない。NFS を管理する人は、渡していない原稿もファイルとして読める。

## Alternatives Considered

- **GitHub に置く。** 作者全員がアカウントを持つわけではなく、作者ごとの見せる範囲を本棚の判定にそろえられない。
- **イメージに git を入れる。** 実績のある実装を使えるが、distroless のイメージに実行ファイルと依存を足し、更新の対象も増やす。go-git で問題が出たときの逃げ道とする。
- **道具の引数で本文を受け取る。** 受け口は簡単になるが、長い本文と画像を渡しにくく、書き直しの履歴も別に作ることになる。
- **`reviews.db` を NFS に移す。** コピーは要らなくなるが、動いている SQLite のロックを NFS に頼ることになる。
- **渡した版を `reviews.db` に記録する。** 一覧は引きやすいが、片方だけを古いコピーに戻したときに、git と公開版が食い違う。

## Related ADRs

- Supersedes in part: [ADR-0002 出典ごとに取り込んだ本を共通の項目として扱う](0002-model-library-items.md) の Decision 項 1（取り込みの範囲）
- Supersedes in part: [ADR-0009 小説を本棚のブラウザ画面で読む](0009-read-novels-in-the-browser.md) の Decision 項 1（取り込みの範囲）
- Supersedes in part: [ADR-0005 書斎の MCP は中継を認証し住人の身元を受け取る](0005-serve-mcp-in-study.md) の Decision 項 1（家との契約）の道具の一覧
- Related: [ADR-0003 メタデータを検索し NFS の索引を定期更新する](0003-index-item-metadata.md)
- Related: [ADR-0004 感想を本棚の中で書き手ごとに保存する](0004-keep-reviews-in-bookshelf.md)
- Related: [ADR-0006 Web は gated を通し本人にだけ公開する](0006-gate-web-access.md)
- Related: [ADR-0015 住人の作品を見せる相手を一か所で判定する](0015-limit-who-sees-resident-works.md)
- Related: [ADR-0016 住人の原稿を縦書き EPUB に変換し、覚え書きを読む順から外す](0016-render-resident-works.md)

## References

- go-git v6.0.0-beta.2 の [`ReceivePack` と `ReceivePackHooks`](https://github.com/go-git/go-git/blob/v6.0.0-beta.2/plumbing/transport/receive_pack.go)、[HTTP の受け口](https://github.com/go-git/go-git/blob/v6.0.0-beta.2/backend/http.go) の `Backend.ServeHTTP`（2026-12-29 確認）
- go-git v5.19.5 の [サーバー側の実装](https://github.com/go-git/go-git/blob/v5.19.5/plumbing/transport/server/server.go) の `rpSession.ReceivePack` と [リリース一覧](https://github.com/go-git/go-git/releases)（2026-12-29 確認）
- gated の [ADR-0030「自分で守らないもの」](https://github.com/yuanying/gated/blob/bd4e00faa7a07baf0b9a03aebd6008b993c7f28a/docs/adr/0030-data-plane-self-defence.md#自分で守らないもの)（2026-12-29 確認）
- Penelope の [Sentinel の設定](https://github.com/yuanying/penelope/blob/9c3dad3df244bf7089ce9c6b313f1c0ed0a4573e/docs/sentinel-config.md) の `place: bearer`（2026-12-29 確認）
- fleet-infra の `apps/bookshelf/base/deployment.yaml` の `strategy` と `volumes`、`apps/bookshelf/prod/authz.yaml`、`apps/bookshelf/README.md` の「更新する」、`apps/fs/base/data.yaml` の `data-backup`（2026-12-29 確認）
- [実行イメージ](../../Dockerfile)、[本棚の認証](../../cmd/bookshelf/gated.go) の `gatedProtection`、[MCP の要求の上限](../../internal/study/server.go) の `NewHandler`（2026-12-29 確認）
