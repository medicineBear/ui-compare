package comparison

import (
	"bytes"
	"context"
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ui-compare/internal/pdfrender"
)

func pdfFixture(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "pdfrender", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func countFiles(t *testing.T, root string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			n++
		}
		return nil
	})
	must(t, err)
	return n
}

func assertNoEvidence(t *testing.T, dir string) {
	t.Helper()
	for _, side := range []string{"before", "after", "diff"} {
		entries, err := os.ReadDir(filepath.Join(dir, side))
		if err != nil || len(entries) != 0 {
			t.Fatalf("%s not cleaned: %v %v", side, entries, err)
		}
	}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && (filepath.Ext(path) == ".png" || d.Name() == "snapshot.json") {
			t.Errorf("evidence left behind: %s", path)
		}
		return nil
	})
	must(t, err)
}

func assertFailureRecord(t *testing.T, dir string, wantError string) {
	t.Helper()
	for _, name := range []string{"manifest.json", "progress.json", "report.html"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			t.Fatalf("missing failure record %s: %v", name, err)
		}
	}
	var r Result
	must(t, json.Unmarshal([]byte(read(t, filepath.Join(dir, "manifest.json"))), &r))
	if r.Status != "failed" || r.ComparisonStatus != "failed" || r.Verdict != "unknown" || len(r.Regions) != 0 {
		t.Fatalf("unexpected failure manifest: %+v", r)
	}
	if len(r.Errors) == 0 || (wantError != "" && !strings.Contains(strings.Join(r.Errors, " "), wantError)) {
		t.Fatalf("errors = %v, want %q", r.Errors, wantError)
	}
	var p Progress
	must(t, json.Unmarshal([]byte(read(t, filepath.Join(dir, "progress.json"))), &p))
	if p.Stage != "failed" {
		t.Fatalf("progress = %+v", p)
	}
}

func TestPDFComparisonAndMetadata(t *testing.T) {
	dir := t.TempDir()
	r := run(t, Options{
		Mode: "pdf", Before: pdfFixture(t, "multipage.pdf"), After: pdfFixture(t, "multipage.pdf"),
		Output: dir, Threshold: 12, DPI: 72,
	})
	if r.Status != "complete" || r.ComparisonStatus != "complete" || r.Verdict != "no_change" || len(r.Regions) != 2 {
		t.Fatalf("result = %+v", r)
	}
	if r.Regions[0].Key != "PDF 第 1 页" || r.Regions[1].Key != "PDF 第 2 页" {
		t.Fatalf("region keys = %q %q", r.Regions[0].Key, r.Regions[1].Key)
	}
	if *r.Regions[0].Changed != 0 || *r.Regions[1].Changed != 0 || r.Regions[0].Comparable != 8000 || r.Regions[1].Comparable != 7200 {
		t.Fatalf("pixel counts = %+v %+v", r.Regions[0], r.Regions[1])
	}
	for _, row := range r.Regions {
		for _, side := range sides {
			ev := row.Sides[side]
			if ev == nil || ev.Tiles != 1 || *ev.Coverage != 1 {
				t.Fatalf("%s %s evidence = %+v", row.Key, side, ev)
			}
			im, err := readPNG(filepath.Join(r.Dir, ev.Image))
			must(t, err)
			if c := im.RGBAAt(0, 0); c != (color.RGBA{255, 255, 255, 255}) || !im.Opaque() {
				t.Fatalf("%s %s image not opaque white: %v", row.Key, side, c)
			}
		}
	}

	if !strings.Contains(r.Scenario, "pdfium-wasm") || !strings.Contains(r.Scenario, "72 DPI") ||
		!strings.Contains(r.Scenario, "旧版 2 页 / 新版 2 页") {
		t.Fatalf("scenario = %q", r.Scenario)
	}
	var manifest struct {
		Environment pdfRenderMeta `json:"environment"`
	}
	must(t, json.Unmarshal([]byte(read(t, filepath.Join(r.Dir, "manifest.json"))), &manifest))
	env := manifest.Environment
	if env.Kind != "pdf" || env.DPI != 72 || env.Renderer != "pdfium-wasm" ||
		env.RendererVersion != "go-pdfium v1.21.6" || !strings.Contains(env.PDFiumVersion, "8111") ||
		len(env.WASMSHA256) != 64 || env.WazeroVersion != "v1.12.0" ||
		env.BeforePages != 2 || env.AfterPages != 2 || len(env.MissingPages) != 0 {
		t.Fatalf("environment = %+v", env)
	}
	if len(env.Pages["before"]) != 2 || env.Pages["before"][0].WidthPt != 100 || env.Pages["before"][0].HeightPt != 80 ||
		env.Pages["before"][0].Width != 100 || env.Pages["before"][0].Height != 80 || env.Pages["before"][0].Rotation != 0 {
		t.Fatalf("page metadata = %+v", env.Pages)
	}
	for _, side := range sides {
		var snap snapshot
		must(t, json.Unmarshal([]byte(read(t, filepath.Join(r.Dir, side, "snapshot.json"))), &snap))
		if snap.Version != 1 || snap.Side != side || snap.Scenario != r.Scenario || len(snap.Regions) != 2 || len(snap.Inventory) != 2 || snap.Env == nil {
			t.Fatalf("%s snapshot = %+v", side, snap)
		}
		for n, page := range []string{"page-0001.png", "page-0002.png"} {
			key := []string{"PDF 第 1 页", "PDF 第 2 页"}[n]
			e := snap.Regions[key]
			if e == nil || len(e.Tiles) != 1 || e.Tiles[0].File != page || e.Tiles[0].X != 0 || e.Tiles[0].Y != 0 || e.Single != nil {
				t.Fatalf("%s region %s = %+v", side, key, e)
			}
		}
	}
	html := read(t, filepath.Join(r.Dir, "report.html"))
	for _, text := range []string{"PDF 第 1 页", "PDF 第 2 页", "PDF 双文件对比", "pdfium-wasm"} {
		if !strings.Contains(html, text) {
			t.Fatalf("report missing %q", text)
		}
	}
}

