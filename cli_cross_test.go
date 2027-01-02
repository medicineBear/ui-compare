package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
)

func TestLocalCLIBusyCancel(t *testing.T) {
	localCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	busy := make(chan struct{}, 2)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/busy" {
			select {
			case busy <- struct{}{}:
			default:
			}
			return
		}
		fmt.Fprint(w, `<!doctype html><script>setTimeout(()=>{fetch("/busy");const start=Date.now();while(Date.now()-start<2500){}},300)</script>`)
	}))
	defer site.Close()
	scene := fmt.Sprintf(`{"scenario":"busy","before":"%s/before","after":"%s/after"}`, site.URL, site.URL)
	if err := os.WriteFile("scene.json", []byte(scene), 0600); err != nil {
		t.Fatal(err)
	}
	in, w := io.Pipe()
	defer in.Close()
	defer w.Close()
	go func() {
		for range 2 {
			select {
			case <-busy:
			case <-ctx.Done():
				return
			}
		}
		// Let the login prompt complete, then cancel while Edge is busy.
		if _, err := io.WriteString(w, "\n"); err == nil {
			time.AfterFunc(150*time.Millisecond, cancel)
		}
	}()
	var out bytes.Buffer
	code := runLiveCLI(ctx, []string{"capture", "scene.json"}, in, &out, &out)
	dir := liveRunDir(t, "output")
	r := liveResult(t, dir)
	if code != 130 || r.Status != "cancelled" || r.Verdict != "unknown" || !strings.Contains(out.String(), "操作者取消") {
		t.Fatalf("unexpected interrupt %d %s", code, out.String())
	}
	assertNoShots(t, dir)
}

// Use headed, independent browsers and a real site boundary. Fractional
// heading margins deliberately put both the iframe and its grid off-pixel.
func TestLocalCLICrossFrame(t *testing.T) {
	localCLI(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<!doctype html><title>synthetic</title><h3>redacted</h3>")
		if strings.HasPrefix(r.URL.Path, "/inner") {
			patch := "blue"
			if strings.HasSuffix(r.URL.Path, "after") {
				patch = "red"
			}
			fmt.Fprintf(w, `<div id="secret-grid" aria-label="private-label" style="width:280px;height:145px;overflow:auto"><main style="height:390px">
			<div style="height:30px;width:30px;background:%s"></div>
			<div data-private style="margin-top:20px;width:30px;height:20px;background:lime"></div></main></div>`, patch)
			return
		}
		host := strings.Replace(r.Host, "127.0.0.1", "localhost", 1)
		fmt.Fprintf(w, `<iframe title="private-title" style="display:block;border:0;width:480px;height:390px" src="http://%s/inner%s?secret-token"></iframe><iframe hidden></iframe><iframe></iframe>`, host, r.URL.Path)
	}))
	defer site.Close()
	cross := strings.Replace(site.URL, "127.0.0.1", "localhost", 1)
	scene := fmt.Sprintf(`{"scenario":"test","before":"%s/before","after":"%s/after","allow":[%q],"defaultMasks":true,"masks":[{"selector":"h3"}]}`, site.URL, site.URL, cross)
	if err := os.WriteFile("scene.json", []byte(scene), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		root := t.TempDir()
		code := runLiveCLI(ctx, append(args, "--output", root), &loginInput{Reader: strings.NewReader("\ny\nYES\n")}, &out, &out)
		if code != 0 || !strings.Contains(out.String(), "框架来源") {
			t.Fatalf("code %d %s", code, out.String())
		}
		return liveRunDir(t, root)
	}
	dir := run(t, "discover", "--config", "scene.json")
	assertNoShots(t, dir)
	sceneFile := filepath.Join(dir, "scene.auto.local.json")
	cfg, err := capture.ReadConfig(sceneFile)
	if err != nil || len(cfg.Regions) != 1 {
		t.Fatal("missing pair", err)
	}
	t.Run("inventory", func(t *testing.T) { checkDiscovery(t, dir, cfg) })
	for _, mode := range []string{"reuse", "auto"} {
		t.Run(mode, func(t *testing.T) {
			args := []string{"capture", sceneFile}
			if mode == "auto" {
				args = []string{"capture", "scene.json", "--auto"}
			}
			output := run(t, args...)
			result := liveResult(t, output)
			if result.Status != "complete" || len(result.Regions) != 2 {
				t.Fatalf("%s %v", result.Status, result.Errors)
			}
			for _, row := range result.Regions {
				if row.Changed == nil || *row.Changed != 900 {
					t.Errorf("lost edge pixels in %s: %v", row.Key, row.Boxes)
				}
			}
			for _, side := range []string{"before", "after"} {
				checkMaskedPixels(t, filepath.Join(output, side))
			}
		})
	}
}

