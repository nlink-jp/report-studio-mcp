# ADR-0002: ツールの作法を nlink-jp/mcptool にする

| 項目 | 値 |
|-------|-----|
| Status | **Accepted**（2026-11-29） |
| Date | 2026-11-29 |
| Binds | report-studio-mcp |
| Decision makers | nlink-jp maintainers |
| Triggered by | 組織 ADR-031（MCP のツールの作法を 1 つのモジュールに置き、サーバは写すのをやめる）。issue nlink-jp/report-studio-mcp#3 |

## Context

ADR-0001 で、プロトコル層は nlink-jp/mcp に移った。その上の作法は、chrome-pilot-mcp から写したまま残っていた。

- `internal/mcpserver`（`New`・`RegisterTool`・`Tool`・`RequestMeta`、結果と誤りの写し）
- `internal/transport`（入出力の入れ物）
- `internal/workdir`（`NewResolverFor(places…)`。pathguard の判定と `_meta` を `toolerr` の誤りに写す層）
- `render` の `decodeArgs`（encoding/json の読み取り）
- `internal/toolerr` の `Error` 型（`New`・`Newf`・`WithDetails`・`Is`）
- 起動のつなぎ（`notifyContext`）と、stdout をファイル記述子の水準で切り離す `isolateStdout`

report-studio-mcp は家系 C で、ジョブの管理は持たない。ツールは `get_usage` と `render` の 2 本で、`render` は work_dir を必須に取る。

## Decision

mcptool の移行の方針（`docs/ja/migration.ja.md`、v0.1.6 まで）に従う。このリポに当たる項目は次のとおり。

1. **ツールの登録（方針 §2.1）**:
   - `tools.RegisterAll(ms, resolver)` は、`get_usage` を `mcptool.AddNoArgs`、`render` を `mcptool.Add` で登録し、誤りを返す。
   - スキーマは、いまのまま（どちらも閉じている）。
   - `internal/mcpserver`・`internal/transport` は消す。
2. **誤りの型（方針 §1）**: `internal/toolerr` はコードの定数だけにする。`CodeInvalidArguments`・`CodeMissingArgument` は mcptool の定数を指す。誤りは `mcptool.NewError`・`Errorf`・`With`・`WithDetails` で作る。
3. **ハンドラと誤り（方針 §2.2）**: `render` は、読み取り済みの `renderArgs` を受け取る。`decodeArgs` は消す（後ろに残ったデータの検査も、mcptool が受け持つ）。

   | 場面 | いま | これから | details |
   |---|---|---|---|
   | `source`・`workspace_id` を省いた（`null` も） | `source` は `missing_argument`（「source is required…」）、`workspace_id` は名前の誤りとして `invalid_arguments` | mcptool の `missing_argument`（`missing required argument "…"`） | `argument: <名前>` |
   | `source` が空 | `missing_argument` | `invalid_arguments`（文はいまのまま） | `argument: "source"` |
   | `source` が空白だけ | 通っていた（そのパスのファイルが無い、`file_not_found`） | `invalid_arguments`（空と同じ） | `argument: "source"` |
   | `workspace_id` が名前でない・`formats` の値が誤り・`max_warnings` が負 | `invalid_arguments`（details 無し） | `invalid_arguments`（文はいまのまま） | `argument: <名前>` |
   | 未知の名前・大文字小文字の違う名前・型の誤り | `invalid_arguments`（encoding/json の文。大文字小文字の違いは通っていた） | `invalid_arguments`（mcptool の `unknown argument "…"`・`argument "…" must be …`） | `argument: <名前>` |
   | `get_usage` に引数を付けた | 読まずに答えていた | `invalid_arguments` | `argument: <名前>` |

4. **work_dir（方針 §2.4）**:
   - リゾルバは `cmd` の `newServer` で `mcptool/workdir.New(pgwd.Options{Protected: ownPlaces(), RequiredHint: …})` として作る。
   - `RequiredHint` の文はいまのまま（「Results come back as paths, and a path you cannot open is worth nothing.」）。`work_dir_required` の文は変わらない。
   - `render` は、これまでどおり `Resolve(ctx, a.WorkDir)` で作業ディレクトリを得る。スキーマで必須にした `work_dir` を `_meta` だけで渡す呼び出しも、断らない（mcptool v0.1.5 以上）。
   - `fsio` は、`LocalPath`・`OutboundPath` の 2 つを持つ小さなインターフェイス（`fsio.Judge`）で受けるので、変えない。
   - `internal/workdir` は消す。
5. **起動（方針 §2.3）**:
   - `serve` は `newServer` で `mcptool.New` を作り、`RegisterAll` で登録し、`serve.Run` で走らせる。ログは stderr の slog を `mcptool.Options{Logger}` と `serve.Options{Logger}` に渡す。
   - mcptool の既定（`Workers` 1・`QueueDepth` 256）は、ADR-0001 の値と同じである。instructions はいまのまま送る。
   - SIGINT・SIGTERM は `serve.Run` が受け持つ。
   - stdout の切り離しは、`isolateStdout` を `serve.GuardStdout` に替える。`GuardStdout` は errno だけを返すので、呼ぶ側でいまの前置き（「report-studio-mcp: cannot isolate stdout:」）を付ける。試験が差し替えられるように、`guardStdout` という変数を通して呼ぶ。
   - ローカルの `serve` 関数は、パッケージ名と重なるので `serveMCP` にする。
