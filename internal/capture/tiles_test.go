package capture

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"ui-compare/internal/comparison"
)

var fixed = [4]int{4, 6, 2, 2}

func measured(t *testing.T, m Measurement, owners ...Measurement) Geometry {
	t.Helper()
	g, err := ComposeGeometry(m, owners...)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// The fixed bands and content have different scroll offsets; encode the
// logical canvas coordinate into the pixel so any overlap error is visible.
func gridFixture(t *testing.T) TileSource {
	t.Helper()
	m := Measurement{X: 12, Y: 8, W: 40, H: 30, Width: 70, Height: 50, L: 12, T: 8, R: 52, D: 38}
	return TileSource{
		Scroll:  func(_ context.Context, x, y int) error { m.SX, m.SY = float64(x), float64(y); return nil },
		Measure: func(context.Context) (Geometry, error) { return ComposeGeometry(m) },
		Shot: func(_ context.Context, g Geometry) (*image.NRGBA, error) {
			im := image.NewNRGBA(image.Rect(0, 0, 68, 52))
			for y := 0; y < 30; y++ {
				for x := 0; x < 40; x++ {
					a, b := x+int(m.SX), y+int(m.SY)
					if x < 4 {
						a = x
					} else if x >= 38 {
						a = x + 30
					}
					if y < 6 {
						b = y
					} else if y >= 28 {
						b = y + 20
					}
					im.SetNRGBA(12+x, 8+y, color.NRGBA{byte(a), byte(b), byte(a + b), 255})
				}
			}
			return im, nil
		},
	}
}

func history(t *testing.T, e *comparison.CaptureRegion) []attempt {
	t.Helper()
	var a []attempt
	if e == nil || json.Unmarshal(e.Attempts, &a) != nil || e.Selected < 1 || e.Selected > len(a) {
		t.Fatal("missing attempt diagnostics")
	}
	return a
}

func checkTiles(t *testing.T, dir string, e *comparison.CaptureRegion) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	saved := make(map[string]bool)
	if e != nil {
		for _, v := range e.Tiles {
			saved[v.File] = true
		}
	}
	if len(saved) != len(files) {
		t.Fatalf("expected %d selected tiles, found %d", len(saved), len(files))
	}
	for _, file := range files {
		if !saved[file.Name()] {
			t.Fatal("unexpected tile from a previous attempt")
		}
	}
}

