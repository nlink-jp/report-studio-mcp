# ADR-0001: MCP のプロトコル層を nlink-jp/mcp にする — 新旧両方の時代を話す

| 項目 | 値 |
|-------|-----|
| Status | **Accepted**（2026-11-28） |
| Date | 2026-11-28 |
| Binds | report-studio-mcp |
| Decision makers | nlink-jp maintainers |
| Triggered by | 組織 ADR-030（MCP の実装は新旧両方の時代を話し、プロトコル層は nlink-jp/mcp だけから取る）。issue nlink-jp/report-studio-mcp#2 |

このリポで最初の ADR である。これまでの決定は RFP（`docs/ja/report-studio-mcp-rfp.ja.md`）にある。

## Context

`internal/mcpserver`・`internal/transport`・`internal/jsonrpc` は、chrome-pilot-mcp から移植した手書きの stdio MCP
サーバだった。版は固定の 2024-11-05 で、旧方式（`initialize` の握手）だけを話す。そのため、2026-07-28 版の新方式
専用のクライアントからはつながらない。report-studio-mcp は家系 C（mcpserver。nlink-jp/mcp の文書 server-migration
§1）に属し、その参照実装は data-toolbox-mcp（同リポの ADR-0013）である。実際の相手の測り直し（2026-11-27、
ADR-030 §7）は asn-lookup の ADR-0001 にある。Claude Code 2.1.311・gem-agent・lagent は、どれも両対応だった。

## Decision

共通の方針（nlink-jp/mcp の `docs/ja/server-migration.ja.md`、v0.3.0）に従う。このリポに当てはまる項目は次のとおり。

1. **外から見える形は変えない（方針 §2）。** *（ADR-0002 で置き換えた、2026-11-29: `internal/mcpserver`・`internal/transport` は消え、ツールは nlink-jp/mcptool に登録する。）* `mcpserver.New(name, version, transport, logger)`・`RegisterTool`・
   `Tools`・`SetInstructions`・`RequestMeta`・`WithRequestMeta`・`RawResult`・`ContentBlock` を残し、足すものは
   無い。`Serve(ctx)` は、登録順に `AddTool` してから `ToolServer.Serve` を呼ぶ。ハンドラの値は、これまでと同じ形の
   結果に写す（`RawResult` はそのまま、それ以外の値は JSON の text block 1 つ、`*toolerr.Error` はその JSON の
   isError、ほかの error は文の isError）。`req.Meta` は ctx に載せる。
2. **層の自前の panic の回収は外す（方針 §4）。** 呼び出しの中の panic には、モジュールが -32603 を返し、サーバは
   動き続ける。これまでは isError の `internal_error` の結果だった。`internal_error` を出すものはほかに無いので、
   その符号と `get_usage` の行を外し、使い方の文には代わりに -32603 を書く。`pdf.Layout` の中の組版の
   `panic(stop{...})` は、そこで回収しているので変わらない。
3. **transport（方針 §2）**: `transport.NewStdioTransport(in, out)` は、入出力の入れ物として残す（`In`・`Out`）。
   1 MiB の `bufio.Scanner` と、読み書きの処理は消す。stdout をファイル記述子の水準で切り離す処理（`isolateStdout`。ADR-0002 からは mcptool の `serve.GuardStdout`）
   はそのまま。モジュールは、渡された専用の記述子に書く。`internal/jsonrpc` は消す。
4. **選択肢（方針 §2）**: `Workers` は 1（呼び出しは 1 つずつ処理していた）、`QueueDepth` は 256。ログは、`cmd` が
   stderr に作る slog をそのまま渡す。
5. **信号（方針 §2）**: serve は `context.Background()` で動き、信号をひとつも扱っていなかった。そのため SIGINT・
   SIGTERM でプロセスはすぐに終わっていた。いまは、それらがサーバの ctx を取り消す（`signal.NotifyContext`）。
   `Serve` は、モジュールのシャットダウンの猶予（5 秒）のうちに戻る。
6. **変わる振る舞い（方針 §4）**:
   - 未知のツールは -32601 から -32602 になる。`ping` には -32601 ではなく `{}` を返す。
   - initialize の前の `tools/*` は -32602 になる。オブジェクトでない `arguments` も -32602 になる。
   - `"id":null` の要求は -32600 になる（これまでは通知として黙っていた）。
   - 1 行の上限は 1 MiB から 16 MiB になる。上限を超えた行は -32600 を返して読み続ける（これまでは止まった）。
     空行には答えなくなる（これまでは -32700）。
   - stdout への書き込みの失敗で止まる（これまではログに出して読み続けた）。
   - 版は 2024-11-05 固定から、旧方式の交渉と新方式に変わる。
7. **取り消し（方針 §5）**: `notifications/cancelled` で呼び出しの ctx が取り消され、モジュールはその呼び出しには
   答えない。`render` は、組版の前に ctx を確かめ、すべての出力（PDF と .docx）を作り終えてから書き、書く前にもう一度
   ctx を確かめる。そのため、取り消された描画は何も書かない。
   組版そのものは ctx を見ない。始まったら、終わるか、それ自身の 45 秒の上限まで動く。
8. **依存**: `github.com/nlink-jp/mcp` を足す。依存の決まりのとおり、nlink-jp のモジュールである。
9. **版**: minor を上げる（v0.4.0）。

## 見つけた不具合（別の fix コミットで直した）

- **取り消された描画が、ファイルを書いてしまうところだった。** モジュールが呼び出しを取り消すようになると、クライアントが
  諦めた `render` が、そのまま PDF と .docx を作業ディレクトリに置いてしまう。組版の前で止まり、2 つの出力を作り終えて
  から書くようにした。.docx を作っている途中で取り消されても、古い .docx の隣に新しい PDF だけが残ることはない
  （server-migration §5）。組版の前と、出力を 1 つ作るごとの後で取り消す試験を足した。作るたびに書く形では落ちる。
- **AGENTS.md と CLAUDE.md は、TOML の読み込みをここで書いていると述べていた。** 出力のプロファイルを足したときから、
  設定ファイルは nlink-jp/toml で読んでいる。そのように書き直した。

## Consequences

- 新方式専用のクライアントからもつながる。旧方式のクライアントには、これまでどおり答える。
- 試験はモジュールの `client` で動かす（`internal/mcpserver`・`cmd`。ADR-0002 からは mcptool の `tooltest`）。探りのクライアント 3 種の組み合わせと、信号の
  試験を足した。e2e は、組んだバイナリをモジュールのクライアントで開き、JSON-RPC でない行が stdout に出たら、
  これまでどおり落ちる。

## Alternatives considered

| 案 | 採らない理由 |
|---|---|
| `mcpserver` を消し、ツールを直接モジュールに登録する | ツールと試験の登録の形がすべて変わる。薄い層を残せば、ツールは変わらない（後に ADR-0002 が nlink-jp/mcptool の上でそうした） |
| 回収した panic のために `internal_error` を残す | 方針 §3 は panic をモジュールに任せ、移行したサーバはみなその答えを共有する |
| 組版そのものを取り消しで止める | `pdf.Layout` と .docx の書き出しの全段に ctx を通すことになる。取り消された描画はすでに何も書かず、残りは 45 秒の上限が押さえる |

## References

- 組織 ADR-030、ADR-025、ADR-024
- nlink-jp/mcp v0.3.0: `docs/ja/server-migration.ja.md`
- data-toolbox-mcp ADR-0013（家系 C の参照実装）
- asn-lookup ADR-0001（実際の相手の測り直し）
- issue nlink-jp/report-studio-mcp#2