func TestPDFRotatedAndTransparentMetadata(t *testing.T) {
	r := run(t, Options{
		Mode: "pdf", Before: pdfFixture(t, "rotated.pdf"), After: pdfFixture(t, "rotated.pdf"),
		Output: t.TempDir(), Threshold: 12,
	})
	row := r.Regions[0]
	if r.Verdict != "no_change" || *row.Changed != 0 || row.Comparable != 200*400 {
		t.Fatalf("rotated result = %+v %+v", r, row)
	}
	if ev := row.Sides["before"]; ev == nil || len(ev.Size) != 2 || ev.Size[0] != 200 || ev.Size[1] != 400 {
		t.Fatalf("rotated size = %+v", ev)
	}
	var manifest struct {
		Environment pdfRenderMeta `json:"environment"`
	}
	must(t, json.Unmarshal([]byte(read(t, filepath.Join(r.Dir, "manifest.json"))), &manifest))
	if manifest.Environment.DPI != pdfrender.DefaultDPI {
		t.Fatalf("default DPI = %d", manifest.Environment.DPI)
	}
	page := manifest.Environment.Pages["before"][0]
	if page.Rotation != 90 || page.WidthPt != 100 || page.HeightPt != 200 || page.Width != 200 || page.Height != 400 {
		t.Fatalf("rotated metadata = %+v", page)
	}

	alpha := run(t, Options{
		Mode: "pdf", Before: pdfFixture(t, "image_smask.pdf"), After: pdfFixture(t, "image_smask.pdf"),
		Output: t.TempDir(), Threshold: 12, DPI: 72,
	})
	if alpha.Verdict != "no_change" || *alpha.Regions[0].Changed != 0 {
		t.Fatalf("image/SMask result = %+v", alpha)
	}
	im, err := readPNG(filepath.Join(alpha.Dir, alpha.Regions[0].Sides["before"].Image))
	must(t, err)
	if c := im.RGBAAt(60, 30); c != (color.RGBA{255, 255, 255, 255}) || !im.Opaque() {
		t.Fatalf("SMask pixel after PNG roundtrip = %v", c)
	}
}

