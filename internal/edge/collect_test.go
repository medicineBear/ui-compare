package edge

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
	"ui-compare/internal/fixtures"
)

func TestLocalCaptureAndReplay(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("set UI_COMPARE_EDGE=1 for isolated Edge integration test")
	}
	site, err := fixtures.New(false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer site.Close()
	m, access, err := StartDemo(t.Context(), site, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	opts := CaptureOptions{Access: access, Scope: "auto", Output: t.TempDir(), Threshold: 12}
	r, err := m.Capture(t.Context(), opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "complete" || r.Verdict != "changed" || len(r.Regions) != 2 {
		for _, row := range r.Regions {
			t.Log(row.Key, row.Issues)
			for _, e := range row.Sides {
				t.Log(e.Conflicts, e.Covered, e.Total, e.Insets, string(e.Attempts))
			}
		}
		t.Fatalf("unexpected capture %v %v %v", r.Status, r.Verdict, r.Errors)
	}
	row := r.Regions[0]
	if row.Key != "Auto-R001" || row.Changed == nil || *row.Changed != 800 || !slices.Equal(row.Boxes, [][4]int{{140, 610, 40, 20}}) {
		t.Fatalf("wrong diff %+v", row)
	}
	for side, e := range row.Sides {
		if !slices.Equal(e.Size, []int{2440, 1900}) || !slices.Equal(e.Insets, []int{40, 100, 0, 0}) || e.Fixed == nil || e.Fixed.Coverage == nil || *e.Fixed.Coverage != 1 || e.Covered != e.Total || e.Conflicts != 0 || e.Selected != 1 || e.Tiles <= 1 || r.ScrollCoverage[side].Full != 1 {
			t.Fatalf("incomplete evidence %+v", e)
		}
	}
	cfg, err := capture.ReadConfig(filepath.Join(r.Dir, "scene.auto.local.json"))
	if err != nil || len(cfg.Regions) != 1 || len(cfg.Regions[0].After.Frames) != 2 {
		t.Fatalf("invalid automatic export: %v", err)
	}
	err = m.withLive(t.Context(), access, time.Minute, func(l *liveRun) error {
		for i, p := range l.pages {
			el, err := p.locateTarget(cfg.Regions[0].For(sides[i]))
			if err != nil {
				return err
			}
			g, err := el.measure()
			if err != nil {
				return err
			}
			if g.Scroll != [2]float64{} {
				t.Fatal("not restored")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	m.Shutdown()
	replay, err := comparison.Run(t.Context(), comparison.Options{Mode: "replay", Source: r.Dir, Output: t.TempDir(), Threshold: 12}, nil)
	if err != nil || !reflect.DeepEqual(r.Regions, replay.Regions) || replay.Verdict != r.Verdict || replay.Status != r.Status {
		t.Fatalf("replay differs: %v", err)
	}
}

func TestLocalCaptureGuards(t *testing.T) {
	m, a := localPair(t, func(w http.ResponseWriter, r *http.Request, other string) {
		w.Write([]byte(`<!doctype html><title>` + r.URL.Path[1:] + `</title><style>
		.grid{overflow:auto;width:210px;height:90px}.grid div{height:225px}
		</style><h3>synthetic-state</h3>
		<section class="grid" aria-label="private-label"><div>private-value</div></section>
		<div id="anchor">test</div>`))
	})
	rule := func(selector string) capture.Rule {
		target := capture.Target{Selector: selector}
		return capture.Rule{Before: target, After: target}
	}
	state := rule("h3")
	cfg := capture.Config{Scenario: "test", Before: m.active.bound[0].address, After: m.active.bound[1].address, State: &state,
		Masks: []capture.Rule{rule("#missing")}, MaskOptions: capture.MaskOptions{ValueMasks: capture.ValueMasks{Rules: []string{"private-value"}}}}
	opts := CaptureOptions{Access: a, Config: &cfg, Output: t.TempDir()}
	bad, err := m.Capture(t.Context(), opts, nil)
	if !errors.Is(err, capture.ErrMask) || bad.Verdict != "unknown" {
		t.Fatalf("no mask failure: %v", err)
	}
	matches, _ := filepath.Glob(filepath.Join(bad.Dir, "*", "*.png"))
	if len(matches) != 0 {
		t.Fatal("failed preflight wrote images")
	}
	cfg.Masks = []capture.Rule{rule("#anchor")}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cancelled, err := m.Capture(ctx, opts, func(p comparison.Progress) {
		if strings.Contains(p.Stage, "分块 2") {
			cancel()
		}
	})
	if err == nil || cancelled.Status != "cancelled" || cancelled.Verdict != "unknown" {
		t.Fatalf("expected cancelled: %v", err)
	}
	var restored bool
	if err := m.withLive(t.Context(), a, time.Minute, func(l *liveRun) error {
		return l.pages[0].doc.eval("document.querySelector('.grid').scrollTop===0 && !document.adoptedStyleSheets.length", &restored)
	}); err != nil || !restored {
		t.Fatal("failed to restore", err)
	}
	r, err := m.Capture(t.Context(), opts, nil)
	if err != nil || r.Status != "complete" {
		t.Fatalf("unexpected capture: %v %v", err, r.Errors)
	}
	for _, side := range sides {
		if s := r.ValueMasks[side]; s == nil || !slices.Equal(s.Hits, []int{1}) {
			t.Fatal("mask stats missing")
		}
	}
	err = filepath.WalkDir(r.Dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasSuffix(path, ".png") {
			return err
		}
		data, err := os.ReadFile(path)
		for _, v := range []string{"private-label", "private-value", "synthetic-state", "#anchor", ".grid"} {
			if bytes.Contains(data, []byte(v)) {
				t.Fatalf("sensitive evidence field in %s", entry.Name())
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
