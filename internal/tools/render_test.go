package tools

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/tooltest"
	"github.com/nlink-jp/mcptool/workdir"
	pgwd "github.com/nlink-jp/pathguard/workdir"

	"github.com/nlink-jp/report-studio-mcp/internal/pdf"
)

const manuscript = `---
title: 調査報告書
author: 調査班
classification: 社外秘
---

# 1. 概要

調査の結果、社内から社外への通信の一部が
既知の不審な宛先に向かっていた[^src]。詳しくは [報告書](https://example.com/r) を参照。

| 宛先 | 件数 |
|------|-----:|
| 社内 | 1,204 |
| 社外 | 731 |

` + "```chart" + `
{"type":"bar","x":{"categories":["社内","社外"]},"series":[{"values":[1204,731]}]}
` + "```" + `

![宛先の内訳](../img/a.png)

> [!WARNING]
> 不審な宛先は hxxp://bad[.]example のまま記す。

[^src]: 試験用の架空の観測値。
`

func workDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func put(t *testing.T, dir, rel string, body []byte) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func smallPNG(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for i := range img.Pix {
		img.Pix[i] = 180
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// testResolver is the production resolver with no places of its own.
func testResolver() workdir.Resolver {
	return workdir.New(pgwd.Options{RequiredHint: "Results come back as paths, and a path you cannot open is worth nothing."})
}

// call renders through a served render tool, so the arguments are read the
// way a client's are (mcptool; ADR-0002) and the result is what goes out.
func call(t *testing.T, args map[string]any, config ...string) (renderResult, error) {
	t.Helper()
	raw, _ := json.Marshal(args)
	r := renderer{resolver: testResolver(), configPaths: config}
	cl := tooltest.Open(t, func(t testing.TB) *mcptool.Server {
		ms, err := mcptool.New(mcptool.Info{Name: "report-studio-mcp", Version: "test"}, mcptool.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := mcptool.Add(ms, mcptool.Tool{Name: "render", Description: "render", InputSchema: json.RawMessage(renderSchema)}, r.render); err != nil {
			t.Fatal(err)
		}
		return ms
	})
	res := tooltest.Call(t, cl, "render", string(raw))
	if te, ok := tooltest.ToolError(res); ok {
		return renderResult{}, te
	}
	var b struct{ Text string }
	if err := json.Unmarshal(res.Content[0], &b); err != nil {
		t.Fatal(err)
	}
	var out renderResult
	if err := json.Unmarshal([]byte(b.Text), &out); err != nil {
		t.Fatalf("result %s: %v", b.Text, err)
	}
	return out, nil
}

// direct decodes args into renderArgs, for a test that calls render itself.
func direct(t *testing.T, args map[string]any) renderArgs {
	t.Helper()
	raw, _ := json.Marshal(args)
	var a renderArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func codeOf(err error) string {
	var te *mcptool.Error
	if errors.As(err, &te) {
		return te.Code
	}
	return "not a toolerr: " + err.Error()
}

func TestRenderWritesAReadablePDF(t *testing.T) {
	dir := workDir(t)
	put(t, dir, "report/report.md", []byte(manuscript))
	put(t, dir, "img/a.png", smallPNG(t))
	res, err := call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "report/report.md"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 2 || res.Outputs[0].Path != "ws/out/report/report.pdf" || res.Outputs[1].Path != "ws/out/report/report.docx" ||
		res.Outputs[0].AbsPath != filepath.Join(dir, "ws", "out", "report", "report.pdf") || res.WorkDir != dir {
		t.Fatalf("result %+v", res)
	}
	data, err := os.ReadFile(res.Outputs[0].AbsPath)
	if err != nil || len(data) != res.Outputs[0].Bytes {
		t.Fatalf("output %d bytes, %v", len(data), err)
	}
	text, pages, err := pdf.ExtractText(data)
	if err != nil || pages != res.Pages {
		t.Fatalf("pages %d vs %d, %v", pages, res.Pages, err)
	}
	flat := strings.Join(strings.Fields(text), "")
	for _, want := range []string{"調査報告書", "社外秘", "1.概要", "既知の不審な宛先に向かっていた", "1,204", "宛先の内訳",
		"Warning", "hxxp://bad[.]example", "試験用の架空の観測値。"} {
		if !strings.Contains(flat, want) {
			t.Errorf("PDF lacks %q", want)
		}
	}
	// A soft line break between Japanese characters is not a space.
	if !strings.Contains(flat, "通信の一部が既知の") {
		t.Errorf("soft break between Japanese lines left a gap")
	}
	if !bytes.Contains(data, []byte("example.com/r")) || bytes.Contains(data, []byte("bad[.]example)")) {
		t.Errorf("links wrong")
	}
	for _, leak := range []string{dir, "/Users/"} {
		if bytes.Contains(data, []byte(leak)) {
			t.Errorf("PDF contains %q", leak)
		}
	}
}

// A cancelled call writes no output (server-migration §5): before the
// module, a call was never cancelled; now notifications/cancelled reaches
// the handler's ctx, and the caller is no longer waiting for the file.
func TestACancelledRenderWritesNothing(t *testing.T) {
	dir := workDir(t)
	put(t, dir, "report/report.md", []byte(manuscript))
	put(t, dir, "img/a.png", smallPNG(t))
	raw := direct(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "report/report.md"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := renderer{resolver: testResolver()}
	if out, err := r.render(ctx, raw); !errors.Is(err, context.Canceled) {
		t.Fatalf("render = %v, %v; want the cancellation", out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ws", "out")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a cancelled render left output behind: %v", err)
	}
}

// A render cancelled part-way — after the PDF is made, while the .docx is —
// writes nothing either: not a new PDF beside an old .docx (server-migration
// §5 asks for a cancellation at every stage, not only the first).
func TestARenderCancelledPartWayWritesNothing(t *testing.T) {
	for _, stage := range []string{"pdf", "docx"} {
		t.Run("after "+stage, func(t *testing.T) {
			dir := workDir(t)
			put(t, dir, "report/report.md", []byte(manuscript))
			put(t, dir, "img/a.png", smallPNG(t))
			raw := direct(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "report/report.md"})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := renderer{resolver: testResolver(), afterFormat: func(f string) {
				if f == stage {
					cancel()
				}
			}}
			if out, err := r.render(ctx, raw); !errors.Is(err, context.Canceled) {
				t.Fatalf("render = %v, %v; want the cancellation", out, err)
			}
			if _, err := os.Stat(filepath.Join(dir, "ws", "out")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a render cancelled after %s left output behind: %v", stage, err)
			}
		})
	}
}

func TestRenderErrors(t *testing.T) {
	dir := workDir(t)
	put(t, dir, "r.md", []byte("# x\n"))
	put(t, dir, "chart.md", []byte("# x\n\n```chart\n{\"type\":\"pie\"}\n```\n"))
	put(t, dir, "img.md", []byte("![a](nope.png)\n"))
	base := func(kv ...any) map[string]any {
		m := map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "r.md"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	cases := map[string]struct {
		args map[string]any
		code string
	}{
		"no work_dir":     {map[string]any{"workspace_id": "ws", "source": "r.md"}, "work_dir_required"},
		"bad workspace":   {base("workspace_id", "../x"), "invalid_arguments"},
		"no source":       {map[string]any{"work_dir": dir, "workspace_id": "ws"}, "missing_argument"},
		"empty source":    {base("source", ""), "invalid_arguments"},
		"blank source":    {base("source", "  "), "invalid_arguments"},
		"null source":     {base("source", nil), "missing_argument"},
		"source case":     {map[string]any{"work_dir": dir, "workspace_id": "ws", "Source": "r.md"}, "invalid_arguments"},
		"missing source":  {base("source", "nope.md"), "file_not_found"},
		"source outside":  {base("source", "../etc/hosts"), "path_not_allowed"},
		"unknown format":  {base("formats", []string{"html"}), "invalid_arguments"},
		"unknown profile": {base("profile", "fancy"), "profile_unknown"},
		"unknown arg":     {base("colour", "red"), "invalid_arguments"},
		"bad chart":       {base("source", "chart.md"), "chart_invalid"},
		"missing image":   {base("source", "img.md"), "file_not_found"},
	}
	for name, c := range cases {
		if _, err := call(t, c.args); err == nil || codeOf(err) != c.code {
			t.Errorf("%s: err = %v, want %s", name, err, c.code)
		}
	}
	// A chart error without a position names the block's opening fence.
	_, err := call(t, base("source", "chart.md"))
	var te *mcptool.Error
	if !errors.As(err, &te) || fmt.Sprint(te.Details["line"]) != "3" {
		t.Errorf("chart error details %v, want line 3", te.Details)
	}
}

func TestRenderSurvivesInvalidUTF8AndCapsWarnings(t *testing.T) {
	dir := workDir(t)
	var b strings.Builder
	b.WriteString("# 見出し\xff\xfe\n\n")
	for i := 0; i < 80; i++ {
		b.WriteString("<span>raw</span>\n\n")
	}
	put(t, dir, "r.md", []byte(b.String()))
	res, err := call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "r.md", "max_warnings": 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 5 || res.WarningsTotal < 80 || res.WarningsOmitted != res.WarningsTotal-5 {
		t.Errorf("warnings %d shown, %d total, %d omitted", len(res.Warnings), res.WarningsTotal, res.WarningsOmitted)
	}
	if res.Warnings[0].Line == 0 || res.Warnings[0].Code != "raw_html" {
		t.Errorf("first warning %+v", res.Warnings[0])
	}
}

func TestOutputPathKeepsTheManuscriptsPlace(t *testing.T) {
	for src, want := range map[string]string{
		"report.md":        "ws/out/report.pdf",
		"a/report.md":      "ws/out/a/report.pdf",
		"a/./b/../r.v2.md": "ws/out/a/r.v2.pdf",
		"noext":            "ws/out/noext.pdf",
	} {
		if got := outputPath("ws", src, "pdf"); got != want {
			t.Errorf("outputPath(%q) = %q, want %q", src, got, want)
		}
	}
}

func TestTableLimits(t *testing.T) {
	dir := workDir(t)
	var b strings.Builder
	b.WriteString("|" + strings.Repeat(" h |", 51) + "\n|" + strings.Repeat("---|", 51) + "\n")
	put(t, dir, "wide.md", []byte(b.String()))
	_, err := call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "wide.md"})
	if codeOf(err) != "limit_exceeded" {
		t.Errorf("51 columns: %v", err)
	}
}

func pagesOf(t *testing.T, res renderResult) []string {
	t.Helper()
	data, err := os.ReadFile(res.Outputs[0].AbsPath)
	if err != nil {
		t.Fatal(err)
	}
	text, _, err := pdf.ExtractText(data)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(text, "\f")
}

func TestProfilesFromTheConfiguration(t *testing.T) {
	dir := workDir(t)
	logo := filepath.Join(workDir(t), "logo.png")
	if err := os.WriteFile(logo, smallPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(workDir(t), "config.toml")
	if err := os.WriteFile(cfg, []byte("[profiles.customer]\nextends = \"formal\"\ntoc_title = \"目次\"\nlogo = \""+logo+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "r.md", []byte("---\ntitle: 顧客向け\nprofile: customer\n---\n\n# 第一章\n\n本文。\n"))
	res, err := call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "r.md"}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	pages := pagesOf(t, res)
	if len(pages) != 3 || !strings.Contains(pages[0], "顧客向け") || !strings.Contains(pages[1], "目次") || !strings.Contains(pages[2], "本文") {
		t.Errorf("cover, contents, body expected: %q", pages)
	}
	// The front matter turns the cover and contents off again.
	put(t, dir, "s.md", []byte("---\nprofile: customer\ncover: false\ntoc: no\n---\n\n# 第一章\n\n本文。\n"))
	res, err = call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "s.md"}, cfg)
	if err != nil || len(pagesOf(t, res)) != 1 {
		t.Errorf("front matter override: %v", err)
	}
	put(t, dir, "u.md", []byte("---\ncover: maybe\n---\n\nx\n"))
	res, err = call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "u.md"}, cfg)
	if err != nil || res.WarningsTotal != 1 || res.Warnings[0].Code != "invalid_front_matter_value" {
		t.Errorf("bad cover value: %+v %v", res.Warnings, err)
	}
	// break_before from the front matter: a chapter on a page of its own, or
	// none; a bad value warns and keeps the profile's.
	chapters := "# 第一章\n\n本文。\n\n# 第二章\n\n本文。\n"
	for src, want := range map[string]int{
		"---\ncover: false\ntoc: false\nbreak_before: h1\n---\n\n" + chapters:   2,
		"---\ncover: false\ntoc: false\nbreak_before: none\n---\n\n" + chapters: 1,
	} {
		put(t, dir, "b.md", []byte(src))
		res, err = call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "b.md", "formats": []string{"pdf"}}, cfg)
		if err != nil || len(pagesOf(t, res)) != want {
			t.Errorf("%q: %d pages, want %d (%v)", src[:40], len(pagesOf(t, res)), want, err)
		}
	}
	put(t, dir, "v.md", []byte("---\nbreak_before: h4\n---\n\nx\n"))
	res, err = call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "v.md"}, cfg)
	if err != nil || res.WarningsTotal != 1 || res.Warnings[0].Code != "invalid_front_matter_value" {
		t.Errorf("bad break_before value: %+v %v", res.Warnings, err)
	}
	// Built-ins are always there; an unknown name lists what is.
	_, err = call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "r.md", "profile": "nope"}, cfg)
	var te *mcptool.Error
	if !errors.As(err, &te) || te.Code != "profile_unknown" || !strings.Contains(fmt.Sprint(te.Details["available"]), "customer") {
		t.Errorf("unknown profile: %v", err)
	}
}

