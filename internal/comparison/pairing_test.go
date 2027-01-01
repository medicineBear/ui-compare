package comparison

import (
	"context"
	"encoding/json"
	"image/color"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func pairingFixture(t *testing.T) string {
	t.Helper()
	src := fixture(t, func(dir string, s *snapshot, e *region) {
		s.Regions = map[string]*region{}
		s.Planned = []string{}
		for i, id := range []string{"R006", "R007", "R008"} {
			entry := *e
			category := "ambiguous"
			if i == 2 && s.Side == "before" {
				category = "removed"
			}
			if i == 2 && s.Side == "after" {
				category = "added"
			}
			entry.Single = &Single{Side: s.Side, ID: id, Category: category}
			entry.Tiles = []tile{{File: id + ".png"}}
			key := "Single-" + s.Side + "-" + id
			s.Regions[key] = &entry
			s.Planned = append(s.Planned, key)
			fill := black
			if (s.Side == "before") == (i > 0) {
				fill = white
			}
			im := solid(4, 3, fill)
			if s.Side == "after" && i == 1 {
				im.SetRGBA(0, 0, color.RGBA{15, 0, 0, 255})
				im.SetRGBA(1, 0, color.RGBA{21, 0, 0, 255})
			}
			must(t, savePNG(filepath.Join(dir, id+".png"), im))
		}
	})
	return run(t, Options{Mode: "replay", Source: src, Threshold: 20}).Dir
}

func sourceBytes(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	must(t, filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			all[path] = read(t, path)
		}
		return nil
	}))
	return all
}

func TestPairingWorkflow(t *testing.T) {
	src := pairingFixture(t)
	original := sourceBytes(t, src)
	p, err := OpenPairSource(src)
	must(t, err)
	if p.Threshold != 20 || len(p.Items["before"]) != 3 || len(p.Items["after"]) != 3 ||
		p.Items["before"][0].ID != "R006" || p.Items["after"][2].Category != "added" {
		t.Fatal("unexpected pairing catalog")
	}
	im, partial, err := p.Preview(t.Context(), "before", 0)
	must(t, err)
	if partial || im.Bounds().Dx() != 4 || im.Bounds().Dy() != 3 {
		t.Fatal("preview did not retain dimensions")
	}
	pairs := map[string]string{"R006": "R007", "R007": "R006"}
	opts, err := p.ReplayOptions(t.TempDir(), pairs)
	must(t, err)
	// A background recomputation must use its own immutable selection.
	delete(pairs, "R006")
	result := run(t, opts)
	if result.Status != "complete" || result.ComparisonStatus != "review" || result.Verdict != "changed" ||
		result.Threshold != 20 || result.SingleCounts["added"] != 1 || result.SingleCounts["removed"] != 1 ||
		result.ScrollCoverage["before"] != (ProgressCount{Planned: 3, Full: 3}) || result.ScrollCoverage["after"] != (ProgressCount{Planned: 3, Full: 3}) {
		t.Fatal("incorrect coverage or verdict")
	}
	counts := map[string]int{}
	for _, row := range result.Regions {
		if row.Changed != nil {
			counts[row.Key] = *row.Changed
		}
	}
	if !maps.Equal(counts, map[string]int{"Manual-R006-R007": 1, "Manual-R007-R006": 0}) {
		t.Fatal(counts)
	}
	if !strings.Contains(read(t, filepath.Join(result.Dir, "report.html")), "手动配对 · 旧版 R006 ↔ 新版 R007") {
		t.Fatal("missing pair description")
	}
	next, err := OpenPairSource(result.Dir)
	must(t, err)
	if !maps.Equal(next.Original, result.ManualPairs) {
		t.Fatal("missing manual pairs")
	}
	again := run(t, Options{Mode: "replay", Source: result.Dir, Threshold: 20})
	if !reflect.DeepEqual(again.Regions, result.Regions) {
		t.Fatal("replay lost recomputed alignment")
	}
	resetOptions, err := next.ReplayOptions(t.TempDir(), map[string]string{})
	must(t, err)
	reset := run(t, resetOptions)
	if len(reset.ManualPairs) != 0 || reset.SingleCounts["ambiguous"] != 4 || len(reset.Regions) != 6 {
		t.Fatal("could not remove all pairs")
	}
	if !maps.Equal(original, sourceBytes(t, src)) {
		t.Fatal("modified the input report")
	}
}

