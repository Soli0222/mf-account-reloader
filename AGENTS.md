# mf-account-reloader

Money Forward ME の口座更新をブラウザで実行する Go CLI。利用と運用は [README.md](README.md) を参照。

- エントリポイントは `cmd/mf-account-reloader`、ブラウザ操作の実装は `internal`、配備用の Helm チャートは `charts`。認証情報、ブラウザ state、実口座の情報をテストやログに含めない。
- ルートから、`go.mod` が指定する Go と golangci-lint v2.16.0 で `go mod tidy -diff`、`golangci-lint run`、`make test-race`、`make build` を実行する。
- 認証なしのローカル QA は `make test` と、ビルド後の `./bin/mf-account-reloader --help`、`./bin/mf-account-reloader version`。Chrome/Chromium があれば `make test-integration` で `testdata` の模擬サイトを使う。追加の検証は [実口座なしで検証する](README.md#実口座なしで検証する) を参照。
- Lefthook は任意。導入済みなら `lefthook install` で Go ファイルの pre-commit lint を有効にできる。
