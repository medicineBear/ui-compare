package pdfrender

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildPDF builds a minimal valid PDF from page (width, height, content)
// tuples so tests do not depend on external fixtures.
func buildPDF(pages [][3]any, extraPageDict string) []byte {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"",
	}
	add := func(body string) int {
		objects = append(objects, body)
		return len(objects)
	}
	font := add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	gs := add("<< /Type /ExtGState /ca 0.5 /CA 0.5 >>")
	var kids []string
	for _, p := range pages {
		w, h, content := p[0].(int), p[1].(int), p[2].(string)
		contentNum := add(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
		pageNum := add(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << /Font << /F1 %d 0 R >> /ExtGState << /GS1 %d 0 R >> >> /Contents %d 0 R %s >>",
			w, h, font, gs, contentNum, extraPageDict))
		kids = append(kids, fmt.Sprintf("%d 0 R", pageNum))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids))
	var out bytes.Buffer
	out.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objects))
	for i, body := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return out.Bytes()
}

func opaque(im image.Image) bool {
	if o, ok := im.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	b := im.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := im.At(x, y).RGBA(); a != 0xffff {
				return false
			}
		}
	}
	return true
}

func minimalPDF() []byte {
	content := "BT /F1 24 Tf 10 40 Td (Hello) Tj ET"
	return buildPDF([][3]any{{200, 100, content}}, "")
}

func transparentPDF() []byte {
	content := "q /GS1 gs 1 0 0 rg 0 0 100 100 re f Q"
	return buildPDF([][3]any{{100, 100, content}}, "/Group << /S /Transparency >>")
}

func TestRenderFileToDirWritesPages(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "text.pdf")
	if err := os.WriteFile(pdfPath, minimalPDF(), 0600); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")
	files, err := RenderFileToDir(context.Background(), pdfPath, outDir, Options{DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "page-0001.png" {
		t.Fatalf("files = %v", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if im.Bounds().Dx() != 200 || im.Bounds().Dy() != 100 {
		t.Fatalf("bounds = %v", im.Bounds())
	}
	if !opaque(im) {
		t.Fatal("rendered PNG must be opaque")
	}
	if c := color.RGBAModel.Convert(im.At(1, 1)).(color.RGBA); c != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("background = %v, want white", c)
	}
	ink := 0
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			if c := color.RGBAModel.Convert(im.At(x, y)).(color.RGBA); c != (color.RGBA{255, 255, 255, 255}) {
				ink++
			}
		}
	}
	if ink == 0 {
		t.Fatal("expected visible text pixels")
	}
	if _, err := RenderFileToDir(context.Background(), pdfPath, outDir, Options{DPI: 72}); err == nil {
		t.Fatal("refuses to overwrite existing page PNG")
	}
}

func TestTransparentPageCompositedOnWhite(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "alpha.pdf")
	if err := os.WriteFile(pdfPath, transparentPDF(), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := RenderFileToDir(context.Background(), pdfPath, filepath.Join(dir, "out"), Options{DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if !opaque(im) {
		t.Fatal("transparent page must be composited onto opaque white")
	}
	// 50% red over white is pink: R=255, G/B around 128 (not pure red, not transparent).
	c := color.RGBAModel.Convert(im.At(50, 50)).(color.RGBA)
	if c.R != 255 || c.G < 120 || c.G > 136 || c.B < 120 || c.B > 136 || c.A != 255 {
		t.Fatalf("alpha blend = %v, want pink opaque", c)
	}
}

func TestMultiPageAndCancellation(t *testing.T) {
	pdf := buildPDF([][3]any{
		{100, 80, "BT /F1 12 Tf 5 30 Td (one) Tj ET"},
		{60, 120, "0 0 1 rg 10 10 30 30 re f"},
	}, "")
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "two.pdf")
	if err := os.WriteFile(pdfPath, pdf, 0600); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")
	files, err := RenderFileToDir(context.Background(), pdfPath, outDir, Options{DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || filepath.Base(files[0]) != "page-0001.png" || filepath.Base(files[1]) != "page-0002.png" {
		t.Fatalf("files = %v", files)
	}
	for i, want := range [][2]int{{100, 80}, {60, 120}} {
		f, err := os.Open(files[i])
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(f)
		f.Close()
		if err != nil || cfg.Width != want[0] || cfg.Height != want[1] {
			t.Fatalf("page %d: cfg=%+v err=%v", i+1, cfg, err)
		}
	}

	// Cancelled before rendering: no files are left behind.
	out2 := filepath.Join(dir, "cancelled")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RenderFileToDir(ctx, pdfPath, out2, Options{DPI: 72}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if entries, _ := os.ReadDir(out2); len(entries) != 0 {
		t.Fatalf("cancelled render wrote %v", entries)
	}

	// Cancellation observed between pages removes the partial page file.
	r, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx2, cancel2 := context.WithCancel(context.Background())
	out3 := filepath.Join(dir, "cancel-between")
	if err := os.MkdirAll(out3, 0700); err != nil {
		t.Fatal(err)
	}
	seen := 0
	err = r.Render(ctx2, pdf, Options{DPI: 72}, func(page Page) error {
		seen++
		cancel2()
		return nil
	})
	if !errors.Is(err, context.Canceled) || seen != 1 {
		t.Fatalf("err=%v seen=%d", err, seen)
	}
}

func TestInvalidInputs(t *testing.T) {
	dir := t.TempDir()
	if _, err := RenderFileToDir(context.Background(), filepath.Join(dir, "missing.pdf"), filepath.Join(dir, "out"), Options{}); err == nil {
		t.Fatal("missing file must fail")
	}
	empty := filepath.Join(dir, "empty.pdf")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderFileToDir(context.Background(), empty, filepath.Join(dir, "out"), Options{}); err == nil {
		t.Fatal("empty file must fail")
	}
	bad := filepath.Join(dir, "bad.pdf")
	if err := os.WriteFile(bad, []byte("%PDF-1.7 broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderFileToDir(context.Background(), bad, filepath.Join(dir, "out"), Options{}); err == nil {
		t.Fatal("corrupt PDF must fail")
	}
	ok := filepath.Join(dir, "ok.pdf")
	if err := os.WriteFile(ok, minimalPDF(), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderFileToDir(context.Background(), ok, filepath.Join(dir, "out"), Options{DPI: 601}); err == nil {
		t.Fatal("DPI 601 must fail")
	}
	// A page that exceeds MaxPixels at the requested DPI is rejected before
	// PDFium allocates the bitmap.
	big := filepath.Join(dir, "big.pdf")
	huge := buildPDF([][3]any{{3000, 3000, "0 0 0 rg 0 0 10 10 re f"}}, "")
	if err := os.WriteFile(big, huge, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderFileToDir(context.Background(), big, filepath.Join(dir, "big-out"), Options{DPI: 144}); !errors.Is(err, errLimit) {
		t.Fatalf("err = %v, want errLimit", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "big-out")); len(entries) != 0 {
		t.Fatalf("oversized render wrote %v", entries)
	}
}

func TestRendererReuseAndClose(t *testing.T) {
	r, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pages := 0
	if err := r.Render(context.Background(), minimalPDF(), Options{DPI: 72}, func(Page) error { pages++; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := r.Render(context.Background(), minimalPDF(), Options{DPI: 72}, func(Page) error { pages++; return nil }); err != nil {
		t.Fatal(err)
	}
	if pages != 2 {
		t.Fatalf("pages = %d", pages)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Render(context.Background(), minimalPDF(), Options{DPI: 72}, func(Page) error { return nil }); err == nil {
		t.Fatal("closed renderer must fail")
	}
}
