package edge

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/capture"
)

func TestDialogDiagnosisSanitize(t *testing.T) {
	list := dialogList{Count: 1, Items: []dialogCandidate{{
		Tag: "x-order-secret", Reason: "dialog[open]", Width: 500, Height: 360, Frames: 2, HasTitle: true,
	}}}
	if err := list.sanitize(); err != nil {
		t.Fatal(err)
	}
	if list.Items[0].Tag != "其他元素" || list.Items[0].Width != 500 || !list.Items[0].HasTitle {
		t.Fatal("unexpected sanitized candidate", list.Items[0])
	}
	for tag, want := range map[string]string{
		"dialog": "dialog", "div": "div", "x-secret": "其他元素", "a": "其他元素", "": "其他元素",
	} {
		if got := safeElementTag(tag); got != want {
			t.Errorf("tag %q got %q want %q", tag, got, want)
		}
	}
	// Counts above five retain only the first five items.
	many := dialogList{Count: 7, Items: slices.Repeat([]dialogCandidate{{
		Tag: "div", Reason: "role=dialog", Width: 300, Height: 200,
	}}, 5)}
	if err := many.sanitize(); err != nil {
		t.Fatal(err)
	}
	empty := dialogList{}
	if err := empty.sanitize(); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]dialogList{
		"negative count": {Count: -1},
		"too few items":  {Count: 2, Items: []dialogCandidate{{Tag: "div", Reason: "role=dialog"}}},
		"too many items": {Count: 1, Items: []dialogCandidate{
			{Tag: "div", Reason: "role=dialog"}, {Tag: "div", Reason: "role=dialog"},
		}},
		"bad reason": {Count: 1, Items: []dialogCandidate{{Tag: "div", Reason: "手动点选"}}},
		"bad width":  {Count: 1, Items: []dialogCandidate{{Tag: "div", Reason: "role=dialog", Width: -1}}},
		"bad height": {Count: 1, Items: []dialogCandidate{{Tag: "div", Reason: "role=dialog", Height: -1}}},
		"bad frames": {Count: 1, Items: []dialogCandidate{{Tag: "div", Reason: "role=dialog", Frames: -1}}},
	} {
		if err := bad.sanitize(); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	diagnosis := DialogDiagnosis{
		Before: list, After: empty, At: 123, Mismatch: "只有旧版识别到弹窗，请在两侧打开对应画面",
	}
	data, err := json.Marshal(diagnosis)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"x-order-secret", "label", "订单详情", "aria-label"} {
		if strings.Contains(string(data), marker) {
			t.Fatal("diagnosis leaked private field", marker)
		}
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	before, _ := decoded["before"].(map[string]any)
	items, _ := before["items"].([]any)
	item, _ := items[0].(map[string]any)
	if _, ok := item["hasTitle"]; !ok {
		t.Fatal("missing hasTitle")
	}
	for _, key := range []string{"label", "title", "text"} {
		if _, ok := item[key]; ok {
			t.Fatal("unexpected private key", key)
		}
	}
}

func fakeDiagnosis(t *testing.T, diagnosis func(string) any) (*Manager, Request) {
	t.Helper()
	f := &fakeBrowser{diagnosis: diagnosis}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	m := New()
	t.Cleanup(m.Shutdown)
	st, err := m.Do(t.Context(), "connect", Request{Confirmed: true, Port: server.Listener.Addr().(*net.TCPAddr).Port})
	if err != nil {
		t.Fatal(err)
	}
	return m, Request{Pair: Pair{st.Tabs[0].Key, st.Tabs[1].Key}}
}

