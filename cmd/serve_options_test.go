package cmd

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/workdir"
	pgwd "github.com/nlink-jp/pathguard/workdir"

	"github.com/nlink-jp/report-studio-mcp/internal/config"
)

// One render at a time, and calls sent side by side wait rather than being
// refused: mcptool's defaults (one worker, a queue of 256), the values this
// server always ran with (ADR-0001). root.go may set no Workers or
// QueueDepth of its own, in the literal or by a later assignment.
func TestNewServerKeepsTheOneCallAtATimeDefaults(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "root.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok {
			for _, l := range as.Lhs {
				if sel, ok := l.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Workers" || sel.Sel.Name == "QueueDepth") {
					t.Errorf("root.go assigns .%s; the server assumes mcptool's defaults", sel.Sel.Name)
				}
			}
		}
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		sel, ok := lit.Type.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Options" {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "mcptool" {
			return true
		}
		found = true
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if k, ok := kv.Key.(*ast.Ident); ok && (k.Name == "Workers" || k.Name == "QueueDepth") {
					t.Errorf("newServer sets mcptool.Options.%s; the server assumes mcptool's defaults", k.Name)
				}
			}
		}
		return true
	})
	if !found {
		t.Fatal("no mcptool.Options literal in root.go; the test is watching nothing")
	}
}

type brokenStdin struct{}

func (brokenStdin) Read([]byte) (int, error) { return 0, errors.New("broken stdin") }

// The stderr logger is the one mcptool writes to: a protocol warning lands
// there, never on stdout.
func TestTheServerLogsToStderr(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	_ = Run(nil, brokenStdin{}, &stdout, &stderr)
	if !strings.Contains(stderr.String(), "reading stdin failed") {
		t.Errorf("stderr = %q, want the protocol layer's warning", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout carries %q; MCP owns stdout", stdout.String())
	}
}

// The server's resolver refuses its own configuration directory as a work
// directory — under the home directory, and under XDG_CONFIG_HOME even when
// there is no home directory.
func TestTheServerRefusesItsOwnConfigDirectory(t *testing.T) {
	for _, home := range []string{t.TempDir(), ""} {
		xdg := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", xdg)
		own := filepath.Join(xdg, "report-studio-mcp")
		if err := os.MkdirAll(own, 0o700); err != nil {
			t.Fatal(err)
		}
		r := workdir.New(pgwd.Options{Protected: ownPlaces(), RequiredHint: workDirRequiredHint})
		_, err := r.Validate(own)
		var te *mcptool.Error
		if !errors.As(err, &te) || te.Code != "work_dir_denied" {
			t.Errorf("HOME=%q: the config directory as work_dir: %v", home, err)
		}
	}
}

// What is protected is what is read: every directory config.Paths reads a
// config.toml from is one of ownPlaces, whatever HOME and XDG_CONFIG_HOME are.
func TestOwnPlacesAreTheConfigDirectories(t *testing.T) {
	for _, env := range [][2]string{{t.TempDir(), ""}, {"", t.TempDir()}, {"relative/home", t.TempDir()}, {t.TempDir(), "relative/xdg"}} {
		t.Setenv("HOME", env[0])
		t.Setenv("XDG_CONFIG_HOME", env[1])
		places := map[string]bool{}
		for _, p := range ownPlaces() {
			places[p.Path] = true
		}
		paths := config.Paths()
		for _, p := range paths {
			if !places[filepath.Dir(p)] {
				t.Errorf("HOME=%q XDG=%q: config.toml is read from %s, which is not protected", env[0], env[1], filepath.Dir(p))
			}
			if !filepath.IsAbs(p) {
				t.Errorf("HOME=%q XDG=%q: config.toml read from the relative %s", env[0], env[1], p)
			}
		}
		if len(places) != len(paths) {
			t.Errorf("HOME=%q XDG=%q: %d places for %d config paths", env[0], env[1], len(places), len(paths))
		}
	}
}
