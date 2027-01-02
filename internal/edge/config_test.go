package edge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
)

// Only localPair supplies the addresses. No URL from a scenario is opened.
func localConfig(t *testing.T, m *Manager, fields string) *capture.Config {
	t.Helper()
	data := fmt.Sprintf(`{"scenario":"configured","before":%q,"after":%q,%s}`,
		m.active.bound[0].address, m.active.bound[1].address, fields)
	file := filepath.Join(t.TempDir(), "scene.local.json")
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := capture.ReadConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestLocalConfiguredCapture(t *testing.T) {
	m, access := localPair(t, func(w http.ResponseWriter, req *http.Request, other string) {
		if req.URL.Path == "/inner" {
			w.Write([]byte(`<!doctype html><style>body{margin:0}section{width:100px;height:60px;overflow:auto}article{height:180px}</style>
				<section><article>synthetic-42</article></section>`))
			return
		}
		side := req.URL.Path[1:]
		w.Write([]byte(`<!doctype html><title>` + side + `</title>
			<style>body{margin:0}header{display:flex}iframe{display:block;border:0}</style>
			<header><canvas id="chart" width="40" height="40"></canvas><img data-private><canvas width="40" height="40"></canvas><img></header>
			<div id="panel"></div>
			<script>
			for(const canvas of document.querySelectorAll("canvas")){
				const ctx=canvas.getContext("2d");ctx.fillStyle="red";ctx.fillRect(0,0,40,40);
			}
			for(const img of document.images)img.src=document.querySelector("#chart").toDataURL();
			document.querySelector('#panel').attachShadow({mode:"open"}).innerHTML=
			'<b class="record">test-record</b><iframe class="` + side + `" src="` + other + `/inner"></iframe>'</script>`))
	})
	origin := strings.Replace(m.active.bound[0].tab.Origin, "127.0.0.1", "localhost", 1)
	cfg := localConfig(t, m, fmt.Sprintf(`"allow":[%q],"scope":"page","state":{"selector":".record"},
		"ignoreTime":"seconds","defaultMasks":true,"valueMasks":{"rules":["synthetic-{数字}"]},"masks":[{"selector":"#chart"}],
		"maxTiles":1,"regions":[],"bindings":{"R001":"R002"},"pending":[
		{"side":"before","id":"R001","category":"ambiguous","target":{"frames":[".before"],"selector":"section","insets":[2,0,0,0]}},
		{"side":"after","id":"R002","category":"ambiguous","target":{"frames":["#panel >> css=.after"],"selector":"section","insets":[2,0,0,0]}}]`, origin))
	opts := CaptureOptions{Access: access, Config: cfg, Output: t.TempDir()}
	for _, change := range []func(*capture.Config){
		func(c *capture.Config) { c.Before += "?k=private" },
		func(c *capture.Config) { c.Allow = nil },
		func(c *capture.Config) {
			c.Masks = []capture.Rule{{Before: capture.Target{Selector: "#chart"}, After: capture.Target{Selector: ".missing"}}}
		},
	} {
		bad := *cfg
		change(&bad)
		opts.Config = &bad
		r, err := m.Capture(t.Context(), opts, nil)
		if err == nil || r == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("unsafe configuration did not stop capture")
		}
		if files, _ := filepath.Glob(filepath.Join(r.Dir, "*", "*.png")); len(files) != 0 {
			t.Fatal("invalid target, origin or mask produced screenshots")
		}
	}
	opts.Config = cfg
	r, err := m.Capture(t.Context(), opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Scenario != "configured" || r.IgnoreTime != "seconds" || len(r.Regions) != 2 || r.Status != "partial" {
		t.Fatal("configured selection or tile limit lost")
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "discovery.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected automatic discovery")
	}
	for _, side := range sides {
		row := r.Regions[0]
		item := row.Sides[side]
		if row.Key != "Manual-R001" || item == nil || item.Tiles != 1 || !slices.Equal(item.Insets, []int{2, 0, 0, 0}) {
			t.Fatal("binding, fixed edge or per-round tile limit ignored")
		}
		if stats := r.ValueMasks[side]; stats == nil || !slices.Equal(stats.Hits, []int{1}) {
			t.Fatal("configured text rule was not used")
		}
		f, err := os.Open(filepath.Join(r.Dir, side, "viewport.png"))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range []int{10, 50, 90, 130} {
			want := color.NRGBA{255, 0, 0, 255}
			if x < 80 {
				want = color.NRGBA{255, 0, 251, 255}
			}
			if color.NRGBAModel.Convert(img.At(x, 10)) != want {
				t.Fatalf("unexpected canvas/image protection at x=%d", x)
			}
		}
		data, err := os.ReadFile(filepath.Join(r.Dir, side, "snapshot.json"))
		if err != nil || !json.Valid(data) || bytes.Contains(data, []byte("synthetic-")) || bytes.Contains(data, []byte("test-record")) || bytes.Contains(data, []byte(".record")) || bytes.Contains(data, []byte(origin)) {
			t.Fatal("snapshot missing or contains private configuration")
		}
	}
}

