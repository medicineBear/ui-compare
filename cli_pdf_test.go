package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ui-compare/internal/comparison"
	"ui-compare/internal/pdfrender"
)

func pdfCLIFixture(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("internal", "pdfrender", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func solePDFRunDir(t *testing.T, out string) string {
	t.Helper()
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() || !strings.HasPrefix(entries[0].Name(), "UICompare-") {
		t.Fatalf("expected one UICompare task dir: %v %v", entries, err)
	}
	return filepath.Join(out, entries[0].Name())
}

func pdfRunResult(t *testing.T, dir string) comparison.Result {
	t.Helper()
	var r comparison.Result
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func assertCLIFailureRecord(t *testing.T, out string) string {
	t.Helper()
	dir := solePDFRunDir(t, out)
	r := pdfRunResult(t, dir)
	if r.Status != "failed" || r.ComparisonStatus != "failed" || r.Verdict != "unknown" || len(r.Regions) != 0 {
		t.Fatalf("failure manifest = %+v", r)
	}
	for _, name := range []string{"manifest.json", "progress.json", "report.html"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			t.Fatalf("missing failure record %s: %v", name, err)
		}
	}
	for _, side := range []string{"before", "after", "diff"} {
		entries, err := os.ReadDir(filepath.Join(dir, side))
		if err != nil || len(entries) != 0 {
			t.Fatalf("%s evidence not cleaned: %v %v", side, entries, err)
		}
	}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && (filepath.Ext(path) == ".png" || d.Name() == "snapshot.json") {
			t.Errorf("sensitive evidence left: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var p comparison.Progress
	data, err := os.ReadFile(filepath.Join(dir, "progress.json"))
	if err != nil || json.Unmarshal(data, &p) != nil || p.Stage != "failed" {
		t.Fatalf("progress = %+v err=%v", p, err)
	}
	return dir
}

func TestPDFCLI(t *testing.T) {
	before := pdfCLIFixture(t, "multipage.pdf")
	after := pdfCLIFixture(t, "multipage_changed.pdf")
	origBefore, err := os.ReadFile(before)
	if err != nil {
		t.Fatal(err)
	}
	origAfter, err := os.ReadFile(after)
	if err != nil {
		t.Fatal(err)
	}

	out := t.TempDir()
	var stdout bytes.Buffer
	code := runCLI(t.Context(), []string{"pdf", before, after, "--output", out}, &stdout)
	if code != 0 || !strings.Contains(stdout.String(), "complete changed") {
		t.Fatalf("code=%d out=%s", code, stdout.String())
	}
	dir := solePDFRunDir(t, out)
	r := pdfRunResult(t, dir)
	if r.Status != "complete" || r.ComparisonStatus != "complete" || r.Verdict != "changed" ||
		r.Threshold != 12 || len(r.Regions) != 2 || r.Regions[0].Key != "PDF 第 1 页" || r.Regions[1].Key != "PDF 第 2 页" {
		t.Fatalf("result = %+v", r)
	}
	for _, rel := range []string{
		"report.html", "manifest.json", "progress.json",
		"before/snapshot.json", "before/page-0001.png", "before/page-0002.png",
		"after/snapshot.json", "after/page-0001.png", "after/page-0002.png",
	} {
		if info, err := os.Lstat(filepath.Join(dir, rel)); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			t.Fatalf("missing product %s: %v", rel, err)
		}
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Lstat(filepath.Join(dir, "before", "page-0001.png")); err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("page PNG permissions = %v err=%v", info, err)
		}
	}
	var snapshot struct {
		Version  int    `json:"version"`
		Scenario string `json:"scenario"`
		Regions  map[string]struct {
			Size  []int `json:"size"`
			Tiles []struct {
				File string `json:"file"`
				X    int    `json:"x"`
				Y    int    `json:"y"`
			} `json:"tiles"`
		} `json:"regions"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "before", "snapshot.json"))
	if err != nil || json.Unmarshal(data, &snapshot) != nil {
		t.Fatal(err)
	}
	if snapshot.Version != 1 || !strings.Contains(snapshot.Scenario, "pdfium-wasm") ||
		!strings.Contains(snapshot.Scenario, "旧版 2 页 / 新版 2 页") {
		t.Fatalf("snapshot header = %+v", snapshot)
	}
	if region := snapshot.Regions["PDF 第 1 页"]; len(region.Size) != 2 || region.Size[0] != 200 || region.Size[1] != 160 {
		t.Fatalf("page 1 region = %+v", region)
	} else if len(region.Tiles) != 1 || region.Tiles[0].File != "page-0001.png" || region.Tiles[0].X != 0 || region.Tiles[0].Y != 0 {
		t.Fatalf("page 1 tile = %+v", region.Tiles)
	}
	var manifest struct {
		Environment struct {
			Kind            string `json:"kind"`
			DPI             int    `json:"dpi"`
			Renderer        string `json:"renderer"`
			RendererVersion string `json:"rendererVersion"`
			PDFiumVersion   string `json:"pdfiumVersion"`
			WASMSHA256      string `json:"wasmSha256"`
			WazeroVersion   string `json:"wazeroVersion"`
		} `json:"environment"`
	}
	data, err = os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil || json.Unmarshal(data, &manifest) != nil {
		t.Fatal(err)
	}
	env := manifest.Environment
	if env.Kind != "pdf" || env.DPI != 144 || env.Renderer != "pdfium-wasm" ||
		env.RendererVersion != "go-pdfium v1.21.6" || !strings.Contains(env.PDFiumVersion, "8111") ||
		len(env.WASMSHA256) != 64 || env.WazeroVersion != "v1.12.0" {
		t.Fatalf("environment = %+v", env)
	}
	f, err := os.Open(filepath.Join(dir, "before", "page-0001.png"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(f)
	f.Close()
	if err != nil || cfg.Width != 200 || cfg.Height != 160 {
		t.Fatalf("default 144 DPI PNG = %+v err=%v", cfg, err)
	}
	html, err := os.ReadFile(filepath.Join(dir, "report.html"))
	if err != nil || !strings.Contains(string(html), "PDF 第 1 页") || !strings.Contains(string(html), "PDF 双文件对比") {
		t.Fatal("report missing PDF region or scenario")
	}

	// Flags before positionals and custom threshold are accepted.
	out2 := t.TempDir()
	stdout.Reset()
	code = runCLI(t.Context(), []string{"pdf", "--dpi=72", "--threshold=255", "--output=" + out2, before, before}, &stdout)
	if code != 0 || !strings.Contains(stdout.String(), "complete no_change") {
		t.Fatalf("flags-first code=%d out=%s", code, stdout.String())
	}
	dir2 := solePDFRunDir(t, out2)
	r2 := pdfRunResult(t, dir2)
	if r2.Verdict != "no_change" || r2.Threshold != 255 || !strings.Contains(r2.Scenario, "72 DPI") {
		t.Fatalf("flags-first result = %+v", r2)
	}

	dstBefore, err := os.ReadFile(before)
	if err != nil {
		t.Fatal(err)
	}
	dstAfter, err := os.ReadFile(after)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(origBefore, dstBefore) || !bytes.Equal(origAfter, dstAfter) {
		t.Fatal("CLI modified input PDFs")
	}
}

func TestPDFCLIHelpAndUsage(t *testing.T) {
	var out bytes.Buffer
	if code := runCLI(t.Context(), []string{"pdf", "--help"}, &out); code != 0 {
		t.Fatalf("help code=%d", code)
	}
	for _, text := range []string{"UICompare pdf 旧版.pdf 新版.pdf", "--output", "--dpi 144", "--threshold 12"} {
		if !strings.Contains(out.String(), text) {
			t.Fatalf("help missing %q: %s", text, out.String())
		}
	}
	out.Reset()
	if code := runCLI(t.Context(), []string{"--help"}, &out); code != 0 || !strings.Contains(out.String(), "pdf 旧版.pdf 新版.pdf") || strings.Contains(out.String(), "pdf-render") {
		t.Fatalf("usage code=%d out=%s", code, out.String())
	}

	valid := pdfCLIFixture(t, "text_vector.pdf")
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"pdf-render removed", []string{"pdf-render", valid, "--output", "IGNORED"}},
		{"no args", []string{"pdf"}},
		{"one pdf", []string{"pdf", valid}},
		{"three pdfs", []string{"pdf", valid, valid, valid}},
		{"dpi zero", []string{"pdf", valid, valid, "--dpi", "0"}},
		{"dpi 601", []string{"pdf", valid, valid, "--dpi=601"}},
		{"dpi text", []string{"pdf", valid, valid, "--dpi", "abc"}},
		{"threshold -1", []string{"pdf", valid, valid, "--threshold", "-1"}},
		{"threshold 256", []string{"pdf", valid, valid, "--threshold=256"}},
		{"unknown flag", []string{"pdf", valid, valid, "--unknown"}},
		{"password unsupported", []string{"pdf", valid, valid, "--password", "secret-value"}},
		{"empty output", []string{"pdf", valid, valid, "--output", ""}},
		{"missing flag value", []string{"pdf", valid, valid, "--dpi"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			args := append([]string{}, tc.args...)
			replaced := false
			for i, a := range args {
				if a == "IGNORED" {
					args[i] = root
					replaced = true
				}
			}
			if !replaced && tc.name != "empty output" {
				args = append(args, "--output", root)
			}
			var buf bytes.Buffer
			code := runCLI(t.Context(), args, &buf)
			if code != 1 {
				t.Fatalf("code=%d out=%s", code, buf.String())
			}
			if strings.Contains(buf.String(), "secret-value") || strings.Contains(buf.String(), "secret") {
				t.Fatalf("output leaked password: %s", buf.String())
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Fatalf("invalid args created output: %v %v", entries, err)
			}
		})
	}
}

func TestPDFCLIPageMismatchAndCancel(t *testing.T) {
	short := pdfCLIFixture(t, "multipage.pdf")
	long := pdfCLIFixture(t, "multipage_extra.pdf")
	for _, tc := range []struct {
		name                 string
		before, after        string
		missingSide, present string
		singleText           string
	}{
		{"before missing page", short, long, "before", "after", "旧版缺少第 3 页"},
		{"after missing page", long, short, "after", "before", "新版缺少第 3 页"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := t.TempDir()
			var buf bytes.Buffer
			code := runCLI(t.Context(), []string{"pdf", tc.before, tc.after, "--output", out, "--dpi", "72"}, &buf)
			if code != 2 || !strings.Contains(buf.String(), "partial unknown") {
				t.Fatalf("code=%d out=%s", code, buf.String())
			}
			dir := solePDFRunDir(t, out)
			r := pdfRunResult(t, dir)
			if r.Status != "partial" || r.ComparisonStatus != "review" || r.Verdict != "unknown" || len(r.Regions) != 3 {
				t.Fatalf("result = %+v", r)
			}
			html, err := os.ReadFile(filepath.Join(dir, "report.html"))
			if err != nil || !strings.Contains(string(html), "missing page") || !strings.Contains(string(html), tc.singleText) {
				t.Fatalf("report missing page evidence: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, tc.present, "page-0003.png")); err != nil {
				t.Fatal("missing present-side page PNG")
			}
			if _, err := os.Stat(filepath.Join(dir, tc.missingSide, "page-0003.png")); !os.IsNotExist(err) {
				t.Fatalf("missing side produced page-0003.png: %v", err)
			}
			var manifest struct {
				Environment struct {
					BeforePages  int `json:"beforePages"`
					AfterPages   int `json:"afterPages"`
					MissingPages []struct {
						Page        int    `json:"page"`
						MissingSide string `json:"missingSide"`
					} `json:"missingPages"`
				} `json:"environment"`
			}
			data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
			if err != nil || json.Unmarshal(data, &manifest) != nil {
				t.Fatal(err)
			}
			if len(manifest.Environment.MissingPages) != 1 || manifest.Environment.MissingPages[0].Page != 3 ||
				manifest.Environment.MissingPages[0].MissingSide != tc.missingSide {
				t.Fatalf("missing metadata = %+v", manifest.Environment)
			}
		})
	}

	// Pre-cancelled CLI context exits 130 and still records the cancellation.
	out := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var buf bytes.Buffer
	code := runCLI(ctx, []string{"pdf", short, long, "--output", out}, &buf)
	if code != 130 || !strings.Contains(buf.String(), "cancelled unknown") || !strings.Contains(buf.String(), "操作者取消") {
		t.Fatalf("cancel code=%d out=%s", code, buf.String())
	}
	dir := solePDFRunDir(t, out)
	r := pdfRunResult(t, dir)
	if r.Status != "cancelled" || r.Verdict != "unknown" {
		t.Fatalf("cancelled manifest = %+v", r)
	}
	for _, side := range []string{"before", "after", "diff"} {
		entries, err := os.ReadDir(filepath.Join(dir, side))
		if err != nil || len(entries) != 0 {
			t.Fatalf("cancel left %s evidence: %v %v", side, entries, err)
		}
	}
}

func TestPDFCLIJapaneseFontRegression(t *testing.T) {
	before := pdfCLIFixture(t, "japanese_embedded.pdf")
	after := pdfCLIFixture(t, "japanese_embedded_changed.pdf")
	out := t.TempDir()
	var buf bytes.Buffer
	code := runCLI(t.Context(), []string{"pdf", before, after, "--output", out, "--dpi", "72"}, &buf)
	if code != 0 || !strings.Contains(buf.String(), "complete changed") {
		t.Fatalf("embedded Japanese code=%d out=%s", code, buf.String())
	}
	dir := solePDFRunDir(t, out)
	r := pdfRunResult(t, dir)
	if r.Status != "complete" || r.Verdict != "changed" || len(r.Regions) != 1 ||
		r.Regions[0].Changed == nil || *r.Regions[0].Changed != 168 ||
		!strings.Contains(readFileString(t, filepath.Join(dir, "report.html")), "PDF 第 1 页") {
		t.Fatalf("embedded Japanese result = %+v", r)
	}

	// Non-embedded Japanese renders blank under WASM but remains a valid,
	// deterministic comparison rather than a rendering failure.
	nonEmbedded := pdfCLIFixture(t, "japanese_nonembedded.pdf")
	out2 := t.TempDir()
	buf.Reset()
	code = runCLI(t.Context(), []string{"pdf", nonEmbedded, nonEmbedded, "--output", out2, "--dpi", "72"}, &buf)
	if code != 0 || !strings.Contains(buf.String(), "complete no_change") {
		t.Fatalf("non-embedded Japanese code=%d out=%s", code, buf.String())
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPDFCLIFailuresAndNoOverwrite(t *testing.T) {
	good := pdfCLIFixture(t, "text_vector.pdf")
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.pdf")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	corrupt := filepath.Join(dir, "corrupt.pdf")
	if err := os.WriteFile(corrupt, []byte("%PDF-1.7 broken"), 0600); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(dir, "big.pdf")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(pdfrender.MaxPDFBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	encrypted := pdfCLIFixture(t, "encrypted.pdf")
	oversize := pdfCLIFixture(t, "oversize.pdf")
	for _, tc := range []struct {
		name          string
		before, after string
		wantMessage   string
	}{
		{"missing pdf", filepath.Join(dir, "missing.pdf"), good, "PDF 缺失"},
		{"empty pdf", empty, good, "PDF 缺失"},
		{"oversize pdf bytes", big, good, "PDF 缺失"},
		{"corrupt pdf", good, corrupt, "无法打开 PDF"},
		{"encrypted pdf", encrypted, good, "已加密"},
		{"oversize page", good, oversize, "像素上限"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := t.TempDir()
			var buf bytes.Buffer
			code := runCLI(t.Context(), []string{"pdf", tc.before, tc.after, "--output", out}, &buf)
			if code != 1 || !strings.Contains(buf.String(), "failed unknown") {
				t.Fatalf("code=%d out=%s", code, buf.String())
			}
			runDir := assertCLIFailureRecord(t, out)
			r := pdfRunResult(t, runDir)
			if !strings.Contains(strings.Join(r.Errors, " "), tc.wantMessage) {
				t.Fatalf("errors=%v want %q", r.Errors, tc.wantMessage)
			}
			if strings.Contains(buf.String(), "secret") || strings.Contains(buf.String(), "password") {
				t.Fatalf("output leaked sensitive details: %s", buf.String())
			}
		})
	}

	// Repeated runs to the same output parent create fresh directories and do
	// not overwrite earlier evidence or accept a password flag.
	out := t.TempDir()
	var buf bytes.Buffer
	code := runCLI(t.Context(), []string{"pdf", good, good, "--output", out, "--dpi", "72"}, &buf)
	if code != 0 {
		t.Fatalf("first run code=%d out=%s", code, buf.String())
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 1 {
		t.Fatal("first run dirs", entries, err)
	}
	first := filepath.Join(out, entries[0].Name())
	evidence, err := os.ReadFile(filepath.Join(first, "before", "page-0001.png"))
	if err != nil {
		t.Fatal(err)
	}
	sumBefore := sha256.Sum256(evidence)
	reportBefore, err := os.ReadFile(filepath.Join(first, "report.html"))
	if err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	code = runCLI(t.Context(), []string{"pdf", good, good, "--output", out, "--dpi", "72"}, &buf)
	if code != 0 {
		t.Fatalf("second run code=%d out=%s", code, buf.String())
	}
	entries, err = os.ReadDir(out)
	if err != nil || len(entries) != 2 {
		t.Fatalf("second run dirs = %v %v", entries, err)
	}
	after, err := os.ReadFile(filepath.Join(first, "before", "page-0001.png"))
	if err != nil || sha256.Sum256(after) != sumBefore {
		t.Fatal("existing evidence overwritten")
	}
	reportAfter, err := os.ReadFile(filepath.Join(first, "report.html"))
	if err != nil || !bytes.Equal(reportBefore, reportAfter) {
		t.Fatal("existing report overwritten")
	}
}
