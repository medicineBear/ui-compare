package comparison

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	return string(b)
}

func run(t *testing.T, o Options) *Result {
	t.Helper()
	if o.Output == "" {
		o.Output = t.TempDir()
	}
	r, err := Run(t.Context(), o, nil)
	must(t, err)
	var manifest Result
	must(t, json.Unmarshal([]byte(read(t, filepath.Join(r.Dir, "manifest.json"))), &manifest))
	if r.Verdict != manifest.Verdict || r.Status != manifest.Status {
		t.Fatal("manifest differs")
	}
	for _, row := range r.Regions {
		if row.Image != "" {
			if _, err := readPNG(filepath.Join(r.Dir, row.Image)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return r
}

func TestDemoAndReplay(t *testing.T) {
	if !slices.Equal(axis(1800, 500), []int{0, 450, 900, 1300}) || !slices.Equal(axis(2400, 800), []int{0, 720, 1440, 1600}) || !slices.Equal(axis(50, 50), []int{0}) {
		t.Fatal("grid")
	}
	for _, missing := range []bool{false, true} {
		r := run(t, Options{Mode: "demo", Threshold: 12, Missing: missing})
		row := r.Regions[0]
		status, tiles, comparable := "complete", 16, 4320000
		if missing {
			status, tiles, comparable = "partial", 15, 4064000
		}
		if r.Status != status || r.Verdict != "changed" || *row.Changed != 800 || row.Comparable != comparable ||
			row.Sides["before"].Tiles != 16 || row.Sides["after"].Tiles != tiles || *row.Sides["after"].Coverage != float64(comparable)/4320000 ||
			!slices.Equal(row.Boxes, [][4]int{{100, 510, 40, 20}}) {
			t.Fatalf("%+v %+v", r, row)
		}
		report := read(t, filepath.Join(r.Dir, "report.html"))
		if !strings.Contains(report, "800 个变化像素") || !strings.Contains(report, "[100 510 40 20]") || (missing && !strings.Contains(report, "94.07%")) {
			t.Fatal("missing report data")
		}
		if missing {
			continue
		}
		original := read(t, filepath.Join(r.Dir, "manifest.json"))
		must(t, os.WriteFile(filepath.Join(r.Dir, "after", "extra.png"), []byte("unreferenced"), 0600))
		replayed := run(t, Options{Mode: "replay", Source: r.Dir, Threshold: 255})
		if replayed.Verdict != "no_change" || read(t, filepath.Join(r.Dir, "manifest.json")) != original {
			t.Fatal("replay mutated evidence or ignored threshold")
		}
		if _, err := os.Stat(filepath.Join(replayed.Dir, "after", "extra.png")); !os.IsNotExist(err) {
			t.Fatal("copied unrelated file")
		}
	}
}

var white = color.RGBA{255, 255, 255, 255}
var black = color.RGBA{0, 0, 0, 255}

func solid(w, h int, p color.RGBA) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(im, im.Rect, image.NewUniform(p), image.Point{}, draw.Src)
	return im
}

func TestImages(t *testing.T) {
	for _, tc := range []struct {
		name         string
		p            color.RGBA
		w, threshold int
		verdict      string
	}{
		{"equal threshold", color.RGBA{12, 0, 0, 255}, 4, 12, "no_change"},
		{"above threshold", color.RGBA{12, 0, 0, 255}, 4, 11, "changed"},
		{"size change", black, 5, 12, "changed"},
		{"all masked", marker, 4, 12, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
			must(t, savePNG(a, solid(4, 3, black)))
			must(t, savePNG(b, solid(tc.w, 3, tc.p)))
			r := run(t, Options{Mode: "images", Before: a, After: b, Threshold: tc.threshold})
			row := r.Regions[0]
			if r.Verdict != tc.verdict || row.Layout != (tc.w != 4) {
				t.Fatalf("%+v", r)
			}
			if tc.w == 5 && (*row.Sides["after"].Comparable != 0.8 || *row.Changed != 0) {
				t.Fatalf("%+v", row)
			}
			if tc.p == marker && (r.Status != "partial" || row.Changed != nil || row.Comparable != 0) {
				t.Fatal("masked pixels counted")
			}
		})
	}
}

func fixture(t *testing.T, edit func(string, *snapshot, *region)) string {
	dir := t.TempDir()
	for _, side := range sides {
		folder := filepath.Join(dir, side)
		must(t, os.Mkdir(folder, 0700))
		e := &region{Size: []int{4, 3}, Issues: []string{}, Tiles: []tile{{File: "tile.png"}}}
		s := &snapshot{Version: 1, Side: side, Scenario: "case <script>", Regions: map[string]*region{"表格": e}, Errors: []string{}, Inventory: []any{}, Planned: []string{"表格"}}
		edit(folder, s, e)
		must(t, saveJSON(filepath.Join(folder, "snapshot.json"), s))
	}
	return dir
}

func TestPNGInputsRejectPDF(t *testing.T) {
	// A blank 4 x 3 pt page, matching the fixture dimensions. Both import
	// paths must check the payload even when the file has a PNG extension.
	const pdf = "%PDF-1.4\n" +
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n" +
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n" +
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 4 3] /Resources << >> >>\nendobj\n" +
		"xref\n0 4\n0000000000 65535 f\r\n0000000009 00000 n\r\n0000000058 00000 n\r\n0000000115 00000 n\r\n" +
		"trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n199\n%%EOF\n"
	src := fixture(t, func(folder string, s *snapshot, _ *region) {
		path := filepath.Join(folder, "tile.png")
		if s.Side == "before" {
			must(t, os.WriteFile(path, []byte(pdf), 0600))
		} else {
			must(t, savePNG(path, solid(4, 3, white)))
		}
	})
	before := filepath.Join(src, "before", "tile.png")
	for _, opts := range []Options{
		{Mode: "images", Before: before, After: filepath.Join(src, "after", "tile.png")},
		{Mode: "replay", Source: src},
	} {
		t.Run(opts.Mode, func(t *testing.T) {
			opts.Output = t.TempDir()
			r, err := Run(t.Context(), opts, nil)
			if err != errPNG || r == nil || r.Status != "failed" || r.Verdict != "unknown" || len(r.Regions) != 0 {
				t.Fatalf("unexpected result: %+v, %v", r, err)
			}
			files, err := os.ReadDir(filepath.Join(r.Dir, "before"))
			must(t, err)
			if len(files) != 0 || read(t, before) != pdf {
				t.Fatal("rejected input was copied or modified")
			}
		})
	}
}

