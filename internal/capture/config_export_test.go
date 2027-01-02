package capture

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

const structuralGrid = "html:nth-of-type(1) > body:nth-of-type(1) > x-grid:nth-of-type(2) >> css=div:nth-of-type(1)"
const structuralFrame = "html:nth-of-type(1) > body:nth-of-type(1) > iframe:nth-of-type(1)"

func discoveredScene() *Config {
	left := Target{Frames: []string{structuralFrame}, Selector: structuralGrid, Insets: [4]int{40, 100, 0, 0}}
	right := Target{Frames: []string{structuralFrame, structuralFrame}, Selector: structuralGrid, Virtual: true}
	return &Config{
		Scenario: "orders", Before: "https://OLD.test:443/orders/list?token=PRIVATE#PRIVATE",
		After: "https://new.test/orders/%2F?user=PRIVATE", Allow: []string{"http://sheet.test:8080/PRIVATE?token=PRIVATE#PRIVATE"},
		Scope: "dialog", MaxTiles: 40, Timeout: 123,
		Regions:         []Rule{{Key: "Auto-R001", Before: left, After: right, Match: "业务键", Candidates: [2]string{"R001", "R002"}}},
		Pending:         []ConfigPending{{Pending: Pending{ID: "R001", Side: "after", Category: "added", Reason: "PRIVATE"}, Target: right}},
		DiscoveryIssues: []string{"before 框架 1 未获准，PRIVATE"},
	}
}

func exportedScene(t *testing.T, c *Config) []byte {
	t.Helper()
	dir := t.TempDir()
	if err := c.ExportAuto(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "scene.auto.local.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("PRIVATE")) || bytes.Contains(data, []byte("token=")) {
		t.Fatal("discovery export included private text")
	}
	if err := c.ExportAuto(dir); err == nil {
		t.Fatal("existing local evidence was overwritten")
	}
	again, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, again) {
		t.Fatal("second attempt changed original evidence")
	}
	return data
}

func TestConfigExportRoundTrip(t *testing.T) {
	c := discoveredScene()
	c.IgnoreTime = "time"
	c.DefaultMasks = true
	c.ValueMasks.Dates = true
	c.State = &Rule{Before: Target{Selector: "h3"}, After: Target{Selector: "h3"}}
	c.Masks = []Rule{{Before: Target{Selector: structuralGrid}, After: Target{Selector: structuralGrid}}}
	data := exportedScene(t, c)
	read, err := ParseConfig(data)
	if err != nil {
		t.Fatal(err)
	}
	if read.Before != "https://old.test/orders/list" || read.After != "https://new.test/orders/%2F" ||
		!slices.Equal(read.Allow, []string{"http://sheet.test:8080"}) || read.Scope != c.Scope || read.Scenario != c.Scenario ||
		read.Timeout != c.Timeout || read.MaxTiles != c.MaxTiles || read.IgnoreTime != c.IgnoreTime || !read.ValueMasks.Dates ||
		!read.DefaultMasks ||
		!reflect.DeepEqual(c.Regions, read.Regions) || !reflect.DeepEqual(c.Masks, read.Masks) ||
		!reflect.DeepEqual(c.State, read.State) || len(read.Pending) != 1 || len(read.DiscoveryIssues) != 1 ||
		!reflect.DeepEqual(read.Pending[0].Target, c.Pending[0].Target) {
		t.Fatal("missing redaction, changed anchors or metadata")
	}
	if !reflect.DeepEqual(c.Allow, discoveredScene().Allow) || c.After != discoveredScene().After {
		t.Fatal("export modified private input")
	}
	c.Regions = nil
	c.Pending = nil
	c.DiscoveryIssues = nil
	c.MaxTiles = 0
	c.Timeout = 0
	c.Scope = ""
	read, err = ParseConfig(exportedScene(t, c))
	if err != nil || read.Regions == nil || read.DiscoveryIssues == nil || read.MaxTiles != 100 || read.Timeout != 600 || read.Scope != "auto" {
		t.Fatal("empty discovery was changed into an automatic rescan")
	}
}

func TestConfigExportRequiresPrivateInputs(t *testing.T) {
	t.Run("rules", func(t *testing.T) {
		c := discoveredScene()
		c.ValueMasks = ValueMasks{Dates: true, Rules: []string{"PRIVATE", "PRIVATE{数字}"}}
		data := exportedScene(t, c)
		if _, err := ParseConfig(data); !errors.Is(err, ErrMask) {
			t.Fatal("export omitted required mask check")
		}
		if len(c.ValueMasks.Rules) != 2 {
			t.Fatal("input rules were erased")
		}
	})
	t.Run("manual", func(t *testing.T) {
		c := discoveredScene()
		c.RequiresDialogSelector = true
		if _, err := ParseConfig(exportedScene(t, c)); err == nil {
			t.Fatal("manual pick cannot cross sessions")
		}
	})
	t.Run("dialog CSS", func(t *testing.T) {
		c := discoveredScene()
		c.DialogSelector = map[string]string{"before": "#PRIVATE", "after": ".PRIVATE"}
		if _, err := ParseConfig(exportedScene(t, c)); err == nil {
			t.Fatal("dialog anchors were dropped")
		}
	})
	t.Run("mask CSS", func(t *testing.T) {
		c := discoveredScene()
		c.Masks = []Rule{{Key: "PRIVATE", Before: Target{Selector: "[title=PRIVATE]"}, After: Target{Frames: []string{".PRIVATE"}, Selector: structuralGrid}}}
		if _, err := ParseConfig(exportedScene(t, c)); !errors.Is(err, ErrMask) {
			t.Fatal("required CSS masks were dropped")
		}
		if c.Masks[0].After.Frames[0] != ".PRIVATE" {
			t.Fatal("redaction modified original frame locator")
		}
	})
	t.Run("state CSS", func(t *testing.T) {
		c := discoveredScene()
		c.State = &Rule{Before: Target{Selector: "#PRIVATE"}, After: Target{Selector: "[title=PRIVATE]"}}
		if _, err := ParseConfig(exportedScene(t, c)); err == nil {
			t.Fatal("state checks were dropped")
		}
	})
	t.Run("private metadata", func(t *testing.T) {
		c := discoveredScene()
		c.Regions[0].Match = "PRIVATE"
		c.Regions[0].Key = "PRIVATE"
		c.Pending[0].Key = "PRIVATE"
		c.Regions[0].Before.Selector = structuralGrid + "[title=PRIVATE]"
		c.Pending[0].Target.Frames = []string{"#PRIVATE"}
		if _, err := ParseConfig(exportedScene(t, c)); err == nil {
			t.Fatal("required anchors were dropped")
		}
	})
}

func TestConfigExportRejectsCredentials(t *testing.T) {
	dir := t.TempDir()
	c := discoveredScene()
	c.After = "https://user:PRIVATE@new.test/"
	if err := c.ExportAuto(dir); err == nil || bytes.Contains([]byte(err.Error()), []byte("PRIVATE")) {
		t.Fatal("invalid private URL was copied or echoed")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
		t.Fatal("invalid export wrote output")
	}
}