func checkMaskedPixels(t *testing.T, dir string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "snapshot.json"))
	var snap comparison.CaptureSnapshot
	if err != nil || json.Unmarshal(data, &snap) != nil {
		t.Fatal("invalid snapshot")
	}
	for key, region := range snap.Regions {
		f, err := os.Open(filepath.Join(dir, region.Tiles[0].File))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		// Browser color management can turn CSS blue into (0,0,245).
		// The mask itself is applied after decoding and must be exact.
		marker := color.NRGBA{R: 255, B: 251, A: 255}
		startX, startY := -1, -1
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				pixel := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				red, blue := pixel.R, pixel.B
				if snap.Side == "after" {
					red, blue = blue, red
				}
				if blue > 200 && red < 90 && pixel.G < 90 && startX < 0 {
					startX, startY = x, y
				}
				if pixel.G > 200 && pixel.R < 140 && pixel.B < 140 {
					t.Fatal("unmasked private area")
				}
			}
		}
		if startX < 0 || key != "初始视口" && (startX != 0 || startY != 0) {
			t.Fatalf("unexpected patch origin %s (%d,%d) first pixel %v", key, startX, startY, img.At(0, 0))
		}
		if key == "初始视口" && color.NRGBAModel.Convert(img.At(20, 25)) != marker {
			t.Fatal("missing required heading redaction")
		}
		for y := 50; y < 70; y++ {
			for x := 0; x < 30; x++ {
				if color.NRGBAModel.Convert(img.At(startX+x, startY+y)) != marker {
					t.Fatal("missing child frame redaction", key)
				}
			}
		}
	}
}

func checkDiscovery(t *testing.T, dir string, cfg *capture.Config) {
	data, err := os.ReadFile(filepath.Join(dir, "discovery.json"))
	type discoveryFrame struct {
		Frame, Depth, ScrollCount, ScrollCandidates int
		Parent                                      *int
		Status, Reason                              string
		Visible                                     bool
		Frames                                      []string
	}
	type discoveryRegion struct {
		ID               string
		Frame            int
		Kind, Axes       string
		Selector         string
		Frames           []string
		Extent, Viewport [2]int
		Insets           [4]int
		Framed, Virtual  bool
		Visible          bool
		Skip             string
	}
	type discoverySide struct {
		Frames                       []discoveryFrame
		Regions                      []discoveryRegion
		SkippedCount, SkippedRegions int
	}
	var inventory struct {
		Version       int
		IssueCount    int
		Before, After discoverySide
	}
	if err != nil || json.Unmarshal(data, &inventory) != nil || inventory.Version != 1 || inventory.IssueCount != 0 {
		t.Fatal("invalid discovery file")
	}
	for _, text := range []string{"private-title", "private-label", "secret-grid", "secret-token", "localhost", "127.0.0.1"} {
		if bytes.Contains(data, []byte(text)) {
			t.Fatal("private discovery fields exposed")
		}
	}
	for side, in := range map[string]discoverySide{"before": inventory.Before, "after": inventory.After} {
		if len(in.Frames) != 4 || len(in.Regions) != 1 || in.SkippedCount != 2 || in.SkippedRegions != 0 {
			t.Fatalf("expected four frames, one region and two skipped: %d %d %d %d", len(in.Frames), len(in.Regions), in.SkippedCount, in.SkippedRegions)
		}
		region := in.Regions[0]
		target := cfg.Regions[0].For(side)
		if region.ID != "R001" || region.Kind != "element" || !strings.Contains(region.Axes, "y") || !region.Framed || !region.Visible || region.Virtual || region.Insets != [4]int{} || region.Skip != "" ||
			region.Viewport[0] <= 0 || region.Viewport[0] > 280 || region.Extent != [2]int{region.Viewport[0], 390} || len(region.Frames) != 1 || region.Frames[0] != target.Frames[0] || region.Selector == "" || region.Selector != target.Selector {
			t.Fatalf("missing metadata %+v selector valid=%v", region, region.Selector == target.Selector)
		}
		skipped := 0
		for _, f := range in.Frames {
			if f.ScrollCandidates != f.ScrollCount {
				t.Fatal("scroll candidate count mismatch")
			}
			if f.Frame == 0 {
				if f.Parent != nil || f.Frames == nil || len(f.Frames) != 0 || f.Status != "ok" || !f.Visible || f.Depth != 0 || f.ScrollCount != 0 {
					t.Fatal("invalid root")
				}
				continue
			}
			if f.Parent == nil || *f.Parent != 0 || len(f.Frames) != 1 || f.Depth != 1 {
				t.Fatal("missing parent path")
			}
			if f.Frame == region.Frame {
				if f.Status != "ok" || !f.Visible || f.ScrollCount != 1 || f.ScrollCandidates != 1 || f.Frames[0] != region.Frames[0] {
					t.Fatal("active frame mismatch")
				}
			} else if f.Status == "skipped" && (f.Reason == "隐藏或零尺寸" || f.Reason == "无 src 的空白文档") {
				if f.Reason == "隐藏或零尺寸" && f.Visible || f.ScrollCount != 0 || f.ScrollCandidates != 0 {
					t.Fatal("invalid skipped frame", f)
				}
				skipped++
			} else {
				t.Fatalf("unexpected frame %+v", f)
			}
		}
		if skipped != 2 {
			t.Fatal("missing skipped frames")
		}
	}
}