func TestFixedAndLegacy(t *testing.T) {
	for _, included := range []bool{true, false} {
		dir := fixture(t, func(folder string, s *snapshot, e *region) {
			h := 248
			if included {
				h = 278
				e.FixedIncluded = new(true)
			}
			e.Size = []int{644, h}
			e.Insets = []int{108, 30, 0, 0}
			if !included {
				e.Insets[0] = 0
			}
			must(t, savePNG(filepath.Join(folder, "tile.png"), solid(644, h, white)))
		})
		r := run(t, Options{Mode: "replay", Source: dir})
		info := r.Regions[0].Sides["before"]
		f := info.Fixed
		if included {
			if f.Corners.Covered != 3240 || f.Rows.Covered != 536*30 || f.Columns.Covered != 108*248 || *f.Coverage != 1 || info.Total != 644*278 || r.Status != "complete" {
				t.Fatalf("%+v", f)
			}
		} else if f.Total != 19320 || f.Covered != 0 || *info.Coverage != 248.0/278 || r.Status != "partial" || r.Verdict != "unknown" || r.ScrollCoverage["before"].Full != 0 {
			t.Fatalf("%+v", info)
		}
		html := read(t, filepath.Join(r.Dir, "report.html"))
		if strings.Contains(html, "<script>") || !strings.Contains(html, "&lt;script&gt;") {
			t.Fatal("HTML not escaped")
		}
	}
}

