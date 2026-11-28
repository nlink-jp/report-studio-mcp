// Package e2e drives the built binary over stdio the way an MCP client does,
// opened with nlink-jp/mcp's client: the only test that sees the real process
// — descriptor isolation, the real mermaid engine, the real fonts.
package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nlink-jp/mcp"
	"github.com/nlink-jp/mcp/client"

	"github.com/nlink-jp/report-studio-mcp/internal/pdf"
)

func build(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "report-studio-mcp")
	cmd := exec.Command("go", "build", "-o", bin, "..")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1", "MACOSX_DEPLOYMENT_TARGET=26.0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

const manuscript = "---\ntitle: 通しの試験\n---\n\n# 構成\n\n" +
	"```mermaid\nflowchart LR\n  A[受信] --> B{判定}\n  B -->|不審| C[隔離]\n  B -->|正常| D[配送]\n```\n\n" +
	"```mermaid\njourney\n  title 描けない種類\n```\n\n" +
	"```chart\n{\"type\":\"line\",\"x\":{\"categories\":[\"9月\",\"10月\",\"11月\"]},\"series\":[{\"name\":\"受信\",\"values\":[120,180,150]},{\"name\":\"隔離\",\"values\":[3,9,4]}]}\n```\n"

func TestServeRendersOverStdio(t *testing.T) {
	bin := build(t)
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "r.md"), []byte(manuscript), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	// Every line on stdout must be JSON-RPC: native code linked in must not
	// reach the protocol channel. The lines are checked on their way to the
	// client.
	pr, pw := io.Pipe()
	var stray []string
	var strayMu sync.Mutex
	go func() {
		lines := bufio.NewScanner(stdout)
		lines.Buffer(make([]byte, 1<<20), 16<<20)
		for lines.Scan() {
			if !json.Valid(lines.Bytes()) {
				strayMu.Lock()
				stray = append(stray, lines.Text())
				strayMu.Unlock()
				continue
			}
			_, _ = pw.Write(append(append([]byte{}, lines.Bytes()...), '\n'))
		}
		_ = pw.Close()
	}()

	// The binary is opened the way a dual-era MCP client opens it, with
	// nlink-jp/mcp's client (organization ADR-030 §6).
	conn, err := client.NewLineConn(pr, stdin, func() { _ = cmd.Process.Kill() }, client.LineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cl, err := client.Open(ctx, conn, client.Options{Client: mcp.Implementation{Name: "e2e", Version: "1"}})
	if err != nil {
		t.Fatalf("open: %v; stderr:\n%s", err, stderr.String())
	}
	defer func() { _ = cl.Close() }()
	if cl.Era() != mcp.EraModern || cl.Instructions() == "" {
		t.Errorf("era %v, instructions %q", cl.Era(), cl.Instructions())
	}
	list, err := cl.ListTools(ctx)
	if err != nil || !slices.ContainsFunc(list.Tools, func(tl client.Tool) bool { return tl.Name == "render" }) {
		t.Fatalf("tools/list: %+v, %v", list, err)
	}
	res, err := cl.CallTool(ctx, "render", map[string]any{"work_dir": work, "workspace_id": "ws", "source": "r.md"}, nil)
	if err != nil {
		t.Fatalf("render: %v; stderr:\n%s", err, stderr.String())
	}
	if res.IsError {
		t.Fatalf("render failed: %s", res.Content)
	}
	var out struct {
		Outputs []struct {
			AbsPath string `json:"abs_path"`
		} `json:"outputs"`
		Warnings []struct {
			Line int    `json:"line"`
			Code string `json:"code"`
		} `json:"warnings"`
	}
	var block struct {
		Text string `json:"text"`
	}
	if len(res.Content) != 1 || json.Unmarshal(res.Content[0], &block) != nil {
		t.Fatalf("render content: %s", res.Content)
	}
	text := block.Text
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("result text: %v\n%s", err, text)
	}
	if len(out.Warnings) != 1 || out.Warnings[0].Code != "mermaid_fallback" || out.Warnings[0].Line != 14 {
		t.Errorf("warnings = %+v, want one mermaid_fallback at line 14", out.Warnings)
	}
	data, err := os.ReadFile(out.Outputs[0].AbsPath)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := pdf.ExtractText(data)
	if err != nil {
		t.Fatal(err)
	}
	flat := strings.Join(strings.Fields(got), "")
	for _, want := range []string{"通しの試験", "構成", "journey", "受信", "隔離"} {
		if !strings.Contains(flat, want) {
			t.Errorf("PDF lacks %q", want)
		}
	}
	strayMu.Lock()
	if len(stray) != 0 {
		t.Errorf("stdout carried something that is not JSON-RPC: %q", stray)
	}
	strayMu.Unlock()
	if os.Getenv("REPORT_STUDIO_E2E_PDF") != "" {
		_ = os.WriteFile(os.Getenv("REPORT_STUDIO_E2E_PDF"), data, 0o644)
	}
}
