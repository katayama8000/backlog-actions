# backlog-actions

Backlog のプロジェクト Webhook で Git push を検知するローカル実験です。
外部には公開せず、まずは手元で通知を再現します。認証や CI 実行は未実装です。

## 起動

Go をインストールした環境で次を実行します。

```sh
go run .
```

## 動作確認

別のターミナルから、イベント種別だけを含む通知を送ります。

```sh
curl -i http://127.0.0.1:8080/webhook -H 'Content-Type: application/json' -d '{"type":12}'
```

HTTP 204 が返り、サーバー側に `Git push received` が表示されます。
ほかのイベント種別は 204 を返して読み飛ばします。停止は Ctrl+C です。

[Backlog のイベント種別一覧](https://developer.nulab.com/ja/docs/backlog/api/2/get-recent-updates/)