func TestCornerOverlapConflict(t *testing.T) {
	dir := t.TempDir()
	a := solid(20, 20, white)
	a.SetRGBA(0, 19, black)
	a.SetRGBA(1, 19, marker)
	a.SetRGBA(15, 16, black)
	must(t, savePNG(filepath.Join(dir, "a.png"), a))
	must(t, savePNG(filepath.Join(dir, "b.png"), solid(20, 20, white)))
	e := &region{Size: []int{20, 30}, Tiles: []tile{{File: "a.png", Corners: [][]float64{{0, 20, 1, -1, 9, 9}}}, {File: "b.png", Y: 10}}}
	for range 2 {
		c, err := assemble(t.Context(), dir, e)
		must(t, err)
		if c.info.Covered != 600 || c.info.Conflicts != 1 || c.info.Excluded != 2 || c.image.RGBAAt(0, 19) != white {
			t.Fatalf("%+v", c.info)
		}
		slices.Reverse(e.Tiles)
	}
}

func TestMaskUnionAndFringe(t *testing.T) {
	dir := fixture(t, func(folder string, s *snapshot, e *region) {
		e.Size = []int{6, 3}
		w := 1
		if s.Side == "after" {
			w = 2
		}
		im := solid(6, 3, white)
		draw.Draw(im, image.Rect(0, 0, w, 2), image.NewUniform(marker), image.Point{}, draw.Src)
		im.SetRGBA(w, 0, color.RGBA{255, 127, 253, 255})
		im.SetRGBA(w, 2, color.RGBA{246, 121, 249, 255})
		if w == 2 {
			im.SetRGBA(2, 1, black)
			im.SetRGBA(3, 0, color.RGBA{255, 127, 253, 255})
		}
		must(t, savePNG(filepath.Join(folder, "tile.png"), im))
	})
	row := run(t, Options{Mode: "replay", Source: dir}).Regions[0]
	if row.Comparable != 11 || *row.Changed != 2 {
		t.Fatalf("%+v", row)
	}
}

func TestSingleAndManualPair(t *testing.T) {
	dir := fixture(t, func(folder string, s *snapshot, e *region) {
		e.Single = &Single{ID: "R001", Side: s.Side, Category: "ambiguous"}
		key := "Single-" + s.Side + "-R001"
		s.Regions = map[string]*region{key: e}
		s.Planned = []string{key}
		must(t, savePNG(filepath.Join(folder, "tile.png"), solid(4, 3, white)))
	})
	r := run(t, Options{Mode: "replay", Source: dir})
	if r.ComparisonStatus != "review" || r.Verdict != "unknown" || r.SingleCounts["ambiguous"] != 2 || r.Status != "complete" {
		t.Fatalf("%+v", r)
	}
	must(t, saveJSON(filepath.Join(dir, "precheck.json"), map[string]any{"history": []string{"confirmed"}}))
	must(t, saveJSON(filepath.Join(dir, "pairings.json"), map[string]any{"pairs": map[string]string{"R001": "R001"}}))
	paired := run(t, Options{Mode: "replay", Source: dir})
	if paired.Verdict != "no_change" || len(paired.Regions) != 1 || paired.Regions[0].Key != "Manual-R001-R001" ||
		paired.ScrollCoverage["after"].Full != 1 || !strings.Contains(string(paired.Precheck), "confirmed") {
		t.Fatalf("%+v", paired)
	}
	for _, side := range sides {
		path := filepath.Join(side, "snapshot.json")
		if read(t, filepath.Join(dir, path)) != read(t, filepath.Join(paired.Dir, path)) {
			t.Fatal("manual pair mutated snapshot")
		}
	}
}