func TestDialogDiagnosisAPI(t *testing.T) {
	secret := "机密业务标题"
	diagnosis := func(sid string) any {
		if sid != "session-A" {
			return map[string]any{"count": 0, "items": []any{}}
		}
		return map[string]any{
			"count": 2, "label": secret,
			"items": []any{
				map[string]any{
					"tag": "dialog", "reason": "dialog[open]", "width": 480, "height": 320,
					"frames": 1, "hasTitle": true, "label": secret,
				},
				map[string]any{
					"tag": "x-order-9988", "reason": "aria-modal=true", "width": 300, "height": 200,
					"frames": 0, "hasTitle": false, "text": secret,
				},
			},
		}
	}
	m, req := fakeDiagnosis(t, diagnosis)
	if _, err := m.Do(t.Context(), "diagnose", req); err == nil {
		t.Fatal("diagnosed without binding")
	}
	if _, err := m.Do(t.Context(), "bind", req); err != nil {
		t.Fatal(err)
	}
	st, err := m.Do(t.Context(), "diagnose", Request{Pair: Pair{req.After, req.Before}})
	if err == nil || st.Diagnosis != nil {
		t.Fatal("accepted reversed pair")
	}
	st, err = m.Do(t.Context(), "diagnose", req)
	if err != nil || st.Diagnosis == nil {
		t.Fatal("diagnose failed", err)
	}
	d := st.Diagnosis
	if d.At <= 0 || d.Mismatch != "" || d.Before.Count != 2 || len(d.Before.Items) != 2 || d.After.Count != 0 {
		t.Fatalf("unexpected diagnosis %#v", d)
	}
	first := d.Before.Items[0]
	if first.Tag != "dialog" || first.Reason != "dialog[open]" || first.Width != 480 || first.Height != 320 ||
		first.Frames != 1 || !first.HasTitle {
		t.Fatalf("unexpected first candidate %#v", first)
	}
	if second := d.Before.Items[1]; second.Tag != "其他元素" || second.HasTitle {
		t.Fatalf("unexpected second candidate %#v", second)
	}
	data, _ := json.Marshal(st)
	for _, marker := range []string{secret, "x-order-9988", `"label"`, `"text"`} {
		if strings.Contains(string(data), marker) {
			t.Fatal("state leaked private diagnosis field", marker)
		}
	}
	if status, err := m.Do(t.Context(), "status", Request{}); err != nil || status.Diagnosis == nil {
		t.Fatal("status dropped diagnosis")
	}
	if _, err := m.Do(t.Context(), "unbind", Request{}); err != nil {
		t.Fatal(err)
	}
	if st, _ := m.Do(t.Context(), "status", Request{}); st.Diagnosis != nil {
		t.Fatal("diagnosis survived unbind")
	}
}

func TestDialogDiagnosisRejectsInvalidList(t *testing.T) {
	m, req := fakeDiagnosis(t, func(string) any {
		return map[string]any{
			"count": 2,
			"items": []any{map[string]any{
				"tag": "div", "reason": "role=dialog", "width": 300, "height": 200, "frames": 0, "hasTitle": false,
			}},
		}
	})
	if _, err := m.Do(t.Context(), "bind", req); err != nil {
		t.Fatal(err)
	}
	st, err := m.Do(t.Context(), "diagnose", req)
	if err != errDiagnosis || st.Diagnosis != nil {
		t.Fatalf("invalid list accepted: %v %#v", err, st.Diagnosis)
	}
}

