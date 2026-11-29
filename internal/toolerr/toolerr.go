// Package toolerr holds the stable error codes report-studio-mcp's tools
// return, for a client to branch on. The error itself is nlink-jp/mcptool's
// (ADR-0002): {code, message, details}.
package toolerr

import "github.com/nlink-jp/mcptool"

const (
	CodeInvalidArguments = mcptool.CodeInvalidArguments

	// Work directory, per organization ADR-021. Split out so a caller can
	// tell "you did not pass one" from "it is not there" from "this server
	// refuses to write there".
	CodeWorkDirRequired    = "work_dir_required"
	CodeWorkDirInvalid     = "work_dir_invalid"
	CodeWorkDirNotFound    = "work_dir_not_found"
	CodeWorkDirNotWritable = "work_dir_not_writable"
	CodeWorkDirDenied      = "work_dir_denied"
	// A file argument outside work_dir, or on the credential blacklist
	// (ADR-021 §7); details.reason says which.
	CodePathNotAllowed  = "path_not_allowed"
	CodeFileNotFound    = "file_not_found"
	CodeMissingArgument = mcptool.CodeMissingArgument
	CodeWorkspaceFailed = "workspace_failed"
	// A manuscript, an image or the output is over one of the limits;
	// details name the limit and the size.
	CodeLimitExceeded = "limit_exceeded"
)
