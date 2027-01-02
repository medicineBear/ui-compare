package edge

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/capture"
)

func TestLocalManualSelection(t *testing.T) {
	m, a := localPair(t, func(w http.ResponseWriter, r *http.Request, _ string) {
		w.Write([]byte(`<!doctype html><title>` + r.URL.Path[1:] + `</title>
		<style>section{position:fixed;left:12px;top:40px;width:200px;height:100px;background:teal}section+section{top:180px}</style>
		<section aria-label="private-label"><input value="private-field"></section>
		<section aria-label="private-label">hidden-value</section>
		<script>
		// Simulate the user's actions only on this disposable test fixture.
		let count=0;
		new MutationObserver(records=>{
		  for(const r of records)for(const n of r.addedNodes)if(n.popover==='manual') {
		    const step=++count;
		    setTimeout(()=>window.dispatchEvent(step===2?new KeyboardEvent('keydown',{key:'Escape'}):
		      new MouseEvent('click',{clientX:40,clientY:step===3?200:100,button:0})),30);
		  }
		}).observe(document.body,{childList:true})
		</script>`))
	})
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	opts := CaptureOptions{Access: a, Scope: "manual", Output: t.TempDir(), Threshold: 12,
		MaskOptions: capture.MaskOptions{DefaultMasks: true, ValueMasks: capture.ValueMasks{Rules: []string{"hidden-value"}}}}
	v, err := m.Preview(ctx, opts, nil, "", nil)
	if err != nil {
		t.Fatal("initial", err)
	}
	if v.Before.Bounds != [4]int{12, 40, 200, 100} || v.After.Bounds != v.Before.Bounds || len(v.Warnings) == 0 {
		t.Fatal("incorrect scope", v.Before, v.After)
	}
	img, err := png.Decode(bytes.NewReader(v.Image("before")))
	if err != nil || img.Bounds().Dx() != 200 {
		t.Fatal("no preview", err)
	}
	if red, green, blue, _ := img.At(10, 10).RGBA(); red != 210*257 || green != 216*257 || blue != 224*257 {
		t.Fatal("input field not redacted")
	}
	v2, err := m.Preview(ctx, opts, v, "before", nil)
	if err != nil || v2.Before != v.Before || v2.After != v.After || v2.Note == "" || v2.Revision == v.Revision {
		t.Fatal("cancel repick", err)
	}
	if _, err = m.Preview(ctx, opts, v, "after", nil); err != errSelection {
		t.Fatal("accepted stale selection", err)
	}
	v3, err := m.Preview(ctx, opts, v2, "before", nil)
	if err != nil || v3.Before.Bounds[1] != 180 || v3.Before.Revision != 2 || v3.After != v.After {
		t.Fatal("repick", err)
	}
	if entries, err := os.ReadDir(opts.Output); err != nil || len(entries) > 0 {
		t.Fatal("preview created evidence")
	}
	data, err := json.Marshal(v3)
	if err != nil || bytes.Contains(data, []byte("private-")) || bytes.Contains(data, []byte("hidden-value")) {
		t.Fatal("preview metadata privacy")
	}
	opts.Preview = v3
	result, err := m.Capture(ctx, opts, nil)
	if err != nil || result.Status != "complete" || result.Verdict != "changed" || len(result.Regions) != 1 || result.Regions[0].Key != "弹窗视口" {
		t.Fatal("manual capture", err)
	}
	confirmed := string(result.Precheck)
	for _, text := range []string{"cancelRepick", "continueWithWarnings", "repickCount", "confirmedAt"} {
		if !strings.Contains(confirmed, text) {
			t.Fatal("missing decision history", text)
		}
	}
	if strings.Contains(confirmed, "private-") || strings.Contains(confirmed, "hidden-value") || strings.Contains(confirmed, a.Review) {
		t.Fatal("private data in confirmation history")
	}
	if m.active.selection != nil {
		t.Fatal("selection retained after capture")
	}
	if _, err = m.Capture(ctx, opts, nil); err != errSelection {
		t.Fatal("reused confirmation", err)
	}
}