func TestTileFixedCoverageAndReplay(t *testing.T) {
	changes := [][4]int{{0, 0, 1, 1}, {0, 49, 1, 1}, {2, 47, 1, 1}, {36, 26, 1, 1}, {67, 3, 1, 1}, {69, 0, 1, 1}, {69, 49, 1, 1}}
	output := t.TempDir()
	result, err := comparison.RunCapture(t.Context(), output, 0, nil, func(ctx context.Context, dir string, update func(string, int) error) error {
		for _, side := range []string{"before", "after"} {
			source := gridFixture(t)
			if side == "after" {
				shot := source.Shot
				source.Shot = func(ctx context.Context, g Geometry) (*image.NRGBA, error) {
					im, err := shot(ctx, g)
					for y := 8; y < 38; y++ {
						for x := 12; x < 52; x++ {
							p := im.NRGBAAt(x, y)
							if slices.Contains(changes, [4]int{int(p.R), int(p.G), 1, 1}) {
								im.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
							}
						}
					}
					return im, err
				}
			}
			folder := filepath.Join(dir, side)
			entry, err := ScanTiles(ctx, folder, TilePlan{Insets: fixed}, source)
			if err != nil {
				return err
			}
			checkTiles(t, folder, entry)
			if len(entry.Tiles) != 6 || len(history(t, entry)) != 1 || entry.Selected != 1 {
				t.Fatalf("unexpected fixed tiles: %+v", entry)
			}
			snap := &comparison.CaptureSnapshot{Version: 1, Scenario: "fixed", Side: side,
				Regions: map[string]*comparison.CaptureRegion{"grid": entry}, Planned: []string{"grid"}}
			if err := comparison.SaveSnapshot(dir, snap); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "complete" || len(result.Regions) != 1 {
		t.Fatalf("result: %+v", result)
	}
	row := result.Regions[0]
	if row.Comparable != 3500 || row.Changed == nil || *row.Changed != 7 || !slices.Equal(row.Boxes, changes) {
		t.Fatalf("wrong differences: %+v", row)
	}
	for side, ev := range row.Sides {
		f := ev.Fixed
		if ev.Covered != 3500 || ev.Conflicts != 0 || f == nil || !f.Included ||
			f.Covered != 812 || f.Rows.Covered != 512 || f.Columns.Covered != 252 || f.Corners.Covered != 48 {
			t.Fatalf("bad fixed coverage for %s: %+v", side, ev)
		}
	}
	replay, err := comparison.Run(t.Context(), comparison.Options{Mode: "replay", Output: output, Source: result.Dir}, nil)
	if err != nil || !reflect.DeepEqual(result.Regions, replay.Regions) {
		t.Fatalf("fixed capture failed offline replay: %v", err)
	}
}

func TestTileDriftRestartsFromZero(t *testing.T) {
	dir := t.TempDir()
	source := gridFixture(t)
	original := source.Measure
	resized := false
	source.Measure = func(ctx context.Context) (Geometry, error) {
		g, err := original(ctx)
		if g.Scroll[0] > 0 {
			resized = true
		}
		if !resized {
			g.Bounds[2], g.Window[0], g.Clip[2], g.Gutter[0] = 37, 37, 49, 3
		}
		return g, err
	}
	var rounds []int
	source.OnAttempt = func(e *comparison.CaptureRegion) error {
		rounds = append(rounds, e.Selected)
		checkTiles(t, dir, e)
		return nil
	}
	e, err := ScanTiles(t.Context(), dir, TilePlan{Insets: fixed}, source)
	if err != nil {
		t.Fatal(err)
	}
	a := history(t, e)
	if !slices.Equal(rounds, []int{1, 2}) || e.Unknown || len(a) != 2 || len(e.Tiles) != 6 ||
		a[0].Reason != drift || a[0].Before.Gutter[0] != 3 || a[0].After.Window[0] != 40 ||
		a[0].Tiles != 1 || a[1].Reason != complete || a[1].Covered != 3500 {
		t.Fatalf("bad remeasure history: %+v", a)
	}
	checkTiles(t, dir, e)
}

func TestTileConflictsAndIndependentAttempts(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		failures, attempts, selected int
	}{
		{"recovered", 1, 2, 2}, {"persistent", 3, 3, 3}, {"later-worse", 3, 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			source := gridFixture(t)
			var round, index int
			source.OnTile = func(r, i int) { round, index = r, i }
			shot := source.Shot
			source.Shot = func(ctx context.Context, g Geometry) (*image.NRGBA, error) {
				im, err := shot(ctx, g)
				if round <= tc.failures && index == 1 {
					im.SetNRGBA(12+36, 8+12, color.NRGBA{100, 100, 100, 255})
					if tc.name == "later-worse" && round > 1 {
						im.SetNRGBA(12+36, 8+13, color.NRGBA{100, 100, 100, 255})
					}
				}
				return im, err
			}
			single := &comparison.Single{Side: "before", ID: "R006", Category: "ambiguous"}
			e, err := ScanTiles(t.Context(), dir, TilePlan{Insets: fixed, Single: single}, source)
			if err != nil {
				t.Fatal(err)
			}
			a := history(t, e)
			if e.Single != single || len(a) != tc.attempts || e.Selected != tc.selected || len(e.Tiles) != 6 ||
				a[0].Conflicts != 1 || a[0].Reason != "拼接冲突" {
				t.Fatalf("unexpected selection %d: %+v", e.Selected, a)
			}
			checkTiles(t, dir, e)
			covered, conflicts, err := comparison.MeasureRegion(t.Context(), dir, e)
			if err != nil || covered != 3500 || conflicts != a[e.Selected-1].Conflicts {
				t.Fatalf("mixed attempts: %d %d %v", covered, conflicts, err)
			}
		})
	}
}

func TestTileFailureAndCancellation(t *testing.T) {
	for _, tc := range []string{"mask failed", "cancel mid-shot", "cancel retry", "unstable then recovered", "wrong viewport"} {
		t.Run(tc, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			source := gridFixture(t)
			var round, index int
			source.OnTile = func(r, i int) { round, index = r, i }
			shot := source.Shot
			fatal := errors.New("mask failed")
			source.Shot = func(ctx context.Context, g Geometry) (*image.NRGBA, error) {
				im, err := shot(ctx, g)
				if round == 1 && index == 2 {
					switch tc {
					case "mask failed":
						return im, fatal
					case "cancel mid-shot":
						cancel()
					case "cancel retry", "unstable then recovered":
						return im, ErrUnstable
					case "wrong viewport":
						return image.NewNRGBA(image.Rect(0, 0, 8, 8)), nil
					}
				}
				return im, err
			}
			if tc == "cancel retry" {
				source.OnAttempt = func(*comparison.CaptureRegion) error { cancel(); return nil }
			}
			e, err := ScanTiles(ctx, dir, TilePlan{Insets: fixed}, source)
			switch tc {
			case "unstable then recovered":
				if err != nil || e.Selected != 2 || len(e.Tiles) != 6 || history(t, e)[0].Tiles != 5 {
					t.Fatalf("not recovered: %v", err)
				}
			case "cancel retry":
				if !errors.Is(err, context.Canceled) || e == nil || len(e.Tiles) != 5 || len(history(t, e)) != 1 {
					t.Fatalf("failure record lost: %v", err)
				}
			default:
				if err == nil || e != nil || round != 1 || index != 2 || tc == "mask failed" && !errors.Is(err, fatal) ||
					tc == "cancel mid-shot" && !errors.Is(err, context.Canceled) {
					t.Fatalf("failed to stop: %v", err)
				}
			}
			checkTiles(t, dir, e)
		})
	}
}

