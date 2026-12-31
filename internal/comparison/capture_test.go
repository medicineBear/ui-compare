package comparison

import (
	"context"
	"image"
	"path/filepath"
	"testing"
)

func TestSharedCaptureAndReplay(t *testing.T) {
	last := -1
	r, err := RunCapture(t.Context(), t.TempDir(), 12, func(p Progress) {
		if p.Percent < last {
			t.Fatal("progress went backwards")
		}
		last = p.Percent
	}, func(ctx context.Context, dir string, update func(string, int) error) error {
		for i, side := range sides {
			if err := update("保存脱敏分块", i*100); err != nil {
				return err
			}
			im := solid(12, 9, white)
			im.SetRGBA(4, 4, marker)
			if i == 1 {
				im.SetRGBA(7, 6, black)
			}
			crop := im.SubImage(image.Rect(4, 4, 8, 7))
			folder := filepath.Join(dir, side)
			if SaveTile(folder, "../bad.png", crop) == nil {
				t.Fatal("unsafe filename")
			}
			if err := SaveTile(folder, "tile.png", crop); err != nil {
				return err
			}
			e := &CaptureRegion{Size: []int{4, 3}, Tiles: []CaptureTile{{File: "tile.png", Scroll: []float64{0, 0}, Clip: []int{4, 4, 8, 7}}}}
			covered, conflicts, err := MeasureRegion(ctx, folder, e)
			if err != nil || covered != 12 || conflicts != 0 {
				t.Fatal(covered, conflicts, err)
			}
			if err := SaveSnapshot(dir, &CaptureSnapshot{Version: 1, Scenario: "test", Side: side, Regions: map[string]*CaptureRegion{"grid": e}}); err != nil {
				return err
			}
		}
		return nil
	})
	must(t, err)
	replayed := run(t, Options{Mode: "replay", Source: r.Dir, Threshold: 12})
	for _, result := range []*Result{r, replayed} {
		if result.Verdict != "changed" || result.Regions[0].Comparable != 11 || *result.Regions[0].Changed != 1 {
			t.Fatal("inconsistent masked evidence")
		}
	}
}