func TestPDFJapaneseAndLatinFontRegression(t *testing.T) {
	jp := run(t, Options{
		Mode: "pdf", Before: pdfFixture(t, "japanese_embedded.pdf"), After: pdfFixture(t, "japanese_embedded_changed.pdf"),
		Output: t.TempDir(), Threshold: 12, DPI: 72,
	})
	if jp.Status != "complete" || jp.Verdict != "changed" || len(jp.Regions) != 1 {
		t.Fatalf("embedded Japanese result = %+v", jp)
	}
	row := jp.Regions[0]
	if row.Layout || *row.Changed != 168 || row.Comparable != 30000 ||
		!slices.Equal(row.Boxes, [][4]int{{47, 40, 11, 11}, {59, 40, 11, 11}}) {
		t.Fatalf("embedded Japanese diff = %+v", row)
	}

	// Non-embedded MS Gothic style Japanese has missing glyphs under WASM;
	// two identical pages compare as blank and unchanged without failing.
	nonEmbedded := run(t, Options{
		Mode: "pdf", Before: pdfFixture(t, "japanese_nonembedded.pdf"), After: pdfFixture(t, "japanese_nonembedded.pdf"),
		Output: t.TempDir(), Threshold: 12, DPI: 72,
	})
	if nonEmbedded.Status != "complete" || nonEmbedded.Verdict != "no_change" ||
		*nonEmbedded.Regions[0].Changed != 0 || nonEmbedded.Regions[0].Comparable != 30000 {
		t.Fatalf("non-embedded Japanese result = %+v", nonEmbedded)
	}

	latin := run(t, Options{
		Mode: "pdf", Before: pdfFixture(t, "latin_helvetica.pdf"), After: pdfFixture(t, "latin_times.pdf"),
		Output: t.TempDir(), Threshold: 12, DPI: 72,
	})
	row = latin.Regions[0]
	if latin.Status != "complete" || latin.Verdict != "changed" || row.Layout || *row.Changed != 1725 ||
		!slices.Equal(row.Boxes, [][4]int{{10, 39, 23, 21}, {33, 45, 15, 16}, {47, 45, 22, 16}, {63, 39, 5, 5}, {69, 45, 29, 16}, {101, 40, 67, 21}}) {
		t.Fatalf("Helvetica vs Times result = %+v %+v", latin, row)
	}
}

func TestPDFComparisonChangedAndReplay(t *testing.T) {
	r := run(t, Options{
		Mode: "pdf", Before: pdfFixture(t, "multipage.pdf"), After: pdfFixture(t, "multipage_changed.pdf"),
		Output: t.TempDir(), Threshold: 12, DPI: 72,
	})
	if r.Status != "complete" || r.Verdict != "changed" || len(r.Regions) != 2 {
		t.Fatalf("result = %+v", r)
	}
	if *r.Regions[0].Changed != 0 || *r.Regions[1].Changed != 900 ||
		len(r.Regions[1].Boxes) != 1 || r.Regions[1].Boxes[0] != [4]int{10, 80, 30, 30} {
		t.Fatalf("changed rows = %+v %+v", r.Regions[0], r.Regions[1])
	}
	original := read(t, filepath.Join(r.Dir, "manifest.json"))
	replayed := run(t, Options{Mode: "replay", Source: r.Dir, Output: t.TempDir(), Threshold: 255})
	if replayed.Verdict != "no_change" || replayed.Status != "complete" ||
		read(t, filepath.Join(r.Dir, "manifest.json")) != original {
		t.Fatal("PDF replay did not reuse snapshots or mutated the original")
	}
}