func TestTileTruncationAndActualPosition(t *testing.T) {
	dir := t.TempDir()
	source := gridFixture(t)
	m := Measurement{W: 40, H: 30, Width: 100, Height: 80, R: 40, D: 30}
	source.Scroll = func(_ context.Context, x, y int) error { m.SX, m.SY = float64(x/5*5), float64(y); return nil }
	source.Measure = func(context.Context) (Geometry, error) { return ComposeGeometry(m) }
	source.Shot = func(context.Context, Geometry) (*image.NRGBA, error) {
		return image.NewNRGBA(image.Rect(0, 0, 40, 30)), nil
	}
	limit := 3
	p := TilePlan{Budget: &limit, MaxTiles: 2, Insets: [4]int{0, 10, 0, 0}}
	e, err := ScanTiles(t.Context(), dir, p, source)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Tiles) != 2 || e.Tiles[0].X != 0 || e.Tiles[1].X != 35 || !slices.Equal(e.Tiles[0].Clip, []int{0, 0, 40, 30}) ||
		e.Tiles[1].Scroll[0] != 35 || !slices.Contains(e.Issues, limited) || limit != 1 || len(history(t, e)) != 1 {
		t.Fatalf("bad limit handling: %+v", e)
	}
	e, err = ScanTiles(t.Context(), dir, p, source)
	if err != nil || limit != 0 || len(e.Tiles) != 1 || !slices.Contains(e.Issues, limited) {
		t.Fatalf("shared limit ignored: %v", err)
	}
	// Files from the preceding region in the same directory must remain intact.
	if files, err := os.ReadDir(dir); err != nil || len(files) != 3 {
		t.Fatal("overwrote a prior region")
	}
}

func TestTileTransparentPixelsBecomeOpaqueMask(t *testing.T) {
	dir := t.TempDir()
	source := gridFixture(t)
	shot := source.Shot
	source.Shot = func(ctx context.Context, g Geometry) (*image.NRGBA, error) {
		im, err := shot(ctx, g)
		im.SetNRGBA(12, 8, color.NRGBA{127, 20, 13, 0})
		im.SetNRGBA(13, 8, color.NRGBA{32, 30, 7, 218})
		return im, err
	}
	e, err := ScanTiles(t.Context(), dir, TilePlan{MaxTiles: 1, Insets: fixed, Virtual: true}, source)
	if err != nil || !e.Unknown || len(e.Tiles) != 1 {
		t.Fatalf("capture: %v", err)
	}
	file, err := os.Open(filepath.Join(dir, e.Tiles[0].File))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	im, err := png.Decode(file)
	if err != nil || im.Bounds() != image.Rect(0, 0, 38, 28) {
		t.Fatalf("unexpected crop: %v", err)
	}
	for x := range 2 {
		if color.NRGBAModel.Convert(im.At(x, 0)) != (color.NRGBA{255, 0, 251, 255}) {
			t.Fatal("hidden RGB reached disk")
		}
	}
}
