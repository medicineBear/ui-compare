package edge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"ui-compare/internal/capture"
)

func TestSaveDiscoveryV1(t *testing.T) {
	dir := t.TempDir()
	root := 0
	framePath := "html:nth-of-type(1) > body:nth-of-type(1) > iframe:nth-of-type(1)"
	regionPath := "html:nth-of-type(1) > body:nth-of-type(1) > div:nth-of-type(1)"
	makeInventory := func() inventory {
		return inventory{
			skipped:        1,
			skippedRegions: 1,
			records: []discoveryFrame{
				{Frame: 0, Frames: []string{}, Status: "ok", Visible: true, ScrollCount: 2, ScrollCandidates: 2},
				{Frame: 1, Parent: &root, Frames: []string{framePath}, Depth: 1, Status: "skipped", Reason: "隐藏或零尺寸"},
			},
			items: []regionTarget{
				{
					frame:    0,
					extent:   [2]int{300, 420},
					visible:  true,
					insets:   [4]int{0, 30, 0, 0},
					virtual:  true,
					selector: regionPath,
					meta: capture.Candidate{Kind: "element", Axes: "xy", Viewport: [2]int{280, 145},
						Key: "PRIVATE-KEY", Label: "PRIVATE-LABEL", Role: "PRIVATE-ROLE", Context: []string{"PRIVATE-CONTEXT"}},
				},
				{
					frame:    1,
					extent:   [2]int{100, 200},
					visible:  false,
					insets:   [4]int{1, 2, 3, 4},
					selector: "PRIVATE-SELECTOR",
					frames:   []string{framePath, "PRIVATE-FRAME"},
					meta: capture.Candidate{Kind: "document", Axes: "y", Viewport: [2]int{100, 100}, Framed: true,
						Skip: "当前不可见", Key: "PRIVATE-KEY-2", Label: "PRIVATE-LABEL-2", Role: "PRIVATE-ROLE-2", Context: []string{"PRIVATE-CONTEXT-2"}},
				},
			},
		}
	}
	c := collection{config: capture.Config{DiscoveryIssues: []string{"before 一项异常"}},
		inventory: [2]inventory{makeInventory(), makeInventory()}}
	if err := c.saveDiscovery(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "discovery.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"PRIVATE-", "private-"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("private discovery field exposed")
		}
	}
	if c.saveDiscovery(dir) == nil {
		t.Fatal("existing discovery evidence was overwritten")
	}
	var rootMap map[string]json.RawMessage
	if err := json.Unmarshal(data, &rootMap); err != nil {
		t.Fatal(err)
	}
	if string(rootMap["version"]) != "1" || string(rootMap["issueCount"]) != "1" {
		t.Fatal("invalid discovery header")
	}
	type frameRecord struct {
		Frame            int      `json:"frame"`
		Parent           *int     `json:"parent"`
		Frames           []string `json:"frames"`
		Depth            int      `json:"depth"`
		Status           string   `json:"status"`
		Reason           string   `json:"reason"`
		Visible          bool     `json:"visible"`
		ScrollCount      int      `json:"scrollCount"`
		ScrollCandidates int      `json:"scrollCandidates"`
	}
	type sideRecord struct {
		Frames         []frameRecord    `json:"frames"`
		Regions        []map[string]any `json:"regions"`
		SkippedCount   int              `json:"skippedCount"`
		SkippedRegions int              `json:"skippedRegions"`
		Extra          map[string]any   `json:"-"`
	}
	for _, side := range sides {
		var out sideRecord
		if err := json.Unmarshal(rootMap[side], &out); err != nil {
			t.Fatal(err)
		}
		if out.SkippedCount != 1 || out.SkippedRegions != 1 {
			t.Fatalf("missing skip counts: %+v", out)
		}
		if len(out.Frames) != 2 || len(out.Regions) != 2 {
			t.Fatalf("unexpected discovery lists: %+v", out)
		}
		active, skipped := out.Frames[0], out.Frames[1]
		if active.Frame != 0 || active.Parent != nil || active.Frames == nil || len(active.Frames) != 0 ||
			active.Status != "ok" || !active.Visible || active.ScrollCount != 2 || active.ScrollCandidates != 2 {
			t.Fatalf("invalid root frame: %+v", active)
		}
		if skipped.Frame != 1 || skipped.Parent == nil || *skipped.Parent != 0 || !reflect.DeepEqual(skipped.Frames, []string{framePath}) ||
			skipped.Depth != 1 || skipped.Status != "skipped" || skipped.Reason != "隐藏或零尺寸" ||
			skipped.Visible || skipped.ScrollCount != 0 || skipped.ScrollCandidates != 0 {
			t.Fatalf("invalid skipped frame: %+v", skipped)
		}
		required := []string{"id", "frame", "frames", "selector", "extent", "visible", "insets", "virtual", "kind", "axes", "viewport", "framed"}
		forbidden := []string{"key", "label", "role", "context"}
		for _, row := range out.Regions {
			for _, key := range required {
				if _, ok := row[key]; !ok {
					t.Fatalf("missing region field %s", key)
				}
			}
			for _, key := range forbidden {
				if _, ok := row[key]; ok {
					t.Fatalf("private region field %s exported", key)
				}
			}
		}
		listed, skippedRegion := out.Regions[0], out.Regions[1]
		if listed["id"] != "R001" || listed["selector"] != regionPath ||
			!reflect.DeepEqual(listed["frames"], []any{}) || !reflect.DeepEqual(listed["extent"], []any{float64(300), float64(420)}) ||
			!reflect.DeepEqual(listed["viewport"], []any{float64(280), float64(145)}) ||
			!reflect.DeepEqual(listed["insets"], []any{float64(0), float64(30), float64(0), float64(0)}) ||
			listed["visible"] != true || listed["virtual"] != true || listed["framed"] != false ||
			listed["kind"] != "element" || listed["axes"] != "xy" || listed["frame"] != float64(0) {
			t.Fatalf("invalid listed region: %#v", listed)
		}
		if _, ok := listed["skip"]; ok {
			t.Fatal("visible region has skip reason")
		}
		if skippedRegion["id"] != "R002" || skippedRegion["selector"] != "" ||
			!reflect.DeepEqual(skippedRegion["frames"], []any{framePath, ""}) ||
			!reflect.DeepEqual(skippedRegion["insets"], []any{float64(1), float64(2), float64(3), float64(4)}) ||
			skippedRegion["visible"] != false || skippedRegion["virtual"] != false || skippedRegion["framed"] != true ||
			skippedRegion["kind"] != "document" || skippedRegion["axes"] != "y" ||
			skippedRegion["skip"] != "当前不可见" {
			t.Fatalf("invalid skipped region: %#v", skippedRegion)
		}
	}
}
