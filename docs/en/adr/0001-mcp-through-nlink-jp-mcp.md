# ADR-0001: The MCP protocol layer becomes nlink-jp/mcp — both eras

| Field | Value |
|-------|-------|
| Status | **Accepted** (2026-11-28) |
| Date | 2026-11-28 |
| Binds | report-studio-mcp |
| Decision makers | nlink-jp maintainers |
| Triggered by | Organization ADR-030 (every MCP implementation speaks both eras and takes its protocol layer only from nlink-jp/mcp); issue nlink-jp/report-studio-mcp#2 |

This is the repository's first ADR; earlier decisions live in the RFP (`docs/ja/report-studio-mcp-rfp.ja.md`).

## Context

`internal/mcpserver`, `internal/transport` and `internal/jsonrpc` were a hand-written stdio MCP server, ported from
chrome-pilot-mcp, fixed at 2024-11-05 and speaking the legacy era only (the `initialize` handshake), so a modern-only
client of the 2026-07-28 revision could not reach it. report-studio-mcp belongs to family C (mcpserver; nlink-jp/mcp's
server-migration §1), whose reference implementation is data-toolbox-mcp (its ADR-0013). The re-measurement of the
real peers (2026-11-27, ADR-030 §7) is recorded in asn-lookup's ADR-0001: Claude Code 2.1.311, gem-agent and lagent
are all dual-era.

## Decision

Follow the common policy (nlink-jp/mcp's `docs/en/server-migration.md`, v0.3.0), with these items for this
repository:

1. **The shape seen from outside stays (policy §2).** *(Replaced by ADR-0002, 2026-11-29: `internal/mcpserver` and `internal/transport` are gone; the tools register on nlink-jp/mcptool.)* `mcpserver.New(name, version, transport, logger)`,
   `RegisterTool`, `Tools`, `SetInstructions`, `RequestMeta`, `WithRequestMeta`, `RawResult` and `ContentBlock` stay;
   nothing is added. `Serve(ctx)` calls `AddTool` in registration order, then `ToolServer.Serve`. A handler's value
   becomes the same content as before (a `RawResult` verbatim, any other value one JSON text block, a
   `*toolerr.Error` its JSON as an isError, any other error its text as an isError); `req.Meta` goes into the ctx.
2. **The layer's own panic recovery goes (policy §4).** A panic in a call is the module's -32603 and the server goes
   on; it used to be an isError `internal_error` result. Nothing else produced `internal_error`, so the code and its
   row in `get_usage` go; the usage text names the -32603 in its place. The typesetter's own `panic(stop{...})`
   inside `pdf.Layout` is unaffected: it is recovered there.
3. **Transport (policy §2)**: `transport.NewStdioTransport(in, out)` stays as the holder of the two streams (`In`,
   `Out`); its 1 MiB `bufio.Scanner` and read/write code go. The fd-level isolation of stdout (`isolateStdout`; mcptool's `serve.GuardStdout` since ADR-0002) is
   untouched: the module writes to the private descriptor it is handed. `internal/jsonrpc` goes.
4. **Options (policy §2)**: `Workers` 1 (calls were served one at a time), `QueueDepth` 256; the logger is the one
   `cmd` builds on stderr.
5. **Signals (policy §2)**: serve ran on `context.Background()` and handled no signal, so SIGINT and SIGTERM ended
   the process at once. They now cancel the server's ctx (`signal.NotifyContext`); `Serve` returns within the
   module's shutdown grace (5 s).
6. **Behaviour that changes (policy §4)**:
   - An unknown tool is -32602 instead of -32601; `ping` gets `{}` instead of -32601.
   - `tools/*` before initialize is -32602, and so are `arguments` that is not an object.
   - A request with `"id":null` gets -32600 (it was silent, as a notification).
   - The line cap goes from 1 MiB to 16 MiB; a line over it gets -32600 and reading goes on (it stopped). A blank line
     is no longer answered (it got -32700).
   - A failed write to stdout stops the server (it was logged and reading went on).
   - The version moves from a fixed 2024-11-05 to legacy negotiation and the modern era.
7. **Cancellation (policy §5)**: `notifications/cancelled` cancels the call's ctx and the module sends no answer for
   it. `render` checks the ctx before typesetting, produces every output (PDF and .docx) before it writes any, and
   checks the ctx once more before writing, so a cancelled render writes nothing. Typesetting itself does not look at the ctx: once started it runs to its end or to its own 45 s budget.
8. **Dependency**: `github.com/nlink-jp/mcp` is added — an nlink-jp module, as the dependency rule requires.
9. **Version**: minor (v0.4.0).

## Defects found (fixed in their own fix commit)

- **A cancelled render would have written its files.** Once the module cancels calls, a `render` the client gave up
  on went on to place its PDF and .docx in the work directory. It now stops before typesetting, and produces both
  outputs before writing either, so a cancellation while the .docx is made leaves no new PDF beside an old .docx
  (server-migration §5). Tests cancel before typesetting and after each output; writing as each is made fails them.
- **AGENTS.md and CLAUDE.md said the TOML reader is written here.** The config file has been read by nlink-jp/toml
  since output profiles were added; they now say so.

## Consequences

- Modern-only clients reach it too; legacy clients are answered as before.
- Tests run through the module's `client` (`internal/mcpserver`, `cmd`; since ADR-0002, mcptool's `tooltest`); a test against the three probe clients and
  a signal test were added. The e2e test opens the built binary with the module's client and still fails on any
  stdout line that is not JSON-RPC.

## Alternatives considered

| Alternative | Why not |
|---|---|
| Drop `mcpserver` and register the tools on the module directly | Every tool's and test's registration would change; the thin layer leaves the tools unchanged (ADR-0002 later did this, on nlink-jp/mcptool) |
| Keep `internal_error` for a recovered panic | Policy §3 leaves panics to the module, whose answer every migrated server shares |
| Make typesetting itself stop on cancellation | `pdf.Layout` and the .docx writer would take a ctx through every stage; a cancelled render already writes nothing, and the 45 s budget bounds the rest |

## References

- Organization ADR-030, ADR-025, ADR-024
- nlink-jp/mcp v0.3.0: `docs/en/server-migration.md`
- data-toolbox-mcp ADR-0013 (family C's reference implementation)
- asn-lookup ADR-0001 (the re-measured peers)
- Issue nlink-jp/report-studio-mcp#2
