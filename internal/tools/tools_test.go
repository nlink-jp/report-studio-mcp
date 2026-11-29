package tools

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nlink-jp/mcptool/tooltest"
)

// get_usage answers the reference as plain text (it was a JSON string,
// quoted and escaped; ADR-0002), and refuses an argument it does not take.
func TestGetUsageReturnsTheReference(t *testing.T) {
	cl := tooltest.Open(t, testServer)
	r := tooltest.Call(t, cl, "get_usage", `{}`)
	var b struct{ Type, Text string }
	if err := json.Unmarshal(r.Content[0], &b); err != nil {
		t.Fatal(err)
	}
	if r.IsError || b.Type != "text" || !strings.HasPrefix(b.Text, usage[:40]) || !strings.Contains(b.Text, "THIS MACHINE") {
		t.Errorf("get_usage: isError %v, %.120q", r.IsError, b.Text)
	}
	r = tooltest.Call(t, cl, "get_usage", `{"x":1}`)
	if te, ok := tooltest.ToolError(r); !ok || te.Code != "invalid_arguments" || te.Details["argument"] != "x" {
		t.Errorf("get_usage with an argument: %+v", te)
	}
}

// Every warning and error code the server can produce is in get_usage: a
// model can only act on what the reference names.
func TestUsageNamesEveryCode(t *testing.T) {
	codes := serverCodes(t)
	// mcptool's own codes are raised by name, not as written here.
	for _, c := range []string{"invalid_arguments", "missing_argument", "internal_error"} {
		codes[c] = true
	}
	for code := range codes {
		if !strings.Contains(usage, code) {
			t.Errorf("get_usage does not name %s", code)
		}
	}
}

// serverCodes reads every warning and error code the server's own source can
// produce: the codes as written where they are raised, not as copied.
func serverCodes(t *testing.T) map[string]bool {
	t.Helper()
	re := regexp.MustCompile(`(?:warn\(|collect\(|stopErr\(|Code:\s*|Code[A-Za-z]+\s*=\s*|mcptool\.NewError\(|mcptool\.Errorf\(|c\.warn\([^,]+,\s*|\.fail\([^,]+,\s*)"([a-z]+(?:_[a-z]+)+)"`)
	var files []string
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			seen[m[1]] = true
		}
	}
	if len(seen) < 20 {
		t.Fatalf("found only %d codes: %v", len(seen), seen)
	}
	return seen
}