func TestPDFPageCountMismatch(t *testing.T) {
	for _, tc := range []struct {
		name           string
		before, after  string
		singleKey      string
		singleSide     string
		category       string
		missingError   string
		missingIssue   string
		missingSide    string
		missingPageNum int
		wantCount      [2]int
	}{
		{
			name: "before missing page", before: "multipage.pdf", after: "multipage_extra.pdf",
			singleKey: "Single-after-PDF 第 3 页", singleSide: "after", category: "added",
			missingError: "before missing page：第 3 页仅新版存在", missingIssue: "missing page：旧版缺少第 3 页",
			missingSide: "before", missingPageNum: 3, wantCount: [2]int{2, 3},
		},
		{
			name: "after missing page", before: "multipage_extra.pdf", after: "multipage.pdf",
			singleKey: "Single-before-PDF 第 3 页", singleSide: "before", category: "removed",
			missingError: "after missing page：第 3 页仅旧版存在", missingIssue: "missing page：新版缺少第 3 页",
			missingSide: "after", missingPageNum: 3, wantCount: [2]int{3, 2},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := run(t, Options{
				Mode: "pdf", Before: pdfFixture(t, tc.before), After: pdfFixture(t, tc.after),
				Output: t.TempDir(), Threshold: 12, DPI: 72,
			})
			if r.Status != "partial" || r.ComparisonStatus != "review" || r.Verdict != "unknown" {
				t.Fatalf("result = %+v", r)
			}
			if len(r.Regions) != 3 {
				t.Fatalf("regions = %d, want 3", len(r.Regions))
			}
			var row *Row
			for _, item := range r.Regions {
				if item.Key == tc.singleKey {
					row = item
				}
			}
			if row == nil || row.Single == nil || row.Single.Side != tc.singleSide || row.Single.Category != tc.category ||
				row.Single.ID != "PDF 第 3 页" {
				t.Fatalf("single row = %+v", row)
			}
			if row.Sides[tc.singleSide] == nil || row.Sides[tc.missingSide] != nil || row.Changed != nil {
				t.Fatalf("single evidence = %+v", row.Sides)
			}
			if !strings.Contains(strings.Join(row.Issues, " "), tc.missingIssue) {
				t.Fatalf("issues = %v", row.Issues)
			}
			if r.SingleCounts[tc.category] != 1 {
				t.Fatalf("single counts = %v", r.SingleCounts)
			}
			if !strings.Contains(strings.Join(r.Errors, " "), tc.missingError) {
				t.Fatalf("errors = %v", r.Errors)
			}
			html := read(t, filepath.Join(r.Dir, "report.html"))
			for _, text := range []string{"missing page", tc.missingIssue, tc.missingError} {
				if !strings.Contains(html, text) {
					t.Fatalf("report missing %q", text)
				}
			}
			var manifest struct {
				Environment pdfRenderMeta `json:"environment"`
			}
			must(t, json.Unmarshal([]byte(read(t, filepath.Join(r.Dir, "manifest.json"))), &manifest))
			env := manifest.Environment
			if env.BeforePages != tc.wantCount[0] || env.AfterPages != tc.wantCount[1] ||
				len(env.MissingPages) != 1 || env.MissingPages[0].Page != tc.missingPageNum ||
				env.MissingPages[0].MissingSide != tc.missingSide {
				t.Fatalf("missing metadata = %+v", env)
			}
			if !strings.Contains(r.Scenario, "页数不一致") {
				t.Fatalf("scenario = %q", r.Scenario)
			}
			// Present side keeps the single page PNG; missing side has no page-0003.png.
			present := tc.singleSide
			absent := tc.missingSide
			if _, err := os.Stat(filepath.Join(r.Dir, present, "page-0003.png")); err != nil {
				t.Fatal("missing present-side page PNG")
			}
			if _, err := os.Stat(filepath.Join(r.Dir, absent, "page-0003.png")); !os.IsNotExist(err) {
				t.Fatalf("missing side has page-0003.png: %v", err)
			}
		})
	}
}

