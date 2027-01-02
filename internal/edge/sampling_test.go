package edge

import (
	"context"
	"errors"
	"image"
	"image/color"
	"net/http"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/capture"
)

func TestLocalMaskedSampling(t *testing.T) {
	m, a := localPair(t, func(w http.ResponseWriter, req *http.Request, other string) {
		if req.URL.Path == "/inner" {
			w.Write([]byte(`<!doctype html><body style="margin:0"><div data-private style="width:30px;height:24px;background:red">x</div>`))
			return
		}
		w.Write([]byte(`<!doctype html><title>` + strings.TrimPrefix(req.URL.Path, "/") + `</title>
 <style>body{margin:0;height:2000px}input{position:absolute;left:0;top:0;width:80px;height:28px}iframe{position:absolute;left:100px;top:70px;border:0;width:120px;height:90px}</style>
 <input value="sample"><iframe src="` + other + `/inner"></iframe>
 <div id="code" style="position:absolute;top:200px">sample-42</div>
 <div style="position:absolute;top:240px">2026-10-10 08:20:30</div>
 <div style="position:absolute;top:650px;width:40px;height:40px;background:#114488"></div>`))
	})
	opts := capture.MaskOptions{IgnoreTime: "time", DefaultMasks: true, ValueMasks: capture.ValueMasks{Dates: true, Rules: []string{"sample-{数字}"}}}
	err := m.withLive(t.Context(), a, time.Minute, func(r *liveRun) error {
		page := r.pages[0]
		if err := page.activate(); err != nil {
			return err
		}
		clip := image.Rect(0, 0, r.env.Width, r.env.Height)
		err := r.preserve(func() error {
			page.doc.required = []string{"#missing"}
			if img, _, err := page.stable(opts, clip, nil); !errors.Is(err, capture.ErrMask) || img != nil {
				t.Fatal("missing required mask did not stop capture", err)
			}
			page.doc.required = nil
			off := opts
			off.DefaultMasks = false
			img, offHits, err := page.stable(off, clip, nil)
			if err != nil {
				return err
			}
			for _, pos := range []image.Point{{10, 10}, {105, 75}} {
				if img.NRGBAAt(pos.X, pos.Y) == (color.NRGBA{255, 0, 251, 255}) {
					t.Fatal("default mask applied while disabled", pos)
				}
			}
			if stats := off.Stats(offHits); stats == nil || len(stats.Hits) != 2 {
				t.Fatalf("rules stopped matching with default masks off %+v", stats)
			}
			img, hits, err := page.stable(opts, clip, nil)
			if err != nil {
				return err
			}
			for _, pos := range []image.Point{{10, 10}, {105, 75}} {
				if img.NRGBAAt(pos.X, pos.Y) != (color.NRGBA{255, 0, 251, 255}) {
					t.Fatal("unmasked input or child", pos)
				}
			}
			if stats := opts.Stats(hits); stats == nil || len(stats.Hits) != 2 {
				t.Fatalf("missed mask rules %+v", stats)
			}
			if err = page.doc.eval("(scrollTo(0,600),true)", new(bool)); err != nil {
				return err
			}
			img, _, err = page.stable(opts, clip, nil)
			if err != nil {
				return err
			}
			if img.NRGBAAt(10, 60) != (color.NRGBA{17, 68, 136, 255}) {
				t.Fatalf("incorrect scrolled CSS coordinates %v", img.NRGBAAt(10, 60))
			}
			return context.Canceled
		})
		if !errors.Is(err, context.Canceled) {
			return err
		}
		var restored bool
		if err := page.doc.eval("scrollY===0 && document.adoptedStyleSheets.length===0", &restored); err != nil {
			return err
		}
		if !restored {
			t.Fatal("lost scroll or style on cancellation")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
