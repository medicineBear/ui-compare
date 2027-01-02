package main

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCLIPDF(t *testing.T, path string) {
	t.Helper()
	content := "BT /F1 24 Tf 10 40 Td (Hello) Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>"),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objects))
	for i, body := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPDFRenderCLI(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "in.pdf")
	writeCLIPDF(t, pdfPath)
	outDir := filepath.Join(dir, "pages")
	var out bytes.Buffer
	if code := runCLI(t.Context(), []string{"pdf-render", pdfPath, "--output", outDir, "--dpi", "72"}, &out); code != 0 {
		t.Fatalf("code=%d out=%s", code, out.String())
	}
	if !strings.Contains(out.String(), "rendered 1 page(s)") {
		t.Fatalf("out=%s", out.String())
	}
	f, err := os.Open(filepath.Join(outDir, "page-0001.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil || cfg.Width != 200 || cfg.Height != 100 {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}

	// Flags before the input path also work.
	outDir2 := filepath.Join(dir, "pages2")
	out.Reset()
	if code := runCLI(t.Context(), []string{"pdf-render", "--dpi=72", "--output=" + outDir2, pdfPath}, &out); code != 0 {
		t.Fatalf("code=%d out=%s", code, out.String())
	}
	if _, err := os.Stat(filepath.Join(outDir2, "page-0001.png")); err != nil {
		t.Fatal(err)
	}
}

func TestPDFRenderCLIHelpAndErrors(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "in.pdf")
	writeCLIPDF(t, pdfPath)

	var out bytes.Buffer
	if code := runCLI(t.Context(), []string{"pdf-render", "--help"}, &out); code != 0 || !strings.Contains(out.String(), "pdf-render") {
		t.Fatalf("help code=%d out=%s", code, out.String())
	}
	for _, args := range [][]string{
		{"pdf-render"},
		{"pdf-render", pdfPath, "extra.pdf"},
		{"pdf-render", pdfPath, "--dpi", "601"},
		{"pdf-render", pdfPath, "--unknown"},
		{"pdf-render", filepath.Join(dir, "missing.pdf")},
	} {
		out.Reset()
		if code := runCLI(t.Context(), args, &out); code != 1 {
			t.Fatalf("args=%v code=%d out=%s", args, code, out.String())
		}
	}
	// An existing page PNG must not be overwritten.
	outDir := filepath.Join(dir, "pages")
	if code := runCLI(t.Context(), []string{"pdf-render", pdfPath, "--output", outDir}, io.Discard); code != 0 {
		t.Fatalf("first render code=%d", code)
	}
	before, err := os.ReadFile(filepath.Join(outDir, "page-0001.png"))
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runCLI(t.Context(), []string{"pdf-render", pdfPath, "--output", outDir}, &out); code != 1 {
		t.Fatalf("overwrite code=%d out=%s", code, out.String())
	}
	after, err := os.ReadFile(filepath.Join(outDir, "page-0001.png"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("existing page PNG changed: %v", err)
	}
	// Cancelled context maps to exit code 130.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out.Reset()
	if code := runCLI(ctx, []string{"pdf-render", pdfPath, "--output", filepath.Join(dir, "cancelled")}, &out); code != 130 {
		t.Fatalf("cancel code=%d out=%s", code, out.String())
	}
}