func TestPDFFailuresCleanEvidenceAndKeepRecord(t *testing.T) {
	good := pdfFixture(t, "text_vector.pdf")
	dir := t.TempDir()
	corrupt := filepath.Join(dir, "corrupt.pdf")
	must(t, os.WriteFile(corrupt, []byte("%PDF-1.7 broken"), 0600))
	empty := filepath.Join(dir, "empty.pdf")
	must(t, os.WriteFile(empty, nil, 0600))
	big := filepath.Join(dir, "big.pdf")
	f, err := os.Create(big)
	must(t, err)
	must(t, f.Truncate(pdfrender.MaxPDFBytes+1))
	must(t, f.Close())

	for _, tc := range []struct {
		name      string
		before    string
		after     string
		dpi       int
		wantError string
	}{
		{"missing", filepath.Join(dir, "missing.pdf"), good, 72, "旧版 PDF"},
		{"empty", empty, good, 72, "旧版 PDF"},
		{"oversize pdf bytes", big, good, 72, "旧版 PDF"},
		{"corrupt", corrupt, good, 72, "无法打开 PDF"},
		{"corrupt after side", good, corrupt, 72, "渲染新版 PDF"},
		{"encrypted", pdfFixture(t, "encrypted.pdf"), good, 72, "已加密"},
		{"oversize page", good, pdfFixture(t, "oversize.pdf"), 144, "像素上限"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := t.TempDir()
			r, err := Run(t.Context(), Options{
				Mode: "pdf", Before: tc.before, After: tc.after, Output: out, Threshold: 12, DPI: tc.dpi,
			}, nil)
			if err == nil || r == nil {
				t.Fatalf("err=%v result=%+v", err, r)
			}
			if strings.Contains(err.Error(), dir) {
				t.Fatalf("error leaked input path: %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantError) && !strings.Contains(strings.Join(r.Errors, " "), tc.wantError) {
				t.Fatalf("err=%v errors=%v, want %q", err, r.Errors, tc.wantError)
			}
			if r.Status != "failed" || r.Verdict != "unknown" {
				t.Fatalf("result status = %+v", r)
			}
			assertFailureRecord(t, r.Dir, tc.wantError)
			assertNoEvidence(t, r.Dir)
			if entries, err := os.ReadDir(out); err != nil || len(entries) != 1 {
				t.Fatalf("output isolation = %v %v", entries, err)
			}
		})
	}
}

func TestPDFCancellationCleansEvidence(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out := t.TempDir()
	r, err := Run(ctx, Options{
		Mode: "pdf", Before: pdfFixture(t, "multipage.pdf"), After: pdfFixture(t, "multipage.pdf"),
		Output: out, Threshold: 12, DPI: 72,
	}, func(p Progress) {
		if strings.HasPrefix(p.Stage, "渲染新版") {
			cancel()
		}
	})
	if err == nil || r == nil || r.Status != "cancelled" || r.Verdict != "unknown" || len(r.Regions) != 0 {
		t.Fatalf("cancel result = %+v err=%v", r, err)
	}
	if !strings.Contains(strings.Join(r.Errors, " "), "操作者取消") {
		t.Fatalf("errors = %v", r.Errors)
	}
	var manifest Result
	must(t, json.Unmarshal([]byte(read(t, filepath.Join(r.Dir, "manifest.json"))), &manifest))
	if manifest.Status != "cancelled" || manifest.Verdict != "unknown" {
		t.Fatalf("manifest = %+v", manifest)
	}
	var p Progress
	must(t, json.Unmarshal([]byte(read(t, filepath.Join(r.Dir, "progress.json"))), &p))
	if p.Stage != "cancelled" {
		t.Fatalf("progress = %+v", p)
	}
	assertNoEvidence(t, r.Dir)
	if entries, err := os.ReadDir(out); err != nil || len(entries) != 1 {
		t.Fatalf("output isolation = %v %v", entries, err)
	}

	// Pre-cancelled context also retains only the failure record.
	pre, preCancel := context.WithCancel(context.Background())
	preCancel()
	r2, err2 := Run(pre, Options{
		Mode: "pdf", Before: pdfFixture(t, "multipage.pdf"), After: pdfFixture(t, "multipage.pdf"),
		Output: t.TempDir(), Threshold: 12,
	}, nil)
	if err2 == nil || r2 == nil || r2.Status != "cancelled" {
		t.Fatalf("pre-cancel result = %+v err=%v", r2, err2)
	}
	assertNoEvidence(t, r2.Dir)
}