func TestConfigAndLogoErrors(t *testing.T) {
	dir := workDir(t)
	put(t, dir, "r.md", []byte("# x\n"))
	bad := filepath.Join(workDir(t), "config.toml")
	_ = os.WriteFile(bad, []byte("[profiles.x]\ncolour = 1\n"), 0o644)
	if _, err := call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "r.md"}, bad); codeOf(err) != "config_invalid" {
		t.Errorf("broken config: %v", err)
	}
	noLogo := filepath.Join(workDir(t), "config.toml")
	_ = os.WriteFile(noLogo, []byte("[profiles.x]\nextends = \"formal\"\nlogo = \"/nonexistent/logo.png\"\n"), 0o644)
	if _, err := call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "r.md", "profile": "x"}, noLogo); codeOf(err) != "logo_invalid" {
		t.Errorf("missing logo: %v", err)
	}
	if !strings.Contains(usageWithConfig([]string{bad}), "cannot be used") {
		t.Error("get_usage does not report the broken configuration")
	}
	if !strings.Contains(usageWithConfig(nil), "standard, formal, compact") {
		t.Error("get_usage does not list the profiles")
	}
}

// The Word document carries the same text, and a single format can be asked for.
func TestRenderWritesAWordDocument(t *testing.T) {
	if _, err := exec.LookPath("textutil"); err != nil {
		t.Skip("textutil not available")
	}
	dir := workDir(t)
	put(t, dir, "report/report.md", []byte(manuscript))
	put(t, dir, "img/a.png", smallPNG(t))
	res, err := call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "report/report.md", "formats": []string{"docx"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 1 || res.Outputs[0].Format != "docx" {
		t.Fatalf("outputs %+v", res.Outputs)
	}
	out, err := exec.Command("textutil", "-convert", "txt", "-stdout", res.Outputs[0].AbsPath).Output()
	if err != nil {
		t.Fatal(err)
	}
	flat := strings.Join(strings.Fields(string(out)), "")
	for _, want := range []string{"調査報告書", "1.概要", "通信の一部が既知の不審な宛先に向かっていた", "1,204", "宛先の内訳", "hxxp://bad[.]example"} {
		if !strings.Contains(flat, want) {
			t.Errorf("docx lacks %q:\n%s", want, out)
		}
	}
	// Metadata hygiene is checked on the unpacked parts in internal/docx.
}

// A source PNG goes into the .docx as it is.
func TestDocxReusesTheSourcePNG(t *testing.T) {
	src := smallPNG(t)
	p, err := toDocx(pdf.Picture{PW: 40, PH: 20, DispW: 40, Pix: make([]byte, 40*20*4), Orig: src}, 400)
	if err != nil || !bytes.Equal(p.PNG, src) || p.WidthPt != 40 || p.HeightPt != 20 {
		t.Fatalf("%v %v", p.WidthPt, err)
	}
}

// Fifty small charts are not refused for the .docx (charging their rasters
// to the pixel budget did: independent re-review).
func TestManyChartsInWord(t *testing.T) {
	dir := workDir(t)
	var b strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "```chart\n{\"type\":\"bar\",\"x\":{\"categories\":[\"a\",\"b\"]},\"series\":[{\"values\":[%d,2]}]}\n```\n\n", i+1)
	}
	put(t, dir, "c.md", []byte(b.String()))
	if _, err := call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "c.md"}); err != nil {
		t.Fatal(err)
	}
}