6. **試験（方針 §5）**:
   - `render` の試験の `call` は、捨て駒のサーバに `render` を登録して mcptool 越しに呼ぶ。引数の読み取りは、利用者のときと同じになる。取り消しの試験だけは、読み取り済みの構造体でハンドラを直に呼ぶ（`direct`）。
   - 本物のツールの表に対して、`tooltest.ProbeMatrix` と `tooltest.SchemaContract`（`render` は path を返すツール）を当てる。
   - 両方のツールで、未知の名前と大文字小文字の違う名前を、名前を挙げて断ることを確かめる。
   - `_meta` だけで work_dir を渡すと描けること、どちらも無ければこのサーバの文の `work_dir_required` になることを確かめる。
   - `get_usage` の答えが平文であることと、誤りの表が mcptool のコード（`invalid_arguments`・`missing_argument`・`internal_error`）を挙げることも確かめる。
   - `serve` が `Workers`・`QueueDepth` を設定しないこと（AST）と、mcptool の警告が stderr に届くことを確かめる。
   - `TestIsolatedStdoutCarriesOnlyTheStream` は、`guardStdout` を通して子プロセスで同じことを確かめる。
   - 移行の前後を `mcpsnap` v0.1.6 で比べる。前は v0.4.0、後は `dist/` のバイナリで、どちらも HOME を切り離して走らせた。
7. **依存**: `github.com/nlink-jp/mcptool` v0.1.6 を足す（work_dir を取るサーバの下限は v0.1.5。方針 §2.4）。`github.com/nlink-jp/mcp` は v0.4.0 になる（mcptool が求める）。依存の決まりのとおり、どちらも nlink-jp のモジュールである。
8. **版**: minor を上げる（v0.5.0）。

## 外から見える変化（mcptool の詳細設計 §5.1 から）

- 引数の誤りに `details.argument` が入る。必須の欠けは `missing_argument`、空・空白だけは `invalid_arguments` になる（3 の表）。
- 大文字小文字の違う名前を断る。`get_usage` は引数を断る。
- `get_usage` の答えは平文になる。いままでは JSON の文字列（引用符で囲み、改行を `\n` に逃がした形）だった。
- `<`・`>`・`&` は逃がさずに届く（`\u003c`・`\u003e`・`\u0026` ではなく、そのまま）。値は同じ。結果（警告の文。原稿の HTML を名指す `raw_html` など）と誤りの文に当たる。
- 書き出せない結果は、JSON-RPC の誤りではなく `internal_error` の結果になる。コードを持たない誤りは、平文ではなく `internal_error` の JSON になる。`get_usage` の誤りの表に `internal_error` の行を足し、`invalid_arguments`・`missing_argument` の行を新しい振る舞いに合わせる。
- 1 つの呼び出しに誤りが重なると、最初に報告するものが変わることがある（未知 → 欠け → 型）。必須の引数の欠けは、作業ディレクトリが無いことより先に報告する。`{"workspace_id": "ws"}`（`work_dir` も `source` も無い）は、`work_dir_required` ではなく `source` の `missing_argument` になる。

`mcpsnap` で見えた差は、引数の誤りの `details.argument` と、`get_usage` が未知の引数を断るようになったことだけである。instructions とツールの記述・スキーマは変わらない。

これらは 1 つのコミットにする。どれも殻を mcptool に替えたことから出るもので、切り離せない。

## 見つけた不具合（移行で閉じる）

- 引数の読み取りが encoding/json だったので、大文字小文字の違う名前（`Source`・`Work_dir` など）を宣言した名前として受け入れていた。mcptool は区別して断る。
- `get_usage` は引数を読まず、未知の名前を受け入れていた。`AddNoArgs` で mcptool が断る。
- 空白だけの `source` が空の検査を通り、`file_not_found` として断られていた。空と同じく `invalid_arguments` で断る。
- コードを持たない誤りが平文で、書き出せない結果が JSON-RPC の誤りで返っていた。`internal_error` にした。
- ホームディレクトリが分からないとき、`ownPlaces` は場所を 1 つも返さなかった。そのため、`config.Paths` がなお設定を読む `$XDG_CONFIG_HOME/report-studio-mcp` が守られず、作業ディレクトリにでき、`config.toml` を原稿として組めた。守る場所は `config.Paths` そのものから作るようにし、読む場所と守る場所が食い違わないようにした。相対パスの home（起動した場所によって読む先が変わる）は、もう読まない。どの HOME・XDG_CONFIG_HOME でも守る場所が読む場所と一致すること、サーバのリゾルバが設定のディレクトリを断ることを試験で押さえる（この移行の検証で見つかった。移行の前からあった）。
- `isolateStdout` は、stdout を複製してから close-on-exec を付けるまでの間、fork の錠を持っていなかった。同時に走る exec が、その間に MCP の流れを子へ渡しうる。`serve.GuardStdout` は錠を持ってこの 2 つを行う。

## Consequences

- `internal/tools` に残るのは、ツール、その検査、組版と、ファイルの決まり（`fsio`）だけになる。`internal/toolerr` には、コードの定数だけが残る。
- 作法の不具合は mcptool で一度直せば、下限を上げたときに届く。

## Alternatives considered

| 案 | 採らない理由 |
|---|---|
| `internal/mcpserver` を mcptool の上の薄い層として残す | 写しを残すことになり、ADR-031 の目的に反する |
| `isolateStdout` を残す | 同じことを mcptool が錠を持って行う。写しを残す理由が無い |
| `get_usage` を JSON の文字列のまま返す | 組織の作法（`get_usage` は平文）とずれる。読む側は逃がしを解く手間を負っていた |

## References

- 組織 ADR-031（作法の層を 1 つのモジュールに置く）
- nlink-jp/mcptool v0.1.6: `docs/ja/migration.ja.md`・`docs/ja/design.ja.md` §5.1
- ADR-0001（プロトコル層）