func TestRejectInvalidReplay(t *testing.T) {
	for _, bad := range []string{"side", "version", "viewport", "time", "scenario", "size", "outside", "path", "windows", "link", "pair", "output", "symlink output"} {
		t.Run(bad, func(t *testing.T) {
			src := fixture(t, func(folder string, s *snapshot, e *region) {
				must(t, savePNG(filepath.Join(folder, "tile.png"), solid(4, 3, white)))
				if s.Side != "after" {
					return
				}
				switch bad {
				case "side":
					s.Side = "before"
				case "version":
					s.Version = 2
				case "viewport":
					s.Env = map[string]int{"width": 900}
				case "time":
					s.IgnoreTime = "time"
				case "scenario":
					s.Scenario = "other"
				case "size":
					e.Size = []int{1 << 30, 1 << 30}
				case "outside":
					e.Tiles[0].X = 1
				case "path":
					e.Tiles[0].File = "../tile.png"
				case "windows":
					e.Tiles[0].File = "..\\tile.png"
				case "link":
					e.Tiles[0].File = "link.png"
					if os.Symlink("tile.png", filepath.Join(folder, "link.png")) != nil {
						t.Skip("symlinks unavailable")
					}
				}
			})
			out := t.TempDir()
			if bad == "pair" {
				must(t, saveJSON(filepath.Join(src, "pairings.json"), map[string]any{"pairs": map[string]string{"a": "b"}}))
			}
			if bad == "output" {
				out = filepath.Join(src, "new", "result")
			}
			if bad == "symlink output" {
				if os.Symlink(src, filepath.Join(out, "link")) != nil {
					t.Skip("symlinks unavailable")
				}
				out = filepath.Join(out, "link", "new")
			}
			if _, err := Run(t.Context(), Options{Mode: "replay", Source: src, Output: out}, nil); err == nil {
				t.Fatal("accepted invalid replay")
			}
			if _, err := os.Stat(filepath.Join(src, "new")); !os.IsNotExist(err) {
				t.Fatal("modified source")
			}
		})
	}
}

func TestCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := Run(ctx, Options{Mode: "demo", Output: t.TempDir()}, func(Progress) { cancel() })
	if err == nil || r.Status != "cancelled" || r.Verdict != "unknown" {
		t.Fatal(r, err)
	}
	var p Progress
	must(t, json.Unmarshal([]byte(read(t, filepath.Join(r.Dir, "progress.json"))), &p))
	if !reflect.DeepEqual(p, Progress{"cancelled", 5}) {
		t.Fatal(p)
	}
}

func TestV1BodyOnlyVersusFullCanvas(t *testing.T) {
	// Keep this example independent of Go marshaling, including capture fields.
	src := t.TempDir()
	for _, side := range sides {
		dir := filepath.Join(src, side)
		must(t, os.Mkdir(dir, 0700))
		var raw string
		if side == "before" {
			raw = `{"version":1,"scenario":"mixed","side":"before","errors":[],"inventory":[],"regions":{
				"grid":{"size":[3,2],"insets":[1,1,0,0],"issues":[],"tiles":[{"file":"tile.png","x":0,"y":0}]}}}`
			must(t, savePNG(filepath.Join(dir, "tile.png"), solid(3, 2, white)))
		} else {
			raw = `{"version":1,"scenario":"mixed","side":"after","errors":[],"inventory":[],"regions":{
				"grid":{"size":[4,3],"insets":[1,1,0,0],"fixedIncluded":true,"issues":[],
				"attempts":[{"number":1,"reason":"完成"}],"selectedAttempt":1,
				"tiles":[{"file":"tile.png","x":0,"y":0,"scroll":[0,0],"clip":[0,0,4,3],"corners":[]}]}}}`
			im := solid(4, 3, black)
			draw.Draw(im, image.Rect(1, 1, 4, 3), image.White, image.Point{}, draw.Src)
			must(t, savePNG(filepath.Join(dir, "tile.png"), im))
		}
		must(t, os.WriteFile(filepath.Join(dir, "snapshot.json"), []byte(raw), 0600))
	}
	r := run(t, Options{Mode: "replay", Source: src})
	row := r.Regions[0]
	if r.Verdict != "unknown" || r.Status != "partial" || row.Layout || row.Comparable != 6 || *row.Changed != 0 ||
		row.Sides["after"].Selected != 1 || *row.Sides["before"].Coverage != 0.5 {
		t.Fatalf("%+v %+v", r, row)
	}
}