// break_before and the number widths reach the .docx through the production
// wiring, not only the PDF: the chapter breaks, and a number column at least
// as wide as Core Text measures the number in the table font.
func TestDocxCarriesThePageBreakSettings(t *testing.T) {
	dir := workDir(t)
	put(t, dir, "r.md", []byte("---\nbreak_before: h1\n---\n\n# 一\n\n本文。\n\n# 二\n\n| 説明 | 金額 |\n|---|---:|\n| "+strings.Repeat("長い説明の文章", 30)+" | 1,234,567,890 |\n"))
	res, err := call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "r.md", "formats": []string{"docx"}})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(res.Outputs[0].AbsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var xml []byte
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, _ := f.Open()
			xml, _ = io.ReadAll(rc)
			rc.Close()
		}
	}
	if n := strings.Count(string(xml), "<w:pageBreakBefore/>"); n != 1 {
		t.Errorf("%d page breaks before, want 1 (before 二)", n)
	}
	m := regexp.MustCompile(`<w:gridCol w:w="(\d+)"/>`).FindAllStringSubmatch(string(xml), -1)
	if len(m) != 2 {
		t.Fatalf("grid %v", m)
	}
	var last int
	fmt.Sscan(m[1][1], &last)
	// Core Text: "1,234,567,890" in Hiragino Sans W3 at 9 pt is about 65.6 pt;
	// with 2 x 4.05 pt of margin that is at least 1475 twips.
	if last < 1475 {
		t.Errorf("number column %d twips is narrower than the number", last)
	}
}

