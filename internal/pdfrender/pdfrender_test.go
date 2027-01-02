package pdfrender

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func newRenderer(t *testing.T) *Renderer {
	t.Helper()
	r, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func opaque(im image.Image) bool {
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

func inkPixels(im image.Image) int {
	n := 0
	b := im.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if im.At(x, y) != (color.RGBA{255, 255, 255, 255}) {
				n++
			}
		}
	}
	return n
}

func pixelHash(im *image.RGBA) string {
	sum := sha256.Sum256(im.Pix)
	return hex.EncodeToString(sum[:])
}

func pixelDiff(a, b *image.RGBA) (int, image.Rectangle) {
	var bounds image.Rectangle
	count := 0
	for y := a.Rect.Min.Y; y < a.Rect.Max.Y; y++ {
		for x := a.Rect.Min.X; x < a.Rect.Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				count++
				bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return count, bounds
}

func renderOne(t *testing.T, r *Renderer, data []byte, o Options) Page {
	t.Helper()
	var got []Page
	if err := r.Render(context.Background(), data, o, func(p Page) error {
		got = append(got, p)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("pages = %d, want 1", len(got))
	}
	return got[0]
}

func TestRendererMetadata(t *testing.T) {
	m := Info()
	if m.Renderer != "pdfium-wasm" || m.GoPDFium != "v1.21.6" || m.Wazero != "v1.12.0" ||
		!strings.Contains(m.PDFium, "8111") || len(m.WASMSHA256) != 64 {
		t.Fatalf("unexpected metadata: %+v", m)
	}
	if strings.ToLower(m.WASMSHA256) != m.WASMSHA256 {
		t.Fatal("wasm hash must be lowercase hex")
	}
}

func TestRenderTextVectorAndTransparent(t *testing.T) {
	r := newRenderer(t)

	text := renderOne(t, r, fixture(t, "text_vector.pdf"), Options{DPI: 72})
	if text.Width != 200 || text.Height != 100 || text.WidthPt != 200 || text.HeightPt != 100 || text.Rotation != 0 {
		t.Fatalf("text page = %+v", text)
	}
	if !opaque(text.Image) || text.Image.RGBAAt(0, 0) != (color.RGBA{255, 255, 255, 255}) {
		t.Fatal("text page must be opaque white")
	}
	if inkPixels(text.Image) == 0 {
		t.Fatal("expected visible text and vector pixels")
	}
	// Blue vector rectangle is in PDF coordinates x=130..180, y=20..50, which
	// maps to top-left image rows y=50..80 on a 100 pt page.
	if c := text.Image.RGBAAt(150, 65); c != (color.RGBA{0, 0, 255, 255}) {
		t.Fatalf("blue rectangle = %v", c)
	}

	alpha := renderOne(t, r, fixture(t, "transparent.pdf"), Options{DPI: 72})
	if alpha.Width != 120 || alpha.Height != 120 {
		t.Fatalf("transparent page = %dx%d", alpha.Width, alpha.Height)
	}
	if !opaque(alpha.Image) {
		t.Fatal("transparent page must be composited onto opaque white")
	}
	// 50% red over white is pink, not pure red and not transparent.
	if c := alpha.Image.RGBAAt(60, 60); c.R != 255 || c.G < 120 || c.G > 136 || c.B < 120 || c.B > 136 || c.A != 255 {
		t.Fatalf("alpha blend = %v, want pink opaque", c)
	}
}

func TestRenderImageSMask(t *testing.T) {
	r := newRenderer(t)
	p := renderOne(t, r, fixture(t, "image_smask.pdf"), Options{DPI: 72})
	if p.Width != 120 || p.Height != 120 || !opaque(p.Image) {
		t.Fatalf("page = %dx%d opaque=%v", p.Width, p.Height, opaque(p.Image))
	}
	// The 2x2 image is drawn over x=20..100, y=20..100 (PDF bottom-left
	// coordinates, so top-left image rows are y=20..60). The top-right pixel
	// has SMask alpha 0 and must show the white background.
	checks := []struct {
		x, y int
		want color.RGBA
		why  string
	}{
		{30, 30, color.RGBA{255, 0, 0, 255}, "top-left red image pixel"},
		{60, 30, color.RGBA{255, 255, 255, 255}, "SMask transparent top-right pixel"},
		{30, 60, color.RGBA{0, 0, 255, 255}, "bottom-left blue image pixel"},
		{60, 60, color.RGBA{255, 0, 0, 255}, "bottom-right opaque red pixel"},
	}
	for _, c := range checks {
		if got := p.Image.RGBAAt(c.x, c.y); got != c.want {
			t.Errorf("%s at (%d,%d) = %v, want %v", c.why, c.x, c.y, got, c.want)
		}
	}
	// 50% green rectangle over white near the top edge.
	if c := p.Image.RGBAAt(20, 15); c.R < 120 || c.R > 136 || c.G != 255 || c.B < 120 || c.B > 136 || c.A != 255 {
		t.Fatalf("transparent green overlay = %v", c)
	}
}

func TestRenderRotationAndMultiPage(t *testing.T) {
	r := newRenderer(t)
	rot := renderOne(t, r, fixture(t, "rotated.pdf"), Options{DPI: 72})
	if rot.Width != 100 || rot.Height != 200 || rot.WidthPt != 100 || rot.HeightPt != 200 || rot.Rotation != 90 {
		t.Fatalf("rotated page = %+v", rot)
	}
	if !opaque(rot.Image) || inkPixels(rot.Image) == 0 {
		t.Fatal("rotated page lost content or opacity")
	}

	rot144 := renderOne(t, r, fixture(t, "rotated.pdf"), Options{DPI: 144})
	if rot144.Width != 200 || rot144.Height != 400 || rot144.Rotation != 90 {
		t.Fatalf("rotated page at 144 DPI = %+v", rot144)
	}

	var pages []Page
	if err := r.Render(context.Background(), fixture(t, "multipage_extra.pdf"), Options{DPI: 72}, func(p Page) error {
		pages = append(pages, p)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := [][2]int{{100, 80}, {60, 120}, {120, 120}}
	if len(pages) != len(want) {
		t.Fatalf("pages = %d, want %d", len(pages), len(want))
	}
	for i, p := range pages {
		if p.Number != i+1 || p.Width != want[i][0] || p.Height != want[i][1] || p.Rotation != 0 {
			t.Fatalf("page %d = %+v, want %v", i+1, p, want[i])
		}
		if !opaque(p.Image) {
			t.Fatalf("page %d is not opaque", i+1)
		}
	}
}

func TestNonEmbeddedCJKLacksGlyphs(t *testing.T) {
	r := newRenderer(t)
	p := renderOne(t, r, fixture(t, "cjk_nonembedded.pdf"), Options{DPI: 72})
	if p.Width != 200 || p.Height != 100 || !opaque(p.Image) {
		t.Fatalf("page = %+v", p)
	}
	// The WASM sandbox has no host fonts. Non-embedded CJK glyphs are missing
	// and leave a blank page; keep this regression so the documented limitation
	// is updated if the bundled PDFium fonts change.
	if ink := inkPixels(p.Image); ink != 0 {
		t.Fatalf("non-embedded CJK unexpectedly rendered %d non-white pixels", ink)
	}
}

func TestJapaneseFontRendering(t *testing.T) {
	r := newRenderer(t)
	const (
		embeddedHash        = "15de2ef6b9168b3a07c6ab3070bbab3ef1665df720a5a5825b9978856b23a858"
		embeddedChangedHash = "89e8a7fc482821fe3572040f03d49ec05d741f0398a5d6753e2ae4e78e54d35d"
	)
	embedded := renderOne(t, r, fixture(t, "japanese_embedded.pdf"), Options{DPI: 72})
	if embedded.Width != 300 || embedded.Height != 100 || !opaque(embedded.Image) {
		t.Fatalf("embedded Japanese page = %dx%d opaque=%v", embedded.Width, embedded.Height, opaque(embedded.Image))
	}
	if ink := inkPixels(embedded.Image); ink != 1292 {
		t.Fatalf("embedded Japanese ink = %d, want 1292", ink)
	}
	if got := pixelHash(embedded.Image); got != embeddedHash {
		t.Fatalf("embedded Japanese pixel hash = %s, want %s", got, embeddedHash)
	}
	// Rendering the same document again is deterministic.
	again := renderOne(t, r, fixture(t, "japanese_embedded.pdf"), Options{DPI: 72})
	if pixelHash(again.Image) != embeddedHash {
		t.Fatal("embedded Japanese render is not deterministic")
	}

	changed := renderOne(t, r, fixture(t, "japanese_embedded_changed.pdf"), Options{DPI: 72})
	if got := pixelHash(changed.Image); got != embeddedChangedHash {
		t.Fatalf("changed Japanese pixel hash = %s, want %s", got, embeddedChangedHash)
	}
	count, bounds := pixelDiff(embedded.Image, changed.Image)
	if count != 194 || bounds != image.Rect(46, 40, 70, 51) {
		t.Fatalf("embedded Japanese changed = %d at %v, want 194 at (46,40)-(70,51)", count, bounds)
	}

	// MS Gothic / Meiryo-style non-embedded Japanese (no FontFile2) has no
	// host font in the WASM sandbox and leaves a blank page, matching the
	// non-embedded CJK limitation. Keep this regression so docs are updated
	// if PDFium starts shipping a CJK fallback font.
	nonEmbedded := renderOne(t, r, fixture(t, "japanese_nonembedded.pdf"), Options{DPI: 72})
	if nonEmbedded.Width != 300 || nonEmbedded.Height != 100 || !opaque(nonEmbedded.Image) {
		t.Fatalf("non-embedded Japanese page = %+v", nonEmbedded)
	}
	if ink := inkPixels(nonEmbedded.Image); ink != 0 {
		t.Fatalf("non-embedded Japanese unexpectedly rendered %d non-white pixels", ink)
	}
}

func TestEnglishStandardFontsDeterministic(t *testing.T) {
	r := newRenderer(t)
	const (
		helveticaHash = "a923d0603b9e0b9c176caaf7bbd1976b6b231136dc9fc4b3102c56d40e5e1eed"
		timesHash     = "3b0a5115369d209f776e8051dccf9a4ab0d223b9a66c92ef75082e826c2ed192"
	)
	helvetica := renderOne(t, r, fixture(t, "latin_helvetica.pdf"), Options{DPI: 72})
	times := renderOne(t, r, fixture(t, "latin_times.pdf"), Options{DPI: 72})
	if helvetica.Width != 300 || helvetica.Height != 100 || times.Width != 300 || times.Height != 100 ||
		!opaque(helvetica.Image) || !opaque(times.Image) {
		t.Fatalf("standard font pages = %+v %+v", helvetica, times)
	}
	if ink := inkPixels(helvetica.Image); ink != 1594 {
		t.Fatalf("Helvetica ink = %d, want 1594", ink)
	}
	if ink := inkPixels(times.Image); ink != 1291 {
		t.Fatalf("Times ink = %d, want 1291", ink)
	}
	if got := pixelHash(helvetica.Image); got != helveticaHash {
		t.Fatalf("Helvetica pixel hash = %s, want %s", got, helveticaHash)
	}
	if got := pixelHash(times.Image); got != timesHash {
		t.Fatalf("Times pixel hash = %s, want %s", got, timesHash)
	}
	// Both standard fonts render deterministically across repeated renders,
	// and their built-in substitutes differ in a stable set of pixels.
	if pixelHash(renderOne(t, r, fixture(t, "latin_helvetica.pdf"), Options{DPI: 72}).Image) != helveticaHash ||
		pixelHash(renderOne(t, r, fixture(t, "latin_times.pdf"), Options{DPI: 72}).Image) != timesHash {
		t.Fatal("standard font renders are not deterministic")
	}
	count, bounds := pixelDiff(helvetica.Image, times.Image)
	if count != 2000 || bounds != image.Rect(10, 39, 169, 61) {
		t.Fatalf("Helvetica vs Times diff = %d at %v, want 2000 at (10,39)-(169,61)", count, bounds)
	}
}

func TestEncryptedPDFRequiresPassword(t *testing.T) {
	r := newRenderer(t)
	data := fixture(t, "encrypted.pdf")

	for _, tc := range []struct {
		name string
		opts Options
	}{
		{"no password", Options{DPI: 72}},
		{"wrong password", Options{DPI: 72, Password: "wrong-secret"}},
	} {
		err := r.Render(context.Background(), data, tc.opts, func(Page) error { return nil })
		if !errors.Is(err, ErrEncrypted) {
			t.Fatalf("%s: err = %v, want ErrEncrypted", tc.name, err)
		}
		if strings.Contains(err.Error(), "wrong-secret") || strings.Contains(err.Error(), "secret") {
			t.Fatalf("%s: error leaked password: %v", tc.name, err)
		}
	}

	page := renderOne(t, r, data, Options{DPI: 72, Password: "secret"})
	if page.Width != 200 || page.Height != 100 || inkPixels(page.Image) == 0 {
		t.Fatalf("decrypted page did not render: %+v ink=%d", page, inkPixels(page.Image))
	}
}

func TestInvalidInputsAndLimits(t *testing.T) {
	dir := t.TempDir()
	ok := filepath.Join(dir, "ok.pdf")
	if err := os.WriteFile(ok, fixture(t, "text_vector.pdf"), 0600); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadFile(ok); err != nil || len(data) == 0 {
		t.Fatalf("ReadFile ok = %d, %v", len(data), err)
	}
	for _, name := range []string{"missing.pdf", "empty.pdf"} {
		path := filepath.Join(dir, name)
		if name == "empty.pdf" {
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := ReadFile(path); !errors.Is(err, ErrPDF) {
			t.Fatalf("%s: err = %v, want ErrPDF", name, err)
		}
	}
	if os.Symlink(ok, filepath.Join(dir, "link.pdf")) == nil {
		if _, err := ReadFile(filepath.Join(dir, "link.pdf")); !errors.Is(err, ErrPDF) {
			t.Fatalf("symlink err = %v, want ErrPDF", err)
		}
	}
	oversize := filepath.Join(dir, "oversize-bytes.pdf")
	f, err := os.Create(oversize)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxPDFBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if _, err := ReadFile(oversize); !errors.Is(err, ErrPDF) {
		t.Fatalf("oversize file err = %v, want ErrPDF", err)
	}

	r := newRenderer(t)
	if err := r.Render(context.Background(), nil, Options{}, func(Page) error { return nil }); !errors.Is(err, ErrPDF) {
		t.Fatalf("empty data err = %v", err)
	}
	if err := r.Render(context.Background(), make([]byte, MaxPDFBytes+1), Options{}, func(Page) error { return nil }); !errors.Is(err, ErrPDF) {
		t.Fatalf("oversize data err = %v", err)
	}
	if err := r.Render(context.Background(), fixture(t, "text_vector.pdf"), Options{DPI: 601}, func(Page) error { return nil }); err == nil {
		t.Fatal("DPI 601 must fail")
	}
	if err := r.Render(context.Background(), fixture(t, "text_vector.pdf"), Options{DPI: -1}, func(Page) error { return nil }); err == nil {
		t.Fatal("negative DPI must fail")
	}
	corrupt := []byte("%PDF-1.7 broken")
	if err := r.Render(context.Background(), corrupt, Options{DPI: 72}, func(Page) error { return nil }); err == nil || errors.Is(err, ErrEncrypted) {
		t.Fatalf("corrupt PDF err = %v", err)
	}
	// A 3000 x 3000 pt page at 144 DPI is 6000 x 6000 pixels > MaxPixels.
	if err := r.Render(context.Background(), fixture(t, "oversize.pdf"), Options{DPI: 144}, func(Page) error { return nil }); !errors.Is(err, ErrLimit) {
		t.Fatalf("oversize page err = %v, want ErrLimit", err)
	}
}

func TestCancelBetweenPagesAndReuse(t *testing.T) {
	r := newRenderer(t)
	data := fixture(t, "multipage.pdf")

	ctx, cancel := context.WithCancel(context.Background())
	seen := 0
	err := r.Render(ctx, data, Options{DPI: 72}, func(p Page) error {
		seen++
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || seen != 1 {
		t.Fatalf("cancel between pages: err=%v seen=%d", err, seen)
	}

	// Cancelled before rendering: no pages emitted.
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if err := r.Render(ctx2, data, Options{DPI: 72}, func(Page) error {
		t.Fatal("emitted page for cancelled context")
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled err = %v", err)
	}

	// Emit error propagates and the renderer remains reusable.
	if err := r.Render(context.Background(), data, Options{DPI: 72}, func(Page) error {
		return errors.New("stop")
	}); err == nil || err.Error() != "stop" {
		t.Fatalf("emit error = %v", err)
	}
	pages := 0
	if err := r.Render(context.Background(), data, Options{DPI: 72}, func(Page) error { pages++; return nil }); err != nil || pages != 2 {
		t.Fatalf("reuse: pages=%d err=%v", pages, err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Render(context.Background(), data, Options{DPI: 72}, func(Page) error { return nil }); err == nil {
		t.Fatal("closed renderer must fail")
	}
}