func TestPDFNamedFolderNoOverwrite(t *testing.T) {
	base := t.TempDir()
	before, err := os.ReadFile(pdfFixture(t, "multipage.pdf"))
	must(t, err)
	opts := Options{
		Mode: "pdf", Before: pdfFixture(t, "multipage.pdf"), After: pdfFixture(t, "multipage.pdf"),
		Output: base, Threshold: 12, DPI: 72, Folder: &RunFolder{Name: "PDF 批次"},
	}
	r, err := Run(t.Context(), opts, nil)
	must(t, err)
	if r.Dir != filepath.Join(base, "PDF 批次") || r.Status != "complete" {
		t.Fatalf("named result = %+v", r)
	}
	reportBefore := read(t, filepath.Join(r.Dir, "report.html"))
	manifestBefore := read(t, filepath.Join(r.Dir, "manifest.json"))
	_, err = Run(t.Context(), opts, nil)
	if err == nil || !strings.Contains(err.Error(), "同名") {
		t.Fatalf("second named run err = %v", err)
	}
	if read(t, filepath.Join(r.Dir, "report.html")) != reportBefore || read(t, filepath.Join(r.Dir, "manifest.json")) != manifestBefore {
		t.Fatal("existing named task was overwritten")
	}
	after, err := os.ReadFile(pdfFixture(t, "multipage.pdf"))
	must(t, err)
	if !bytes.Equal(before, after) {
		t.Fatal("input PDF was modified")
	}

	// Failure inside a named task cleans evidence but keeps the failure record.
	fail := Options{
		Mode: "pdf", Before: pdfFixture(t, "text_vector.pdf"), After: pdfFixture(t, "encrypted.pdf"),
		Output: base, Threshold: 12, DPI: 72, Folder: &RunFolder{Name: "PDF 失败"},
	}
	rf, err := Run(t.Context(), fail, nil)
	if err == nil || rf == nil || rf.Status != "failed" {
		t.Fatalf("failed named run = %+v err=%v", rf, err)
	}
	if rf.Dir != filepath.Join(base, "PDF 失败") {
		t.Fatalf("failed dir = %s", rf.Dir)
	}
	assertFailureRecord(t, rf.Dir, "")
	assertNoEvidence(t, rf.Dir)
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 2 {
		t.Fatalf("unexpected output entries: %v %v", entries, err)
	}
}

func TestPDFOptionValidation(t *testing.T) {
	good := pdfFixture(t, "text_vector.pdf")
	for _, tc := range []struct {
		name string
		o    Options
	}{
		{"missing before", Options{Mode: "pdf", After: good, Output: t.TempDir()}},
		{"missing after", Options{Mode: "pdf", Before: good, Output: t.TempDir()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := tc.o
			if r, err := Run(t.Context(), o, nil); err == nil || r != nil {
				t.Fatalf("invalid options accepted: %+v %v", r, err)
			}
			if entries, _ := os.ReadDir(o.Output); len(entries) != 0 {
				t.Fatalf("invalid options created output: %v", entries)
			}
		})
	}
	r, err := Run(t.Context(), Options{Mode: "pdf", Before: good, After: good, Output: t.TempDir()}, nil)
	if err != nil || r.Status != "complete" {
		t.Fatalf("default dpi failed: %+v %v", r, err)
	}
	var manifest struct {
		Environment pdfRenderMeta `json:"environment"`
	}
	must(t, json.Unmarshal([]byte(read(t, filepath.Join(r.Dir, "manifest.json"))), &manifest))
	if manifest.Environment.DPI != pdfrender.DefaultDPI {
		t.Fatalf("dpi = %d", manifest.Environment.DPI)
	}
	for _, dpi := range []int{-1, 601} {
		o := Options{Mode: "pdf", Before: good, After: good, Output: t.TempDir(), DPI: dpi}
		if r, err := Run(t.Context(), o, nil); err == nil || r != nil {
			t.Fatalf("DPI %d accepted", dpi)
		}
	}
	if _, err := Run(t.Context(), Options{Mode: "pdf", Before: good, After: good, Output: t.TempDir(), Threshold: 256}, nil); err == nil {
		t.Fatal("threshold 256 accepted")
	}
}