// The refusals render makes before typesetting, answered whole: code,
// message and details, through the served tool (ADR-0002).
func TestRenderRefusalsAreAnsweredWhole(t *testing.T) {
	dir := workDir(t)
	put(t, dir, "r.md", []byte("# x\n"))
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"work_dir": dir, "source": "r.md"}, `{"code":"missing_argument","message":"missing required argument \"workspace_id\"","details":{"argument":"workspace_id"}}`},
		{map[string]any{"work_dir": dir, "workspace_id": "ws"}, `{"code":"missing_argument","message":"missing required argument \"source\"","details":{"argument":"source"}}`},
		{map[string]any{"workspace_id": "ws"}, `{"code":"missing_argument","message":"missing required argument \"source\"","details":{"argument":"source"}}`},
		{map[string]any{"work_dir": dir, "workspace_id": "../x", "source": "r.md"}, `{"code":"invalid_arguments","message":"workspace_id \"../x\" is not a name: use 1-64 letters, digits, '.', '_' or '-'","details":{"argument":"workspace_id"}}`},
		{map[string]any{"work_dir": dir, "workspace_id": "ws", "source": " "}, `{"code":"invalid_arguments","message":"source is required: the manuscript's path relative to work_dir","details":{"argument":"source"}}`},
		{map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "r.md", "formats": []string{"html"}}, `{"code":"invalid_arguments","message":"unknown format \"html\": use \"pdf\" or \"docx\"","details":{"argument":"formats"}}`},
		{map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "r.md", "max_warnings": -1}, `{"code":"invalid_arguments","message":"max_warnings must be 0 or more","details":{"argument":"max_warnings"}}`},
	} {
		_, err := call(t, c.args)
		var te *mcptool.Error
		if !errors.As(err, &te) {
			t.Errorf("%v: no tool error: %v", c.args, err)
			continue
		}
		got, _ := json.Marshal(te)
		if string(got) != c.want {
			t.Errorf("%v:\n got %s\nwant %s", c.args, got, c.want)
		}
	}
}

// An optional argument given as null means its default, as encoding/json did.
func TestNullOptionalArgumentsMeanTheDefault(t *testing.T) {
	dir := workDir(t)
	put(t, dir, "r.md", []byte("# x\n"))
	res, err := call(t, map[string]any{"work_dir": dir, "workspace_id": "ws", "source": "r.md",
		"formats": nil, "max_warnings": nil, "profile": nil})
	if err != nil || len(res.Outputs) != 2 {
		t.Errorf("null optionals: %+v, %v", res, err)
	}
}
