# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.5.1] - 2026-12-31

### Fixed

- Release archives no longer contain the absolute paths of the machine that built
  them (`go build -trimpath`), and `make verify-release` refuses an
  archive that does.
- Built with Go 1.27.5, which `go.mod` now requires (it was 1.26.2). The
  published binaries were built with Go 1.27.4, whose standard library has
  GO-2026-7037, GO-2026-7038, GO-2026-7039, GO-2026-7049, GO-2026-7051 and
  GO-2026-7052.

## [0.5.0] - 2026-11-29

### Changed

- **The MCP tools run on the organization's tool-conventions module,
  nlink-jp/mcptool** (ADR-0002, organization ADR-031): arguments are decoded
  before a tool runs, the server is run by mcptool's `serve.Run`, stdout is
  guarded by `serve.GuardStdout`, the work_dir resolver is mcptool's, and the
  error type is mcptool's. What a client sees:
  - **Argument errors name the argument** in `details.argument`.
    `workspace_id` or `source` left out (or `null`) is `missing_argument`,
    worded `missing required argument "…"`; an empty or whitespace-only
    `source` is `invalid_arguments` (an empty one was `missing_argument`).
  - An unknown name, a name in another case or a wrong type is worded
    `unknown argument "…"` / `argument "…" must be …`.
  - **`get_usage` answers in plain text** (it was a JSON string, quoted and
    escaped), and its error table gains `internal_error`.
  - `<`, `>` and `&` arrive unescaped in results and error texts. The values
    are the same.
  - With several problems in one call, the first one reported may change
    (unknown → missing → type); a required argument left out is reported
    before a missing work directory.
  - The `work_dir_required` message is unchanged.

### Fixed

- A name in another case (`Source`, `Work_dir`) was accepted as the declared
  one. It is refused as an unknown argument.
- `get_usage` did not read its arguments and accepted unknown names.
- A whitespace-only `source` was refused as `file_not_found`; it is
  `invalid_arguments`, as an empty one.
- An error with no code came back as plain text, and a result that could
  not be encoded as a JSON-RPC error. Both are `internal_error`.
- With no home directory, the server protected none of its own
  configuration directories, so `$XDG_CONFIG_HOME/report-studio-mcp` could be
  the work directory and its `config.toml` rendered as a manuscript. The
  protected directories are now taken from the configuration paths
  themselves, and a relative `HOME` is no longer read from.
- The stdout isolation did not hold the fork lock between duplicating stdout
  and marking it close-on-exec, so an exec at that moment could hand the MCP
  stream to a child. `serve.GuardStdout` does both under the lock.

### Dependencies

- `github.com/nlink-jp/mcptool` v0.1.6 is added; `github.com/nlink-jp/mcp`
  becomes v0.4.0 (mcptool requires it).

## [0.4.0] - 2026-11-28

### Added

- **The MCP server speaks both eras of the protocol** (ADR-0001): the
  2026-07-28 revision, whose clients probe with `server/discover`, as well as
  the earlier `initialize` handshake (2025-11-25, 2025-06-18, 2024-11-05; it was
  fixed at 2024-11-05). The protocol layer is now the organization's shared
  module nlink-jp/mcp (organization ADR-030); the tools, their results and the
  instructions are unchanged.

### Changed

- Protocol details now follow the module:
  - an unknown tool is -32602 (it was -32601); `ping` is answered `{}` (it was
    -32601);
  - `tools/list`, `tools/call` and unknown methods before `initialize` are
    refused with -32602;
  - `arguments` that is not an object is refused with -32602;
  - a request with `"id":null` gets -32600 (it was silent, as a notification);
  - a line may be up to 16 MiB (it was 1 MiB); a longer one gets -32600 and
    reading goes on (it stopped the server); a blank line is skipped (it got
    -32700); a batch gets -32600; a line that is not JSON is answered
    "parse error";
  - a failed write to stdout stops the server (it was logged and reading went
    on);
  - a panic in a tool is answered -32603 and the server goes on; it was an
    `internal_error` result, a code nothing else produced and which is gone;
  - up to 256 calls wait behind a running one; more are refused with -32603
    "server busy";
  - `notifications/cancelled` now cancels the call, which is not answered; a
    cancelled `render` writes nothing (typesetting already started runs to
    its end or to its 45 s budget);
  - SIGINT and SIGTERM end the server even while it waits for input, within
    the module's shutdown grace (5 s); serve handled no signal before.

  Requests piped in are still all answered before the server exits at end of
  input.

- `make package` runs `govulncheck ./...` first (`make vuln`) and stops on a
  finding, so a release cannot be built past one.

## [0.3.0] - 2026-11-04

### Added

- **A bundled skill, `report-manuscript`** (#1, organization ADR-027; RFP
  Discussion Log 22). It covers:
  - choosing the profile and the front matter;
  - the caption form the typesetter keeps with its table or figure;
  - grouping short chapters under `formal`;
  - wide tables, charts and diagrams;
  - the two directives as escape hatches;
  - what to change in the manuscript for each warning;
  - the gather → manuscript → `render` → revise run.

  It builds on `get_usage` instead of restating it.
- **The skill ships on every release** as `report-manuscript-vX.Y.Z.zip`,
  with the skill folder at the zip's root. `make package` builds it, and
  `make verify-release` refuses a release whose skill zip is missing, stale, or
  built from a dirty tree. `make install-skill` unpacks it. The README says how
  gem-agent, lagent, the app and Claude Code install it.
- `make test` runs the organization's skill validator, and
  `internal/tools/skill_test.go` holds the skill to the server:
  - every backticked snake_case identifier or `key:` must be a tool, schema
    property, raised code, json/toml tag or front-matter key the parser
    accepts;
  - every directive must parse as one;
  - the example manuscripts must parse without a warning, with their table
    paired with its caption.

