package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestExamples(t *testing.T) {
	w := httptest.NewRecorder()
	scenarioHandler(samples).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/scenarios", nil))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unexpected response %d %v", w.Code, w.Header())
	}
	type target struct {
		Frames   []string
		Selector string
	}
	var list []struct {
		Scenario      string
		Before, After string
		Regions       []struct {
			target
			Before, After target
			Insets        []int
		}
		Masks []target
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Scenario != "orders-auto" || len(list[0].Regions) != 0 {
		t.Fatalf("unexpected auto-discovery sample: %+v", list)
	}
	if list[1].Scenario != "edge-nested-frame" || len(list[1].Regions) != 1 || len(list[1].Regions[0].Frames) != 2 || list[1].Regions[0].Selector != ".grid" {
		t.Errorf("nested frame rule lost: %+v", list[1])
	}
	if list[2].Scenario != "orders-001" || len(list[2].Regions) != 1 || len(list[2].Masks) != 1 {
		t.Fatalf("side-specific rules lost: %+v", list[2])
	}
	r := list[2].Regions[0]
	if len(r.Before.Frames) != 1 || len(r.After.Frames) != 2 || r.Before.Selector != ".table-body" || r.After.Selector != "[role=grid]" || len(r.Insets) != 4 {
		t.Errorf("bad region: %+v", r)
	}
	for _, s := range list {
		if s.Before == "" || s.After == "" || s.Before == s.After {
			t.Errorf("bad addresses for %s", s.Scenario)
		}
	}
}

func TestBrokenExample(t *testing.T) {
	for name, raw := range map[string]string{
		"read error":     ``,
		"invalid JSON":   `{invalid`,
		"null":           `null`,
		"null allow":     `{"scenario":"private","before":"old","after":"new","allow":null}`,
		"missing allow":  `{"scenario":"private","before":"old","after":"new"}`,
		"missing before": `{"scenario":"private","after":"X","allow":[]}`,
		"missing name":   `{"before":"a","after":"b","allow":[]}`,
		"blank after":    `{"scenario":"private","before":"x","after":"   ","allow":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			fixture := fstest.MapFS{}
			for _, name := range []string{"examples/auto.json", "examples/demo.json", "examples/scene.json"} {
				source, err := samples.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				fixture[name] = &fstest.MapFile{Data: source}
			}
			if raw == "" {
				delete(fixture, "examples/demo.json")
			} else {
				fixture["examples/demo.json"].Data = []byte(raw)
			}
			w := httptest.NewRecorder()
			scenarioHandler(fixture).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/scenarios", nil))
			if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "orders-auto") {
				t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
			}
		})
	}
}
