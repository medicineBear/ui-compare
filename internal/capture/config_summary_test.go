package capture

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConfigSummaryRedacted(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{
		"scenario":" private-scene ",
		"before":"https://OLD.test/orders?token=PRIVATE#frag",
		"after":"https://new.test/private/path?secret=PRIVATE#hidden",
		"allow":["https://extra.test/path?token=PRIVATE"],
		"scope":"dialog",
		"dialogSelector":{"before":".old-private","after":".new-private"},
		"ignoreTime":"seconds","defaultMasks":true,
		"valueMasks":{"dates":true,"rules":["PRIVATE-{数字}"]},
		"state":{"selector":"#private-state"},
		"masks":[{"selector":"#private-mask"}],
		"maxTiles":200,"timeout":800,
		"regions":[{"key":"PrivateRegion","selector":".private-selector"}],
		"pending":[],
		"discoveryIssues":["PRIVATE warning"]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	summary, err := cfg.Summary()
	if err != nil {
		t.Fatal(err)
	}
	if summary.Scenario != "private-scene" || summary.Before != "https://old.test" || summary.After != "https://new.test" ||
		summary.Scope != "dialog" || summary.Discover || summary.Regions != 1 || summary.Pending != 0 ||
		summary.Masks != 1 || summary.ValueMasks != 1 || !summary.Dates || summary.Allow != 1 ||
		summary.Issues != 1 || !summary.State || !summary.Dialog || summary.IgnoreTime != "seconds" ||
		!summary.DefaultMasks || summary.MaxTiles != 100 || summary.Timeout != 600 {
		t.Fatalf("unexpected summary %+v", summary)
	}
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"PRIVATE", "/orders", "/private", "frag", "hidden", ".old-private", ".new-private",
		"private-state", "private-mask", "private-selector", "PrivateRegion"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("summary leaked %q: %s", secret, data)
		}
	}
	if _, err := json.Marshal(cfg); err == nil {
		t.Fatal("private config was serialized directly")
	}
	if _, err := (*Config)(nil).Summary(); err == nil {
		t.Fatal("nil config summary accepted")
	}
}

func TestConfigSummaryDiscoveryAndDefaults(t *testing.T) {
	cfg, err := ParseConfig(sceneJSON(`,"regions":[]`))
	if err != nil {
		t.Fatal(err)
	}
	summary, err := cfg.Summary()
	if err != nil {
		t.Fatal(err)
	}
	if summary.Discover || summary.Regions != 0 || summary.Scope != "auto" || summary.IgnoreTime != "off" ||
		summary.DefaultMasks || summary.MaxTiles != 100 || summary.Timeout != 600 || summary.Before != "https://old.test" ||
		summary.After != "https://new.test" {
		t.Fatalf("unexpected defaults %+v", summary)
	}
	cfg, err = ParseConfig(sceneJSON(`,"valueMasks":{"rules":["same","same"]}`))
	if err != nil {
		t.Fatal(err)
	}
	summary, err = cfg.Summary()
	if err != nil || !summary.Discover || summary.ValueMasks != 1 {
		t.Fatalf("discovery flag or normalized mask count lost: %+v %v", summary, err)
	}
}