### Fixed

- **`get_usage` now names `workspace_failed`.** render returns it when a file
  under the work directory cannot be read or written, or the typesetter fails.
  The check that `get_usage` names every code missed it, because it read only
  some of the forms that raise a code. It now reads them all.

## [0.2.0] - 2026-11-04

### Added

- Page breaks and placement, from a real user's report on a 42-page `formal`
  document (RFP §2, Discussion Log 14-17):
  - captions (a bold-only paragraph, or one starting `表1：`, `図1：`,
    `Table 1:`, `Figure 1:`, with an italic note line) and headings of every
    level stay on the same page as the start of what follows;
  - headings are never split, and a paragraph never leaves a single line
    alone on a page;
  - charts, diagrams and images that do not fit the rest of a page are shrunk
    to fit (not below 70%) or move on with their caption;
  - numbers in table cells (`1,234,567`, `12.34%`, `▲１２．３４％`, IP
    addresses, numbers with units such as `100mg` or `US$1,234`) are not
    broken across lines; identifiers where letters come before digits
    (hashes, UUIDs, CVE IDs) are not treated as numbers;
  - `break_before` (`h1`, `h2`, `none`) in profiles and the front matter;
  - the directives `<!-- pagebreak -->` and `<!-- keep-with-next -->`;
  - warnings `cell_token_split`, `caption_separated` and `mermaid_scaled`;
  - the .docx carries the same as keep-with-next, page-break-before and
    widow-control properties, and its number columns are as wide as Core Text
    measures the numbers.

### Changed

- **`formal` now starts every top-level `##` chapter on a new page** (a
  default change: documents in `formal` get longer). A document with a cover
  and contents is opened chapter by chapter; set `break_before = "none"` in a
  profile, or `break_before: none` in the front matter, for the old layout.
- An HTML comment holding only `pagebreak` or `keep-with-next` is no longer
  shown as text or warned about as `raw_html`.

## [0.1.1] - 2026-11-04

### Security

- **Checking that `work_dir` is writable no longer writes anything.** The
  check comes from nlink-jp/pathguard, now v0.3.1 (nlink-jp/pathguard#1). It
  used to create and remove a probe file by name after judging the directory
  by name, so a path component swapped for a link in between could put the
  probe inside a protected place. It is now `access(2)` (`W_OK|X_OK`),
  which writes nothing.

## [0.1.0] - 2026-11-04

### Known limitations

- The .docx has not been checked in Microsoft Word; it was checked against
  ECMA-376 part by part and opened in Pages 15.4 and LibreOffice 26.8 (see the
  README's Limitations).

### Added

- `render`: typesets a Markdown manuscript under `work_dir` into a PDF at
  `<work_dir>/<workspace_id>/out/<source>.pdf` with macOS Core Text and Core
  Graphics (Hiragino, Japanese line breaking, subset-embedded fonts), and
  returns the output paths, page count and warnings with manuscript lines
  (`max_warnings` caps how many are returned in full).
- Word output (`.docx`, written by default alongside the PDF; `formats` picks
  one): styles derived from the profile, real footnotes, numbered lists that
  restart per list, tables with a repeating header, the same pictures and
  charts, a cover without header or footer, a table of contents field linked
  to its headings, page numbers and the classification header.
- Profiles: built-in `standard`, `formal` (cover, table of contents, Mincho
  body) and `compact`; operator profiles in `config.toml` extending a
  built-in (page, margins, fonts, sizes, colours, chart palette, cover, table
  of contents and its title, cover logo), read strictly with nlink-jp/toml per
  call; front matter `profile`, `cover` and `toc`.
- PDF cover page and table of contents whose entries link to their headings.
- Manuscripts: CommonMark 0.31.2 (all 652 spec examples), GitHub's tables,
  strikethrough, task lists and autolinks (GFM 0.29-gfm), footnotes, alerts,
  and an optional front matter (title, subtitle, author, date, classification,
  profile).
- ` ```chart ` blocks: bar (vertical, horizontal, grouped, stacked), line and
  scatter charts drawn from JSON, with the organisation's data-visualisation
  marks and colour-blind-safe palette.
- ` ```mermaid ` blocks drawn with nlink-jp/mermaid-render v0.6.0; a diagram
  that cannot be drawn is shown as its source with a warning.
- PNG and JPEG images from files under the work directory.
- Limits from phase 0's measurements (manuscript, pages, tables, chart points,
  images, a shared pixel budget for images and diagrams, output bytes).
- `get_usage`: the full reference, including the error and warning table.
- Safety: every read and write through `os.Root`, kernel-named paths judged by
  pathguard's floor, regular files only, outputs placed under a fresh name and
  renamed; only http, https and mailto links are clickable; the JSON-RPC stdout
  is isolated at the descriptor level.
- A pre-release independent review (security, parser, output) and its
  fixes: a panicking tool no longer stops the server; charts with degenerate
  ranges finish and huge ones stay within a raster limit; long paragraphs and
  repeated pictures render in linear time, and every call has a 45 s deadline;
  the parser's table and footnote work is bounded; the opened work directory is
  validated by its kernel name, hard links and linked output directories are
  refused; defanged indicators stay unlinked; table cells keep strikes and
  links; deep nesting, long covers, empty headings and right-to-left text keep
  their text; notes referred to only from other notes stay in the .docx.
- Docs: the RFP and the phase 0 criteria and results
  ([docs/en/report-studio-mcp-rfp.md](docs/en/report-studio-mcp-rfp.md),
  [docs/en/phase0-criteria.md](docs/en/phase0-criteria.md)).
