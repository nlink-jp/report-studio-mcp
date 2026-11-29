# ADR-0002: The tool conventions come from nlink-jp/mcptool

| Field | Value |
|-------|-------|
| Status | **Accepted** (2026-11-29) |
| Date | 2026-11-29 |
| Binds | report-studio-mcp |
| Decision makers | nlink-jp maintainers |
| Triggered by | Organization ADR-031 (the MCP tool conventions live in one module, and servers stop copying them); issue nlink-jp/report-studio-mcp#3 |

> The Japanese text (`docs/ja/adr/0002-tool-conventions-through-mcptool.ja.md`) is the source; this is its translation.

## Context

ADR-0001 moved the protocol layer onto nlink-jp/mcp. The conventions above it stayed as copied from chrome-pilot-mcp:

- `internal/mcpserver` (`New`, `RegisterTool`, `Tool`, `RequestMeta`, the mapping of results and errors)
- `internal/transport` (the holder of the streams)
- `internal/workdir` (`NewResolverFor(places…)`: the layer that carries pathguard's judgement and `_meta` onto `toolerr` errors)
- `render`'s `decodeArgs` (encoding/json decoding)
- `internal/toolerr`'s `Error` type (`New`, `Newf`, `WithDetails`, `Is`)
- the start-up hook (`notifyContext`), and `isolateStdout`, which isolates stdout at the file-descriptor level

report-studio-mcp is family C, with no job manager. It has two tools, `get_usage` and `render`; `render` requires work_dir.

## Decision

Follow mcptool's migration policy (`docs/en/migration.md`, up to v0.1.6). The items that apply here:

1. **Registering the tools (policy §2.1)**:
   - `tools.RegisterAll(ms, resolver)` registers `get_usage` with `mcptool.AddNoArgs` and `render` with `mcptool.Add`, and returns an error.
   - The schemas stay as they are (both closed).
   - `internal/mcpserver` and `internal/transport` go.
2. **The error type (policy §1)**: `internal/toolerr` becomes the code constants only. `CodeInvalidArguments` and `CodeMissingArgument` name mcptool's constants. Errors are built with `mcptool.NewError`, `Errorf`, `With` and `WithDetails`.
3. **Handlers and errors (policy §2.2)**: `render` receives its decoded `renderArgs`. `decodeArgs` goes (mcptool checks for trailing data too).

   | Case | Now | From here | details |
   |---|---|---|---|
   | `source` or `workspace_id` left out (or `null`) | `source`: `missing_argument` ("source is required…"); `workspace_id`: `invalid_arguments` as a bad name | mcptool's `missing_argument` (`missing required argument "…"`) | `argument: <name>` |
   | `source` empty | `missing_argument` | `invalid_arguments` (message unchanged) | `argument: "source"` |
   | `source` whitespace only | passed (no file at that path: `file_not_found`) | `invalid_arguments` (as empty) | `argument: "source"` |
   | `workspace_id` not a name, a bad `formats` value, a negative `max_warnings` | `invalid_arguments` (no details) | `invalid_arguments` (message unchanged) | `argument: <name>` |
   | An unknown name, a name in another case, a wrong type | `invalid_arguments` (encoding/json's wording; a name in another case passed) | `invalid_arguments` (mcptool's `unknown argument "…"`, `argument "…" must be …`) | `argument: <name>` |
   | `get_usage` given an argument | answered without reading it | `invalid_arguments` | `argument: <name>` |

4. **work_dir (policy §2.4)**:
   - The resolver is built in `cmd`'s `newServer` as `mcptool/workdir.New(pgwd.Options{Protected: ownPlaces(), RequiredHint: …})`.
   - `RequiredHint` keeps today's sentence ("Results come back as paths, and a path you cannot open is worth nothing."). The `work_dir_required` message is unchanged.
   - `render` still gets the work directory through `Resolve(ctx, a.WorkDir)`. A call that names the required `work_dir` only in `_meta` is not turned away (mcptool v0.1.5 or later).
   - `fsio` takes a small interface with `LocalPath` and `OutboundPath` (`fsio.Judge`), so it does not change.
   - `internal/workdir` goes.
5. **Serving (policy §2.3)**:
   - `serve` builds the server in `newServer` with `mcptool.New`, registers with `RegisterAll` and runs it with `serve.Run`. The log is the stderr slog, passed in `mcptool.Options{Logger}` and `serve.Options{Logger}`.
   - mcptool's defaults (`Workers` 1, `QueueDepth` 256) are ADR-0001's values. The instructions are sent as before.
   - SIGINT and SIGTERM are `serve.Run`'s.
   - The stdout isolation `isolateStdout` becomes `serve.GuardStdout`. `GuardStdout` returns only the errno, so the caller keeps today's prefix ("report-studio-mcp: cannot isolate stdout:"). It is called through a variable, `guardStdout`, so a test can stand in for it.
   - The local `serve` function becomes `serveMCP`, since the package name is taken.
6. **Tests (policy §5)**:
   - `render`'s test helper `call` registers `render` on a throwaway server and calls it through mcptool, so the arguments are read as a client's are. Only the cancellation tests call the handler directly, with a decoded struct (`direct`).
   - `tooltest.ProbeMatrix` and `tooltest.SchemaContract` (`render` is a tool that returns paths) run against the real tool table.
   - Both tools refuse an unknown name and a name in another case, by name.
   - A call naming work_dir only in `_meta` renders there; with neither, `work_dir_required` carries this server's sentence.
   - `get_usage` is checked to answer in plain text, and its error table to name mcptool's codes (`invalid_arguments`, `missing_argument`, `internal_error`).
   - `serve` sets no `Workers` or `QueueDepth` (AST), and mcptool's warnings reach stderr.
   - `TestIsolatedStdoutCarriesOnlyTheStream` checks the same in a child process, through `guardStdout`.
   - Before and after are compared with `mcpsnap` v0.1.6 (before: v0.4.0; after: the `dist/` binary; both with HOME cut off).
7. **Dependency**: add `github.com/nlink-jp/mcptool` v0.1.6 (the floor for a server that takes work_dir is v0.1.5; policy §2.4). `github.com/nlink-jp/mcp` becomes v0.4.0 (mcptool requires it). As the dependency rule says, both are nlink-jp modules.
8. **Version**: a minor bump (v0.5.0).

## What changes outside (from mcptool's detailed design §5.1)

- Argument errors carry `details.argument`. A required argument left out is `missing_argument`; an empty or whitespace-only one is `invalid_arguments` (the table in 3).
- A name in another case is refused. `get_usage` refuses arguments.
- `get_usage` answers in plain text. Until now it was a JSON string (quoted, newlines escaped as `\n`).
- `<`, `>` and `&` arrive unescaped: as they are, not as `\u003c`, `\u003e`, `\u0026`. The values are the same. This touches results (warning texts, `raw_html` naming the manuscript's HTML, for one) and error texts.
- A result that cannot be encoded is an `internal_error` result instead of a JSON-RPC error; an error with no code is `internal_error` JSON instead of plain text. `get_usage`'s error table gains an `internal_error` row, and its `invalid_arguments` and `missing_argument` rows follow the new behaviour.
- With several problems in one call, the first one reported may change (unknown → missing → type). A required argument left out is now reported before a missing work directory: `{"workspace_id": "ws"}` (no `work_dir`, no `source`) is `missing_argument` for `source`, where it was `work_dir_required`.

The differences `mcpsnap` showed are the argument errors' `details.argument` and `get_usage` refusing an unknown argument, and nothing else. The instructions and the tools' descriptions and schemas are unchanged.

These changes are one commit: all of them follow from replacing the shell with mcptool and none can be had apart from the others.

## Defects found (closed by the migration)

- Arguments were decoded with encoding/json, so a name in another case (`Source`, `Work_dir`, …) was taken as the declared one. mcptool tells them apart and refuses it.
- `get_usage` did not read its arguments and accepted unknown names. With `AddNoArgs`, mcptool refuses them.
- A whitespace-only `source` passed the empty check and was refused as `file_not_found`. It is refused as empty, `invalid_arguments`.
- An error with no code came back as plain text, and a result that could not be encoded as a JSON-RPC error. Both are `internal_error`.
- When the home directory could not be determined, `ownPlaces` returned no place at all, so `$XDG_CONFIG_HOME/report-studio-mcp` — where `config.Paths` still reads the configuration — was not protected: it could be the work directory, and `config.toml` rendered as a manuscript. The protected places are now taken from `config.Paths` itself, so what is read and what is protected cannot drift apart; a relative home, which put the file wherever the server was started, is no longer read. Tests hold the places to the read paths for any HOME and XDG_CONFIG_HOME, and the server's resolver to refusing the configuration directory (found by this migration's verification; present before it).
- `isolateStdout` did not hold the fork lock between duplicating stdout and marking the duplicate close-on-exec, so an exec running at the same moment could hand the MCP stream to a child. `serve.GuardStdout` does both under the lock.

## Consequences

- `internal/tools` keeps only the tools, their checks and the typesetting, with the file rules in `fsio`; `internal/toolerr` only the code constants.
- A defect in the conventions is fixed once in mcptool and arrives when the floor is raised.

## Alternatives considered

| Option | Why not |
|---|---|
| Keep `internal/mcpserver` as a thin layer over mcptool | It keeps a copy, against ADR-031's purpose |
| Keep `isolateStdout` | mcptool does the same, under the lock; there is no reason to keep a copy |
| Keep `get_usage` a JSON string | It departs from the organization's convention (`get_usage` is plain text), and the reader had to undo the escaping |

## References

- Organization ADR-031 (the conventions layer in one module)
- nlink-jp/mcptool v0.1.6: `docs/en/migration.md`, `docs/en/design.md` §5.1
- ADR-0001 (protocol layer)
