package cmd

import (
	"bytes"
	"context"
	"fmt"
	"github.com/nlink-jp/mcptool/serve"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nlink-jp/mcp"
	"github.com/nlink-jp/mcp/client"

	"github.com/nlink-jp/report-studio-mcp/internal/tools"
)

// The shared homebrew formula template — used by every tool in the org — runs
// `<binary> --version` in its test block. Both spellings must work and must
// print the same string.
func TestVersionFlagAndSubcommandAgree(t *testing.T) {
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if code := Run(args, strings.NewReader(""), &out, io.Discard); code != 0 {
			t.Fatalf("%v: exit code %d", args, code)
		}
		return out.String()
	}

	flag := run("--version")
	sub := run("version")

	if want := Version + "\n"; flag != want {
		t.Errorf("--version printed %q, want %q", flag, want)
	}
	if flag != sub {
		t.Errorf("--version printed %q but `version` printed %q; they must agree", flag, sub)
	}
}

// An argument the binary does not know is refused rather than silently served.
func TestUnknownArgumentIsRefused(t *testing.T) {
	var stderr bytes.Buffer
	if code := Run([]string{"--bogus"}, strings.NewReader(""), io.Discard, &stderr); code != 2 {
		t.Fatalf("exit code %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "--bogus") {
		t.Errorf("stderr does not name the argument: %q", stderr.String())
	}
}

// serveOver runs Run with no arguments — the default serve — over pipes and
// opens it with nlink-jp/mcp's client, the way a dual-era MCP client does
// (server-migration §6). Closing the client must end Run with 0.
func serveOver(t *testing.T) *client.Client {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- Run(nil, inR, outW, io.Discard); _ = outW.Close() }()
	conn, err := client.NewLineConn(outR, inW, func() { _ = inW.Close() }, client.LineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cl, err := client.Open(ctx, conn, client.Options{Client: mcp.Implementation{Name: "test", Version: "0"}})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		_ = cl.Close()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("serve exit code %d", code)
			}
		case <-time.After(5 * time.Second):
			t.Error("serve did not end when stdin closed")
		}
		_ = outR.Close()
	})
	return cl
}

// TestServeListsTools drives the default serve path end-to-end over in-memory
// stdio: the server opens in the modern era with its identity and the
// instructions, and tools/list includes the registered tools.
func TestServeListsTools(t *testing.T) {
	cl := serveOver(t)
	if cl.Era() != mcp.EraModern || cl.Server().Name != "report-studio-mcp" {
		t.Errorf("era %v, server %+v", cl.Era(), cl.Server())
	}
	if cl.Instructions() != tools.Instructions {
		t.Errorf("the server does not carry tools.Instructions: %q", cl.Instructions())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	list, err := cl.ListTools(ctx)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	for _, tool := range []string{"get_usage", "render"} {
		if !slices.ContainsFunc(list.Tools, func(tl client.Tool) bool { return tl.Name == tool }) {
			t.Errorf("tools/list missing %s: %+v", tool, list.Tools)
		}
	}
}

// SIGINT and SIGTERM end the server through its ctx, even while stdin is
// open (server-migration §2), and both are the ones registered. Before the
// migration serve ran on context.Background() and no signal was handled.
func TestASignalEndsTheServer(t *testing.T) {
	orig := serve.NotifyContext
	t.Cleanup(func() { serve.NotifyContext = orig })
	var registered []os.Signal
	serve.NotifyContext = func(parent context.Context, sigs ...os.Signal) (context.Context, context.CancelFunc) {
		registered = sigs
		ctx, cancel := context.WithCancel(parent)
		go func() { time.Sleep(100 * time.Millisecond); cancel() }() // the signal arrives
		return ctx, cancel
	}
	inR, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	done := make(chan int, 1)
	go func() { done <- Run(nil, inR, io.Discard, io.Discard) }()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("serve exit code %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not end on the signal")
	}
	for _, want := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		if !slices.Contains(registered, want) {
			t.Errorf("%v is not among the signals that end the server: %v", want, registered)
		}
	}
}

// TestIsolatedStdoutCarriesOnlyTheStream runs this test binary again as a
// child that isolates stdout, prints to descriptor 1 the way native code
// would, then writes through the private descriptor: the parent's stdout must
// hold only what went through the private one.
func TestIsolatedStdoutCarriesOnlyTheStream(t *testing.T) {
	if os.Getenv("RSM_ISOLATION_CHILD") == "1" {
		f, err := guardStdout()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(3)
		}
		fmt.Println("noise from a native library")
		_, _ = os.Stdout.WriteString("more noise\n")
		_, _ = f.WriteString(`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n")
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestIsolatedStdoutCarriesOnlyTheStream$")
	cmd.Env = append(os.Environ(), "RSM_ISOLATION_CHILD=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("child: %v\n%s", err, stderr.String())
	}
	if got := stdout.String(); got != `{"jsonrpc":"2.0","id":1,"result":{}}`+"\n" {
		t.Errorf("stdout = %q", got)
	}
	if !strings.Contains(stderr.String(), "noise from a native library") || !strings.Contains(stderr.String(), "more noise") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestServingIsTheDefault(t *testing.T) {
	for args, want := range map[string]bool{"": true, "serve": true, "version": false, "--version": false, "serve x": false} {
		if got := serving(strings.Fields(args)); got != want {
			t.Errorf("serving(%q) = %v", args, got)
		}
	}
}