func TestLocalDialogDiagnosis(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("set UI_COMPARE_EDGE=1 for isolated Edge integration test")
	}
	m, a := localPair(t, func(w http.ResponseWriter, r *http.Request, _ string) {
		w.Write([]byte(`<!doctype html><title>` + r.URL.Path[1:] + `</title><body></body>`))
	})
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	set := func(side, html string) {
		t.Helper()
		i := 0
		if side == "after" {
			i = 1
		}
		d := m.active.bound[i]
		value, _ := json.Marshal(html)
		if err := m.active.call(ctx, d.sessionID, "Runtime.evaluate",
			map[string]any{"expression": "document.body.innerHTML=" + string(value), "returnByValue": true}, nil); err != nil {
			t.Fatal(err)
		}
	}
	diagnose := func() (*DialogDiagnosis, string) {
		t.Helper()
		st, err := m.Do(ctx, "diagnose", Request{Pair: a.Pair})
		if err != nil || st.Diagnosis == nil {
			t.Fatalf("diagnose failed: %v", err)
		}
		data, _ := json.Marshal(st)
		return st.Diagnosis, string(data)
	}
	captureMismatch := func(want string) (*DialogDiagnosis, string) {
		t.Helper()
		out := t.TempDir()
		_, err := m.Capture(ctx, CaptureOptions{
			Access: a, Scope: "auto", Output: out, Threshold: 12,
			MaskOptions: capture.MaskOptions{ValueMasks: capture.ValueMasks{Rules: []string{}}},
		}, nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected mismatch %q, got %v", want, err)
		}
		st, statusErr := m.Do(ctx, "status", Request{})
		if statusErr != nil || st.Diagnosis == nil {
			t.Fatalf("missing saved diagnosis: %v", statusErr)
		}
		if st.Diagnosis.Mismatch != err.Error() {
			t.Fatalf("mismatch %q does not match diagnosis %q", err.Error(), st.Diagnosis.Mismatch)
		}
		if walkErr := filepath.WalkDir(out, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !entry.IsDir() && strings.EqualFold(filepath.Ext(path), ".png") {
				t.Fatalf("mismatch diagnosis wrote screenshot %s", path)
			}
			return nil
		}); walkErr != nil {
			t.Fatal(walkErr)
		}
		data, _ := json.Marshal(st)
		for _, marker := range []string{"机密", "私有", "订单标题"} {
			if strings.Contains(string(data), marker) || strings.Contains(err.Error(), marker) {
				t.Fatal("diagnosis exposed title", marker)
			}
		}
		return st.Diagnosis, string(data)
	}
	box := func(w, h int) string {
		return fmt.Sprintf(` style="position:fixed;left:20px;top:30px;padding:0;border:0;box-sizing:border-box;display:block;width:%dpx;height:%dpx"`, w, h)
	}

	// No standard dialog on either side.
	set("before", `<main style="width:600px;height:400px">主页面</main>`)
	set("after", `<main style="width:600px;height:400px">主页面</main>`)
	d, _ := diagnose()
	if d.Before.Count != 0 || len(d.Before.Items) != 0 || d.After.Count != 0 || len(d.After.Items) != 0 || d.Mismatch != "" {
		t.Fatalf("unexpected empty diagnosis %#v", d)
	}

	// Explicit diagnosis is read-only and shows only sanitized fields.
	set("before", `<dialog open aria-label="机密旧版标题"`+box(480, 320)+`></dialog>`)
	set("after", `<div role="alertdialog" aria-label="私有新版标题"`+box(300, 200)+`></div>`)
	d, data := diagnose()
	if d.Before.Count != 1 || d.After.Count != 1 || d.Mismatch != "" {
		t.Fatalf("unexpected normal diagnosis %#v", d)
	}
	if item := d.Before.Items[0]; item.Tag != "dialog" || item.Reason != "dialog[open]" ||
		item.Width != 480 || item.Height != 320 || !item.HasTitle {
		t.Fatalf("unexpected old candidate %#v", item)
	}
	if item := d.After.Items[0]; item.Tag != "div" || item.Reason != "role=alertdialog" ||
		item.Width != 300 || item.Height != 200 || !item.HasTitle {
		t.Fatalf("unexpected new candidate %#v", item)
	}
	for _, marker := range []string{"机密旧版标题", "私有新版标题"} {
		if strings.Contains(data, marker) {
			t.Fatal("explicit diagnosis exposed title", marker)
		}
	}

	// Two independent dialogs on one side: automatic capture reports the reason
	// and returns both candidates without saving screenshots.
	set("before", `<dialog open aria-label="机密甲"`+box(480, 320)+`></dialog>`+
		`<div role="dialog" aria-label="私有乙" style="position:fixed;left:20px;top:380px;padding:0;border:0;box-sizing:border-box;display:block;width:300px;height:200px"></div>`)
	set("after", `<div role="dialog"`+box(300, 200)+`></div>`)
	d, _ = captureMismatch("多个独立弹窗")
	if d.Before.Count != 2 || len(d.Before.Items) != 2 || d.After.Count != 1 || len(d.After.Items) != 1 ||
		d.Before.Items[0].Width != 480 || d.Before.Items[1].Width != 300 {
		t.Fatalf("unexpected ambiguity diagnosis %#v", d)
	}

	// One side has a dialog, the other does not.
	set("before", `<div role="dialog" aria-label="机密单侧"`+box(300, 200)+`></div>`)
	set("after", `<main style="width:600px;height:400px">主页面</main>`)
	d, _ = captureMismatch("只有旧版识别到弹窗")
	if d.Before.Count != 1 || d.After.Count != 0 || d.Before.Items[0].Height != 200 {
		t.Fatalf("unexpected one-sided diagnosis %#v", d)
	}

	// Title conflicts use the same sanitized diagnosis and never expose labels.
	set("before", `<div role="dialog" aria-label="机密旧版订单标题"`+box(300, 200)+`></div>`)
	set("after", `<div role="dialog" aria-label="私有新版订单标题"`+box(300, 200)+`></div>`)
	d, _ = captureMismatch("弹窗标题不一致")
	if d.Before.Count != 1 || d.After.Count != 1 || !d.Before.Items[0].HasTitle || !d.After.Items[0].HasTitle {
		t.Fatalf("unexpected title diagnosis %#v", d)
	}

	// A standard dialog may contain frames; custom element names are sanitized.
	// A dialog only inside an iframe is intentionally outside main-document scope.
	set("before", `<x-order-private role="dialog" aria-label="机密自定义" style="position:fixed;left:20px;top:30px;box-sizing:border-box;width:320px;height:240px">`+
		`<iframe style="display:block;width:100px;height:60px"></iframe>`+
		`<iframe style="display:block;width:100px;height:60px"></iframe></x-order-private>`)
	set("after", `<div style="width:500px;height:400px"><iframe style="width:200px;height:150px" srcdoc="<dialog open style='display:block;width:100px;height:80px'>嵌套</dialog>"></iframe></div>`)
	d, data = diagnose()
	if d.Before.Count != 1 || d.Before.Items[0].Tag != "其他元素" || d.Before.Items[0].Reason != "role=dialog" ||
		d.Before.Items[0].Frames != 2 || d.Before.Items[0].Width != 320 || d.Before.Items[0].Height != 240 ||
		!d.Before.Items[0].HasTitle || d.After.Count != 0 {
		t.Fatalf("unexpected frame diagnosis %#v", d)
	}
	for _, marker := range []string{"x-order-private", "机密自定义", "嵌套"} {
		if strings.Contains(data, marker) {
			t.Fatal("frame diagnosis exposed private data", marker)
		}
	}
}
