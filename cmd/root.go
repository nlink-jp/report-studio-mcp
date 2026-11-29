// Package cmd implements the CLI entry point.
//
// report-studio-mcp takes no third-party dependencies (see CLAUDE.md), so the
// org's usual cobra scaffold is replaced with stdlib argument handling.
package cmd

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/serve"
	"github.com/nlink-jp/mcptool/workdir"
	"github.com/nlink-jp/pathguard"
	pgwd "github.com/nlink-jp/pathguard/workdir"

	"github.com/nlink-jp/report-studio-mcp/internal/tools"
)

// Version is overridden at build time via -ldflags "-X .../cmd.Version=<vX.Y.Z>".
var Version = "dev"

// Execute parses os.Args and runs the CLI, exiting the process with the
// resulting status code.
func Execute() {
	out := io.Writer(os.Stdout)
	if serving(os.Args[1:]) {
		f, err := guardStdout()
		if err != nil {
			fmt.Fprintln(os.Stderr, "report-studio-mcp: cannot isolate stdout:", err)
			os.Exit(1)
		}
		out = f
	}
	os.Exit(Run(os.Args[1:], os.Stdin, out, os.Stderr))
}

// serving reports whether the arguments start the MCP server.
func serving(args []string) bool {
	return len(args) == 0 || (len(args) == 1 && args[0] == "serve")
}

// guardStdout keeps the JSON-RPC stream for this process alone. Core Text,
// Core Graphics and ImageIO run inside the process, and anything native code
// prints to file descriptor 1 would corrupt the stream (it does not today:
// phase 0, P0-1; this is the second layer). mcptool's serve.GuardStdout
// duplicates the real stdout (close-on-exec, under the fork lock, so no child
// inherits it) for the server to write, and points descriptor 1 at stderr,
// so a stray print lands in the log instead (ADR-0002). A test stands in for
// it.
var guardStdout = serve.GuardStdout

// Run is the testable entry point behind Execute.
//
// With no arguments it serves MCP over stdin/stdout. `version` and
// `--version` print the version; both spellings must print the identical
// string because the shared homebrew formula template runs `--version` in
// its test block.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "version" {
		fmt.Fprintln(stdout, Version)
		return 0
	}
	if slices.Contains(args, "--version") || slices.Contains(args, "-version") {
		fmt.Fprintln(stdout, Version)
		return 0
	}
	// `serve` is the implicit default; accept it explicitly too so client
	// configs can spell out the intent.
	if len(args) > 0 && args[0] == "serve" {
		args = args[1:]
	}
	if len(args) > 0 {
		fmt.Fprintf(stderr, "report-studio-mcp: unknown argument %q (usage: report-studio-mcp [serve] | --version)\n", args[0])
		return 2
	}
	return serveMCP(stdin, stdout, stderr)
}

func serveMCP(stdin io.Reader, stdout, stderr io.Writer) int {
	// MCP owns stdout; all logging goes to stderr.
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	srv, err := newServer(logger)
	if err != nil {
		logger.Error("register", "err", err)
		return 1
	}
	// serve.Run cancels the server's ctx on SIGINT and SIGTERM: the running
	// call is cancelled and Run returns within the shutdown grace; it returns
	// nil for EOF and for the signal (ADR-0002).
	if err := serve.Run(context.Background(), srv, serve.Options{Stdin: stdin, Stdout: stdout, Logger: logger}); err != nil {
		logger.Error("serve", "err", err)
		return 1
	}
	return 0
}

// newServer is the one place the MCP server is built: mcptool's defaults
// (one call at a time, a queue of 256) are the values this server always ran
// with (ADR-0001, ADR-0002).
func newServer(logger *slog.Logger) (*mcptool.Server, error) {
	srv, err := mcptool.New(mcptool.Info{Name: "report-studio-mcp", Version: Version, Instructions: tools.Instructions},
		mcptool.Options{Logger: logger})
	if err != nil {
		return nil, err
	}
	resolver := workdir.New(pgwd.Options{Protected: ownPlaces(), RequiredHint: workDirRequiredHint})
	if err := tools.RegisterAll(srv, resolver); err != nil {
		return nil, err
	}
	return srv, nil
}

// workDirRequiredHint ends the refusal of a call that names no work_dir.
const workDirRequiredHint = "Results come back as paths, and a path you cannot open is worth nothing."

// ownPlaces are this server's own directories, which a work directory may not
// be and a manuscript may not name: its configuration, wherever it is looked
// up.
func ownPlaces() []pathguard.Place {
	// Each place stands on its own: with no home directory, the XDG one is
	// still where config.Paths reads, and still protected.
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		dirs = append(dirs,
			filepath.Join(home, ".config", "report-studio-mcp"),
			filepath.Join(home, "Library", "Application Support", "report-studio-mcp"))
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(x) {
		dirs = append(dirs, filepath.Join(x, "report-studio-mcp"))
	}
	var out []pathguard.Place
	for _, d := range dirs {
		out = append(out, pathguard.Place{Path: d, Kind: pathguard.Protected, Reason: "server_config",
			Why: "it is report-studio-mcp's own configuration directory"})
	}
	return out
}
