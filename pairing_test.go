package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"ui-compare/internal/comparison"
)

// Construct real v1 input with two independently addressable single images per
// side. The fixture only contains flat colors and isn't embedded in the app.
func desktopPairSource(t *testing.T) string {
	t.Helper()
	output := t.TempDir()
	task, err := comparison.RunCapture(t.Context(), output, 18, nil, func(_ context.Context, dir string, _ func(string, int) error) error {
		for _, side := range []string{"before", "after"} {
			snap := &comparison.CaptureSnapshot{Version: 1, Side: side, Scenario: "local sample",
				Regions: map[string]*comparison.CaptureRegion{}}
			for i, id := range []string{"R001", "R002"} {
				im := image.NewRGBA(image.Rect(0, 0, 4, 2))
				fill := color.RGBA{240, 240, 240, 255}
				if (i == 0) != (side == "before") {
					fill = color.RGBA{14, 32, 56, 255}
				}
				for y := 0; y < 2; y++ {
					for x := 0; x < 4; x++ {
						im.SetRGBA(x, y, fill)
					}
				}
				im.SetRGBA(0, 0, color.RGBA{255, 0, 251, 255})
				file := id + "-private.png"
				if err := comparison.SaveTile(filepath.Join(dir, side), file, im); err != nil {
					return err
				}
				key := "Single-" + side + "-" + id
				snap.Planned = append(snap.Planned, key)
				snap.Regions[key] = &comparison.CaptureRegion{
					Size: []int{4, 2}, Single: &comparison.Single{Side: side, ID: id, Category: "ambiguous"},
					Tiles: []comparison.CaptureTile{{File: file}},
				}
			}
			if err := comparison.SaveSnapshot(dir, snap); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return task.Dir
}

func TestDesktopPairing(t *testing.T) {
	source, output := desktopPairSource(t), t.TempDir()
	d := newDesktopAt(t.TempDir())
	t.Cleanup(d.shutdown)
	p := d.pairing
	p.pick = func(field string) (string, error) {
		if field == "source" {
			return source, nil
		}
		if field == "output" {
			return output, nil
		}
		t.Fatalf("invalid native field %q", field)
		return "", nil
	}
	var opened string
	p.open = func(path string) error { opened = path; return nil }
	h := d.assets()
	revision := uint64(0)
	api := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/pairing"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || bytes.Contains(w.Body.Bytes(), []byte("private")) {
			t.Fatalf("unexpected response: %s %s %d", method, path, w.Code)
		}
		return w
	}
	state := func(action, before, after string, status int) pairingState {
		t.Helper()
		method, path := "POST", "/"+action
		if action == "" {
			method, path = "GET", ""
		}
		raw, err := json.Marshal(pairRequest{Revision: revision, Before: before, After: after})
		if err != nil {
			t.Fatal(err)
		}
		w := api(method, path, string(raw), status)
		var s pairingState
		if status == 200 {
			if err = json.Unmarshal(w.Body.Bytes(), &s); err != nil {
				t.Fatal(err)
			}
			revision = s.Revision
		}
		return s
	}
	preview := func(side string, index int) {
		t.Helper()
		path := "/preview/" + side + "/" + strconv.Itoa(index) + "?revision=" + strconv.FormatUint(revision, 10)
		w := api("GET", path, "", 200)
		im, err := png.Decode(w.Body)
		if err != nil || im.At(0, 0) != (color.RGBA{210, 216, 224, 255}) || w.Header().Get("X-Preview-Partial") != "false" {
			t.Fatal("preview missed exclusions")
		}
	}
	state("run", "", "", 400)
	api("POST", "/source", `{"path":"private"}`, 400)
	api("POST", "/source", `{} {}`, 400)
	api("POST", "/source", `null`, 400)
	s := state("source", "", "", 200)
	if s.Catalog == nil || s.Catalog.Threshold != 18 || len(s.Catalog.Items["before"]) != 2 || revision == 0 {
		t.Fatal("did not index the selected source")
	}
	state("output", "", "", 200)
	state("open", "", "", 400)
	state("run", "", "", 400)
	state("add", "R001", "R002", 400)
	api("GET", "/preview/after/0?revision=0", "", 400)
	api("GET", "/preview/after/2?revision=1", "", 400)
	api("GET", "/preview/other/0?revision=1", "", 400)
	for _, side := range []string{"before", "after"} {
		preview(side, 0)
		preview(side, 1)
	}
	s = state("add", "R001", "R002", 200)
	if !s.Dirty || s.Pairs["R001"] != "R002" {
		t.Fatal("missing draft")
	}
	state("add", "R001", "R001", 400)
	state("add", "R002", "R002", 400)
	state("remove", "R001", "R001", 409)
	s = state("remove", "R001", "R002", 200)
	if s.Dirty {
		t.Fatal("no edit should remain")
	}
	state("add", "R002", "R001", 200)
	if state("reset", "", "", 200).Dirty {
		t.Fatal("reset did not restore initial mapping")
	}
	state("add", "R001", "R002", 200)
	state("add", "R002", "R001", 200)
	api("POST", "/run", `{"revision":1,"runName":"../bad"}`, 400)
	const named = `{"revision":1,"runName":"重算 01","autoOpen":true}`
	api("POST", "/run", named, 200)
	<-p.done
	s = state("", "", "", 200)
	if s.Running || s.Result == nil || s.Result.Verdict != "no_change" || s.Result.Comparable != 14 || s.Threshold != 18 {
		t.Fatalf("invalid recomputation: %+v", s)
	}
	if opened != filepath.Join(output, "重算 01", "report.html") {
		t.Fatal("did not automatically open the named recomputation")
	}
	api("POST", "/run", named, 400)
	opened = ""
	state("open", "", "", 200)
	if opened != s.Result.Report || filepath.Dir(filepath.Dir(opened)) != output {
		t.Fatal("opened a foreign report")
	}
	if _, err := os.Stat(filepath.Join(source, "pairings.json")); !os.IsNotExist(err) {
		t.Fatal("wrote pairings into original task")
	}
	source = filepath.Dir(opened)
	s = state("source", "", "", 200)
	if s.Dirty || len(s.Pairs) != 2 || s.Result != nil {
		t.Fatal("could not reopen manually paired report")
	}
	api("POST", "/reset", `{"revision":1}`, 409)
	api("GET", "/preview/before/0?revision=1", "", 400)
	state("remove", "R001", "R002", 200)
	state("remove", "R002", "R001", 200)
	state("add", "R001", "R002", 400)
	opened = ""
	state("run", "", "", 200)
	<-p.done
	s = state("", "", "", 200)
	if opened != "" || s.Result == nil || filepath.Dir(s.Result.Report) == source {
		t.Fatal("unexpected automatic open or reused source")
	}
	if s.Result == nil || s.Result.ComparisonStatus != "review" || s.Result.Verdict != "unknown" || len(s.Pairs) != 0 {
		t.Fatal("clearing pairs did not preserve unpaired evidence")
	}
}
