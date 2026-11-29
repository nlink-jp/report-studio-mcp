// Package tools registers report-studio-mcp's MCP tools.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/workdir"

	"github.com/nlink-jp/report-studio-mcp/internal/config"
)

// Instructions is the hint initialize hands the client's model before any
// tool list. It names the work_dir contract (organization ADR-021).
const Instructions = "report-studio-mcp typesets a Markdown report manuscript into a PDF and a Word document in your work directory. " +
	"Every call takes work_dir: the absolute path of a directory you can read back (your session or working directory); " +
	"it is required and has no default. Write the manuscript as a file under work_dir, then call render with its path; " +
	"the outputs are written to <work_dir>/<workspace_id>/out/ and returned as paths. Call get_usage first for the full reference."

// RegisterAll registers every implemented tool on the server.
func RegisterAll(ms *mcptool.Server, resolver workdir.Resolver) error {
	if err := mcptool.AddNoArgs(ms, mcptool.Tool{
		Name:        "get_usage",
		Description: "Returns the full reference for this server: the manuscript format, chart JSON, profiles, limits, and the error and warning table with recovery.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(context.Context) (any, error) { return mcptool.Text(usageWithConfig(config.Paths())), nil }); err != nil {
		return err
	}
	r := renderer{resolver: resolver, configPaths: config.Paths()}
	return mcptool.Add(ms, mcptool.Tool{
		Name: "render",
		Description: "Typesets a Markdown manuscript file under work_dir into a PDF and a Word document at <work_dir>/<workspace_id>/out/<source path>.pdf/.docx. " +
			"Returns the output paths, the page count and warnings with manuscript line numbers. Errors only when the output would be wrong.",
		InputSchema: json.RawMessage(renderSchema),
	}, r.render)
}

// usageWithConfig is the reference followed by what this machine's
// configuration offers: the file read, or why it cannot be used, and the
// profiles a render may name.
func usageWithConfig(paths []string) string {
	path, cfg, err := config.Load(paths)
	var b strings.Builder
	b.WriteString(usage)
	b.WriteString("\nTHIS MACHINE\n")
	switch {
	case err != nil:
		fmt.Fprintf(&b, "  configuration: cannot be used — %v\n  (render reports config_invalid until it is fixed)\n", err)
	case path == "":
		b.WriteString("  configuration: none (built-in profiles only)\n")
	default:
		fmt.Fprintf(&b, "  configuration: %s\n", path)
	}
	fmt.Fprintf(&b, "  profiles: %s\n", strings.Join(cfg.Names(), ", "))
	return b.String()
}
