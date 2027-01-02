package edge

import (
	"net/http"
	"testing"
	"time"
)

func TestLocalRegionDiscovery(t *testing.T) {
	m, access := localPair(t, func(w http.ResponseWriter, req *http.Request, other string) {
		if req.URL.Path == "/inner" {
			w.Write([]byte(`<!doctype html><style>body{margin:0}</style>
				<div style="height:60px;overflow:auto" data-region="trades"><div style="height:90px"></div></div>`))
			return
		}
		w.Write([]byte(`<!doctype html><title>` + req.URL.Path[1:] + `</title>
			<style>dialog{width:400px;height:210px}section{height:30px;overflow:auto}p{height:100px}iframe{height:70px}</style>
			<section><p></p></section>
			<dialog open aria-label="test"><iframe title="A" src="` + other + `/inner"></iframe>
			<section class="one"><p></p></section><section style="opacity:0"><p></p></section></dialog>`))
	})
	err := m.withLive(t.Context(), access, time.Minute, func(r *liveRun) error {
		if err := r.automatic("page", [2]string{}); err == nil {
			t.Fatal("page over open dialog")
		}
		if err := r.automatic("auto", [2]string{}); err != nil {
			return err
		}
		for _, page := range r.pages {
			in, err := page.discover()
			if err != nil {
				return err
			}
			skipped := 0
			for _, item := range in.items {
				if item.meta.Skip != "" {
					skipped++
					if item.meta.Skip != "当前不可见" && item.meta.Skip != "定位失败或不唯一" {
						t.Fatal("unexpected skip reason", item.meta.Skip)
					}
				}
			}
			if in.frames != 1 || len(in.items) != 3 || in.items[1].meta.Skip == "" || in.skippedRegions != skipped || in.items[2].meta.Key != "trades" || in.items[2].meta.Context[0] != "A" {
				t.Fatalf("incorrect discovery %d skipped=%d/%d / %+v", in.frames, skipped, in.skippedRegions, in.candidates())
			}
			if _, err := page.descend(in.items[2].frames); err != nil {
				return err
			}
		}
		if err := r.pages[0].doc.eval(`(document.querySelector('dialog').outerHTML=document.querySelector('dialog').outerHTML, true)`, new(bool)); err != nil {
			return err
		}
		return r.guard()
	})
	if err != errFrameChange && err != errDialog {
		t.Fatalf("detached dialog was not detected: %v", err)
	}
	if st, err := m.Do(t.Context(), "status", Request{}); err != nil || !st.Connected || st.Probe != nil {
		t.Fatalf("lost browser or retained stale authorization: %v", err)
	}
}