func TestPairingRejectsInvalidEdits(t *testing.T) {
	src := pairingFixture(t)
	p, err := OpenPairSource(src)
	must(t, err)
	for _, bad := range []map[string]string{
		nil, {}, {"R006": "R006", "R007": "R006"}, {"missing": "R006"}, {"R006": "missing"},
	} {
		if _, err := p.ReplayOptions(t.TempDir(), bad); err == nil {
			t.Fatal("invalid pairing", bad)
		}
	}
	for _, tc := range []struct {
		side  string
		index int
	}{{"../before", 0}, {"after", -1}, {"before", 3}} {
		if _, _, err := p.Preview(t.Context(), tc.side, tc.index); err == nil {
			t.Fatal("accepted invalid preview")
		}
	}
	opts, err := p.ReplayOptions(filepath.Join(src, "child"), map[string]string{"R006": "R008"})
	if err == nil {
		if _, err := Run(t.Context(), opts, nil); err == nil {
			t.Fatal("accepted output inside source")
		}
	}
	if _, err := os.Stat(filepath.Join(src, "child")); !os.IsNotExist(err) {
		t.Fatal("wrote to source")
	}
	must(t, saveJSON(filepath.Join(src, "manifest.json"), map[string]any{"threshold": 22}))
	if _, err := p.ReplayOptions(t.TempDir(), map[string]string{"R006": "R008"}); err == nil {
		t.Fatal("source changed after preview")
	}
}

func TestPairingPartialAndCancelled(t *testing.T) {
	src := pairingFixture(t)
	file := filepath.Join(src, "after", "snapshot.json")
	var snap snapshot
	must(t, json.Unmarshal([]byte(read(t, file)), &snap))
	snap.Regions["Single-after-R007"].Size = []int{5, 3}
	must(t, saveJSON(file, snap))
	p, err := OpenPairSource(src)
	must(t, err)
	_, partial, err := p.Preview(t.Context(), "after", 1)
	must(t, err)
	if !partial {
		t.Fatal("partial preview reported as complete")
	}
	opts, err := p.ReplayOptions(t.TempDir(), map[string]string{"R006": "R007"})
	must(t, err)
	r := run(t, opts)
	if r.Status != "partial" || r.ScrollCoverage["after"].Full != 2 {
		t.Fatal("lost missing coverage")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := p.Preview(ctx, "after", 1); err == nil {
		t.Fatal("preview ignored cancellation")
	}
	r, err = Run(ctx, opts, nil)
	if err == nil || r.Status != "cancelled" {
		t.Fatal("recompute ignored cancellation")
	}
}

func TestPairingPrivatePreview(t *testing.T) {
	src := pairingFixture(t)
	path := filepath.Join(src, "before", "R006.png")
	must(t, os.Remove(path))
	im := solid(4, 3, white)
	im.SetRGBA(0, 0, marker)
	must(t, savePNG(path, im))
	p, err := OpenPairSource(src)
	must(t, err)
	preview, _, err := p.Preview(t.Context(), "before", 0)
	must(t, err)
	if preview.At(0, 0) != (color.RGBA{210, 216, 224, 255}) {
		t.Fatal("preview did not exclude masked pixels")
	}
	must(t, os.Remove(path))
	if err := os.Symlink("R007.png", path); err != nil {
		t.Skip("symlink not available")
	}
	if _, _, err := p.Preview(t.Context(), "before", 0); err == nil {
		t.Fatal("followed tile symlink")
	}
}

func TestPairingRejectsUntrustedSource(t *testing.T) {
	for _, bad := range []string{"link", "threshold", "manifest", "pair", "raw path", "absolute", "unknown side", "changed record"} {
		t.Run(bad, func(t *testing.T) {
			src := pairingFixture(t)
			manifest := filepath.Join(src, "manifest.json")
			switch bad {
			case "link":
				link := filepath.Join(t.TempDir(), "input")
				if os.Symlink(src, link) != nil {
					t.Skip("symlinks unavailable")
				}
				src = link
			case "threshold":
				must(t, saveJSON(manifest, map[string]any{"threshold": 256}))
			case "manifest":
				must(t, os.Remove(manifest))
			case "pair":
				must(t, saveJSON(manifest, map[string]any{"threshold": 0, "manualPairs": map[string]string{"R006": "R006", "R007": "R006"}}))
			case "changed record":
				must(t, saveJSON(filepath.Join(src, "pairings.json"), map[string]any{"pairs": map[string]string{"R006": "R006"}}))
			default:
				path := filepath.Join(src, "before", "snapshot.json")
				var s snapshot
				must(t, json.Unmarshal([]byte(read(t, path)), &s))
				entry := s.Regions["Single-before-R006"]
				switch bad {
				case "absolute":
					entry.Tiles[0].File = filepath.Join(t.TempDir(), "outside.png")
				case "raw path":
					entry.Tiles[0].File = "..\\outside.png"
				case "unknown side":
					entry.Single.Side = "after"
				}
				must(t, saveJSON(path, s))
			}
			if _, err := OpenPairSource(src); err == nil {
				t.Fatal("accepted invalid source")
			}
		})
	}
}
