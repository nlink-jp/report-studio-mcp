package tools

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nlink-jp/mcptool/tooltest"
)

// ADR-030 §7: the real tools against the three probe clients, and ADR-021
// §10's schema contract (render returns paths, so work_dir is required).
func TestTheProbesAndTheSchemaContract(t *testing.T) {
	tooltest.ProbeMatrix(t, testServer)
	tooltest.SchemaContract(t, testServer(t), tooltest.Contract{PathTools: []string{"render"}})
}

// Every tool refuses an argument it does not declare, by name, before it
// runs — get_usage included, which accepted any (ADR-0002) — and a declared
// name spelt in another case is not the declared one.
func TestEveryToolRefusesAnUndeclaredArgumentByName(t *testing.T) {
	cl := tooltest.Open(t, testServer)
	for _, tool := range registeredTools(t) {
		for _, c := range []struct{ args, name string }{
			{`{"no_such_argument":1}`, "no_such_argument"},
			{`{"Work_dir":"/tmp"}`, "Work_dir"},
		} {
			te, ok := tooltest.ToolError(tooltest.Call(t, cl, tool.Name, c.args))
			if !ok || te.Code != "invalid_arguments" || te.Details["argument"] != c.name {
				t.Errorf("%s %s: %+v", tool.Name, c.args, te)
			}
		}
	}
}

// The work directory comes from the argument or, left out, from _meta
// (migration policy §2.4): a call that names it only in _meta renders there,
// and a call with neither is work_dir_required with this server's hint.
func TestTheWorkDirComesFromTheArgumentOrMeta(t *testing.T) {
	dir := workDir(t)
	put(t, dir, "r.md", []byte("# Title\n\nText.\n"))
	cl := tooltest.Open(t, testServer)
	r, err := cl.CallTool(t.Context(), "render", json.RawMessage(`{"workspace_id":"ws","source":"r.md","formats":["docx"]}`),
		map[string]any{"jp.nlink/work_dir": dir})
	if err != nil {
		t.Fatal(err)
	}
	var b struct{ Text string }
	_ = json.Unmarshal(r.Content[0], &b)
	if r.IsError || !strings.Contains(b.Text, `"work_dir":"`+dir+`"`) {
		t.Errorf("_meta only: isError %v, %s", r.IsError, b.Text)
	}
	te, ok := tooltest.ToolError(tooltest.Call(t, cl, "render", `{"workspace_id":"ws","source":"r.md"}`))
	if !ok || te.Code != "work_dir_required" || !strings.HasSuffix(te.Message, "Results come back as paths, and a path you cannot open is worth nothing.") {
		t.Errorf("neither: %+v", te)
	}
}