func TestUnknownAndAbsentRegions(t *testing.T) {
	for _, kind := range []string{"unknown", "missing", "both missing", "planned only", "conflict"} {
		t.Run(kind, func(t *testing.T) {
			src := fixture(t, func(dir string, s *snapshot, e *region) {
				must(t, savePNG(filepath.Join(dir, "tile.png"), solid(4, 3, white)))
				switch kind {
				case "unknown":
					e.Unknown = true
				case "missing":
					if s.Side == "after" {
						delete(s.Regions, "表格")
					}
				case "both missing":
					delete(s.Regions, "表格")
				case "planned only":
					s.Planned = append(s.Planned, "absent")
				case "conflict":
					must(t, savePNG(filepath.Join(dir, "other.png"), solid(1, 1, black)))
					e.Tiles = append(e.Tiles, tile{File: "other.png"})
				}
			})
			r := run(t, Options{Mode: "replay", Source: src})
			if r.Status != "partial" || r.Verdict != "unknown" {
				t.Fatalf("%+v", r)
			}
			if kind == "unknown" && r.Regions[0].Sides["before"].Coverage != nil {
				t.Fatal("unknown area reported as measured")
			}
		})
	}
}

func TestMissingTileCoordinates(t *testing.T) {
	for _, raw := range []string{`{"file":"a.png","y":0}`, `{"file":"a.png","x":0,"y":null}`} {
		var item tile
		if json.Unmarshal([]byte(raw), &item) == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestPairRequiresUniqueTargets(t *testing.T) {
	snaps := map[string]*snapshot{}
	for _, s := range sides {
		snaps[s] = &snapshot{Regions: map[string]*region{}}
		for _, id := range []string{"a", "b"} {
			snaps[s].Regions["Single-"+s+"-"+id] = &region{Single: &Single{Side: s, ID: id}, Tiles: []tile{{File: "a.png"}}}
		}
	}
	if applyPairs(snaps, map[string]string{"a": "a", "b": "a"}) == nil {
		t.Fatal("accepted duplicate target")
	}
}

func TestComponents(t *testing.T) {
	boxes, err := components(t.Context(), []byte{1, 0, 0, 1, 0, 1, 0, 0}, 4, image.Rect(0, 0, 4, 2))
	must(t, err)
	if !slices.Equal(boxes, [][4]int{{0, 0, 2, 2}, {3, 0, 1, 1}}) {
		t.Fatal(boxes)
	}
	noisy := make([]byte, 1001)
	for i := 0; i < len(noisy); i += 2 {
		noisy[i] = 1
	}
	boxes, err = components(t.Context(), noisy, len(noisy), image.Rect(0, 0, len(noisy), 1))
	must(t, err)
	if !slices.Equal(boxes, [][4]int{{0, 0, 1001, 1}}) {
		t.Fatal("unexpected fallback")
	}
}

func TestMaskMetadata(t *testing.T) {
	src := fixture(t, func(dir string, s *snapshot, e *region) {
		// Rule slots 1-3 may mix text, class and tag rules; only IDs are kept.
		s.ValueMasks = &MaskStats{Dates: true, Count: 3, Hits: []int{0, 2, 3}}
		s.Skipped = []SkippedFrame{{Index: 3, Reason: "已确认空白"}}
		must(t, savePNG(filepath.Join(dir, "tile.png"), solid(4, 3, white)))
	})
	r := run(t, Options{Mode: "replay", Source: src})
	html := read(t, filepath.Join(r.Dir, "report.html"))
	if !strings.Contains(html, "共 3 条规则") || !strings.Contains(html, "命中编号 [0 2 3]") ||
		!strings.Contains(html, "已确认空白") || r.EvidenceBytes == 0 {
		t.Fatal("missing capture metadata")
	}
	file := filepath.Join(src, "before", "snapshot.json")
	must(t, os.WriteFile(file, []byte(strings.Replace(read(t, file), `"ruleCount": 3`, `"rules": ["test-value"]`, 1)), 0600))
	rejected, err := Run(t.Context(), Options{Mode: "replay", Source: src, Output: t.TempDir()}, nil)
	if err == nil || strings.Contains(read(t, filepath.Join(rejected.Dir, "manifest.json")), "test-value") {
		t.Fatal("raw mask text accepted or exposed")
	}
	if _, err := os.Stat(filepath.Join(rejected.Dir, "before", "snapshot.json")); !os.IsNotExist(err) {
		t.Fatal("wrote unsafe snapshot")
	}
}