func TestLocalConfiguredAnchors(t *testing.T) {
	for _, mask := range []bool{false, true} {
		t.Run(fmt.Sprintf("mask=%t", mask), func(t *testing.T) {
			m, access := localPair(t, func(w http.ResponseWriter, req *http.Request, _ string) {
				w.Write([]byte(`<!doctype html><title>` + req.URL.Path[1:] + `</title><b class="state">same</b>
					<iframe class="owner" srcdoc="<span>sample</span>"></iframe>`))
			})
			cfg := localConfig(t, m, `"state":{"selector":".state"},"masks":[{"frames":[".owner"],"selector":"span"}]`)
			name, want := "state", errState
			if mask {
				name, want = "owner", capture.ErrMask
			}
			err := m.withLive(t.Context(), access, time.Minute, func(r *liveRun) error {
				c := collection{liveRun: r, config: *cfg}
				if err := c.preflight(); err != nil {
					return err
				}
				// The original element, document and text remain intact.
				if err := r.pages[0].doc.value("", `function(name){document.body.className=name; return true}`, nil, name); err != nil {
					return err
				}
				return c.guard()
			})
			if !errors.Is(err, want) {
				t.Fatalf("ambiguous anchor remained valid: %v", err)
			}
		})
	}
}

func TestLocalConfigDiscoveredScope(t *testing.T) {
	for _, scope := range []string{"page", "dialog"} {
		t.Run(scope, func(t *testing.T) {
			m, access := localPair(t, func(w http.ResponseWriter, req *http.Request, _ string) {
				w.Write([]byte(`<!doctype html><title>` + req.URL.Path[1:] + `</title><section style="height:40px;overflow:auto"><div style="height:90px">sample</div></section>`))
				if scope == "dialog" {
					w.Write([]byte(`<dialog open>sample</dialog>`))
				}
			})
			cfg := localConfig(t, m, `"scope":"auto","regions":[]`)
			opts := CaptureOptions{Access: access, Config: cfg, Output: t.TempDir()}
			if scope == "page" {
				only, err := m.Capture(t.Context(), opts, nil)
				if err != nil || only.Status != "partial" || len(only.Regions) != 1 || only.Regions[0].Key != "初始视口" {
					t.Fatal("explicit empty regions must limit capture to the viewport")
				}
				opts.Auto = true
			} else {
				opts.Config = localConfig(t, m, `"scope":"auto"`)
			}
			r, err := m.Capture(t.Context(), opts, nil)
			if err != nil {
				t.Fatal(err)
			}
			saved, err := capture.ReadConfig(filepath.Join(r.Dir, "scene.auto.local.json"))
			if err != nil || saved.Scope != scope || saved.Regions == nil || opts.Config.Scope != "auto" || len(opts.Config.Regions) != 0 {
				t.Fatal("discovery did not retain resolved scope or changed input")
			}
			if scope == "page" && len(saved.Regions) != 1 || scope == "dialog" && len(saved.Regions) != 0 {
				t.Fatal("automatic discovery ignored scope or did not replace regions")
			}
			if scope == "dialog" {
				if err := m.withLive(t.Context(), access, time.Minute, func(r *liveRun) error {
					for _, p := range r.pages {
						if err := p.doc.eval(`(document.querySelector('dialog').close(), true)`, new(bool)); err != nil {
							return err
						}
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				if _, err := m.Capture(t.Context(), CaptureOptions{Access: access, Config: saved, Output: t.TempDir()}, nil); err == nil {
					t.Fatal("saved dialog silently switched to page")
				}
			}
		})
	}
}

func TestLocalConfiguredCancelRestores(t *testing.T) {
	m, access := localPair(t, func(w http.ResponseWriter, req *http.Request, _ string) {
		w.Write([]byte(`<!doctype html><title>` + req.URL.Path[1:] + `</title><style>
		.grid{overflow:auto;width:210px;height:90px}.grid div{height:225px}
		</style><section class="grid" aria-label="private-label"><div>private-value</div></section>`))
	})
	cfg := localConfig(t, m, `"scope":"page","regions":[{"key":"Configured","selector":".grid"}]`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cancelled, err := m.Capture(ctx, CaptureOptions{Access: access, Config: cfg, Output: t.TempDir()}, func(p comparison.Progress) {
		if strings.Contains(p.Stage, "分块 2") {
			cancel()
		}
	})
	if err == nil || cancelled == nil || cancelled.Status != "cancelled" || cancelled.Verdict != "unknown" {
		t.Fatalf("expected cancelled configured capture: %v", err)
	}
	var restored bool
	if err := m.withLive(t.Context(), access, time.Minute, func(l *liveRun) error {
		return l.pages[0].doc.eval("document.querySelector('.grid').scrollTop===0 && !document.adoptedStyleSheets.length", &restored)
	}); err != nil || !restored {
		t.Fatal("configured capture did not restore scroll and styles", err)
	}
}
