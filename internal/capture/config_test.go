package capture

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func sceneJSON(fields string) []byte {
	return []byte(`{"scenario":"orders","before":"https://old.test/orders?token=PRIVATE","after":"https://new.test/"` + fields + `}`)
}

func TestConfigExamples(t *testing.T) {
	read := func(name string) *Config {
		t.Helper()
		config, err := ReadConfig(filepath.Join("..", "..", "examples", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		return config
	}
	auto := read("auto")
	if auto.Regions != nil || auto.Scope != "auto" || auto.IgnoreTime != "off" || auto.Timeout != 600 || auto.MaxTiles != 100 {
		t.Fatal("missing defaults or implicit discovery")
	}
	demo := read("demo")
	if len(demo.Regions) != 1 || demo.State.For("after").Selector != "h3" || !reflect.DeepEqual(demo.Regions[0].Before, demo.Regions[0].After) ||
		!slices.Equal(demo.Regions[0].Before.Frames, []string{"iframe[title=outer]", "iframe[title=inner]"}) {
		t.Fatal("shared frame targets")
	}
	scene := read("scene")
	if len(scene.Masks) != 1 || scene.Masks[0].For("before").Selector != scene.State.For("after").Selector ||
		len(scene.Regions[0].For("before").Frames) != 1 || len(scene.Regions[0].For("after").Frames) != 2 ||
		scene.Regions[0].For("after").Insets != [4]int{40, 100, 0, 0} || scene.Regions[0].For("other").Selector != "" {
		t.Fatal("side-specific targets")
	}
}

func TestConfigOverrides(t *testing.T) {
	cfg, err := ParseConfig(sceneJSON(`,
		"scope":"dialog","dialogSelector":{"before":".old","after":".new"},"requiresDialogSelector":true,
		"allow":["https://Ab.test:443/path?token=PRIVATE","https://ab.test","http://[::1]:8080/a","http://[::1]:80"],
		"maxTiles":200,"timeout":35,
		"ignoreTime":"seconds","valueMasks":{"dates":true,"rules":[" ID-{数字} ","ID-{数字}"]},"requiresValueMasks":true,
		"state":{"selector":"#id","after":{"selector":"#new-id"}},
		"masks":[{"frames":["iframe"],"selector":"#id","before":{"frames":[]}}],
		"regions":[{"key":"Grid","selector":"main","frames":["iframe"],"virtual":true,"insets":[1,2,3,4],
			"after":{"selector":"body","frames":[],"virtual":false,"insets":[0,0,0,0]}}]`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DialogSelectors() != [2]string{".old", ".new"} || cfg.Scope != "dialog" || cfg.Timeout != 35 || cfg.MaxTiles != 100 ||
		!slices.Equal(cfg.Allow, []string{"https://ab.test", "http://[::1]:8080", "http://[::1]"}) ||
		!cfg.ValueMasks.Dates || !slices.Equal(cfg.ValueMasks.Rules, []string{"ID-{数字}"}) || cfg.IgnoreTime != "seconds" ||
		cfg.State.Before.Selector != "#id" || cfg.State.After.Selector != "#new-id" ||
		len(cfg.Masks[0].Before.Frames) != 0 || len(cfg.Masks[0].After.Frames) != 1 {
		t.Fatal("shared config or per-side configuration lost")
	}
	left, right := cfg.Regions[0].Before, cfg.Regions[0].After
	if !left.Virtual || left.Insets != [4]int{1, 2, 3, 4} || right.Virtual || right.Insets != [4]int{} ||
		len(left.Frames) != 1 || len(right.Frames) != 0 || right.Selector != "body" {
		t.Fatal("explicit false, zero or empty-list override was lost")
	}
	cfg, err = ParseConfig(sceneJSON(`,"regions":[],"timeout":800,"maxTiles":3,"dialogSelector":".shared"`))
	if err != nil || cfg.Regions == nil || len(cfg.Regions) != 0 || cfg.Timeout != 600 || cfg.MaxTiles != 3 ||
		cfg.DialogSelectors() != [2]string{".shared", ".shared"} {
		t.Fatal("explicit viewport or common selector")
	}
	if cfg, err := ParseConfig(sceneJSON(`,"valueMasks":{"rules":["class:order-row","tag:iframe"]}`)); err != nil ||
		!slices.Equal(cfg.ValueMasks.Rules, []string{"class:order-row", "tag:iframe"}) {
		t.Fatal("element mask rules rejected by config")
	}
	if cfg, err := ParseConfig(sceneJSON(`,"defaultMasks":true,"valueMasks":{"dates":false,"rules":[]}`)); err != nil ||
		!cfg.DefaultMasks || cfg.ValueMasks.Dates || len(cfg.ValueMasks.Rules) != 0 {
		t.Fatal("optional default mask switch not parsed")
	}
	if cfg, err := ParseConfig(sceneJSON(`,"valueMasks":{"dates":false,"rules":[]}`)); err != nil || cfg.DefaultMasks {
		t.Fatal("default masks were not disabled by default")
	}
}

const discoveryConfig = `,
"regions":[{"key":"Auto-R001","before":{"selector":".a"},"after":{"selector":".b"},
            "match":"业务键","candidates":["R001","R002"]}],
"discoveryIssues":["before 框架 1 无法读取","https://host/?token=PRIVATE"],
"pending":[
	{"side":"before","id":"R002","category":"ambiguous","reason":"缺少唯一对应区域","target":{"selector":"#left","frames":["iframe"],"insets":[1,2,0,0]}},
	{"side":"before","id":"R003","category":"removed","target":{"selector":".deleted"}},
	{"side":"after","id":"R001","category":"added","target":{"selector":"#right","virtual":true}},
	{"side":"after","id":"R003","reason":"缺少唯一对应区域","target":{"selector":".ambiguous"}},
	{"side":"after","id":"R004","reason":"PRIVATE","target":{"selector":".hidden"}}
]`

func TestConfigDiscoveryBindings(t *testing.T) {
	cfg, err := ParseConfig(sceneJSON(discoveryConfig + `,"bindings":{"R002":"R001"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Regions) != 2 || cfg.Regions[0].Candidates != [2]string{"R001", "R002"} || cfg.Regions[0].Match != "业务键" ||
		len(cfg.Pending) != 3 || cfg.Pending[0].Key != "Single-before-R003" || cfg.Pending[1].Category != "ambiguous" ||
		cfg.Pending[2].Category != "skipped" || len(cfg.DiscoveryIssues) != 2 {
		t.Fatal("auto pair, single-sided candidates or legacy category lost")
	}
	bound := cfg.Regions[1]
	if bound.Key != "Manual-R002" || bound.Before.Selector != "#left" || bound.After.Selector != "#right" ||
		bound.Before.Insets != [4]int{1, 2} || !bound.After.Virtual {
		t.Fatal("binding must consume the correct candidates")
	}
	if strings.Contains(strings.Join(cfg.DiscoveryIssues, ""), "PRIVATE") || strings.Contains(cfg.Pending[2].Reason, "PRIVATE") {
		t.Fatal("untrusted diagnostics must not enter logs or snapshots")
	}
	for _, fields := range []string{
		`,"bindings":{"R002":"R001","R003":"R001"}`,
		`,"bindings":{"R002":"R001","R002":"R003"}`,
		`,"bindings":{"R001":"R001"}`,
		`,"bindings":{"R002":"R002"}`,
		`,"bindings":{"R002":"R099"}`,
	} {
		if _, err := ParseConfig(sceneJSON(discoveryConfig + fields)); err == nil {
			t.Error("accepted unknown, duplicate or previously paired candidate")
		}
	}
}

func TestConfigRejectsInvalidValues(t *testing.T) {
	for i, fields := range []string{
		`,"scope":"manual"`, `,"dialogSelector":{"before":"  "}`, `,"dialogSelector":{"new":"#new"}`,
		`,"scope":"dialog","requiresDialogSelector":true`,
		`,"scope":"dialog","requiresDialogSelector":true,"dialogSelector":{"before":"#a"}`,
		`,"requiresDialogSelector":true,"dialogSelector":"#a"`,
		`,"valueMasks":{"dates":true},"requiresValueMasks":true`,
		`,"valueMasks":{"dates":"yes"}`, `,"valueMasks":{"rules":["PRIVATE{错误}"]}`, `,"valueMasks":{"rule":[]}`,
		`,"valueMasks":{"rules":["PRIVATE\ud800"]}`,
		`,"valueMasks":{"rules":["class:PRIVATE:hover"]}`, `,"valueMasks":{"rules":["tag:input[type=text]"]}`,
		`,"valueMasks":{"rules":["class:$(alert(1))"]}`, `,"valueMasks":{"rules":["tag:button > span"]}`,
		`,"defaultMasks":"yes"`, `,"defaultMasks":null`, `,"defaultMasks":1`,
		`,"ignoreTime":"custom"`, `,"masks":[{"selector":"#a","after":{"selector":""}}]`,
		`,"masks":null`, `,"Masks":[],"masks":[]`, `,"regions":null`, `,"state":{"before":{"selector":"h3"}}`,
		`,"maxTiles":0`, `,"timeout":-1`, `,"timeout":2.5`,
		`,"allow":["file:///PRIVATE"]`, `,"allow":["https://host:65536"]`, `,"allow":["http://user:PRIVATE@host/"]`,
		`,"allow":["https://*.test"]`, `,"allow":["https://[not-ip]/"]`,
		`,"regions":[{"key":"","selector":"main"}]`, `,"regions":[{"key":"初始视口","selector":"main"}]`,
		`,"regions":[{"key":"弹窗视口","selector":"main"}]`, `,"regions":[{"key":"A","selector":"h1"},{"key":"A","selector":"h2"}]`,
		`,"regions":[{"key":"A","selector":"main","before":{"key":"B"}}]`, `,"regions":[{"key":"A","after":{"selector":"main"}}]`,
		`,"regions":[{"key":"A","selector":"main","frames":[""]}]`, `,"regions":[{"key":"A","selector":"main","insets":[0,1,2]}]`,
		`,"regions":[{"key":"A","selector":"main","insets":[0,1,2,3,4]}]`, `,"regions":[{"key":"A","selector":"main","insets":[-1,1,0,0]}]`,
		`,"regions":[{"key":"A","selector":"main","insets":[0,true,0,0]}]`,
		`,"regions":[{"key":"A","selector":"main","candidates":["",""]}]`,
		`,"pending":[{"side":"x","id":"R009","target":{"selector":"main"}}]`,
		`,"pending":[{"side":"after","id":"R001","category":"added","target":{"selector":"main"}}]`,
		`,"discoveryIssues":["PRIVATE"]`,
		`,"pending":[{"side":"after","id":"R001","category":"removed","target":{"selector":"main"}}]`,
		`,"pending":[{"side":"after","id":"PRIVATE","category":"added","target":{"selector":"main"}}]`,
		`,"pending":[{"side":"after","id":"R001","category":"added"}]`,
		`,"pending":[{"side":"before","id":"R001","target":{"selector":"main"}},{"side":"before","id":"R001","target":{"selector":"div"}}]`,
		`,"regions":[{"key":"Single-after-R001","selector":"a"}],"pending":[{"side":"after","id":"R001","category":"added","target":{"selector":"main"}}]`,
		`,"_confirmed":true`, `,"_inline":"PRIVATE"`, `,"unknownPRIVATE":false`,
		`,"valueMasks":{"rules":["PRIVATE"],"rules":[]}`, `,"allow":[],"allow":[]`, `,"after":"https://example.test/"`,
	} {
		if c, err := ParseConfig(sceneJSON(fields)); c != nil || err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("invalid or sensitive config %d accepted or echoed", i)
		}
	}
	for i, raw := range []string{
		`{}`, `null`, `{"scenario":" ","before":"https://a/","after":"https://b/"}`,
		`{"scenario":"orders","before":"https://user:PRIVATE@a/","after":"https://b/"}`,
		`{"scenario":"orders","before":"file:///a","after":"https://b/"}`,
		string(sceneJSON("")) + `{}`, string([]byte{0xff, 0xfe}),
	} {
		if _, err := ParseConfig([]byte(raw)); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("invalid document %d accepted or echoed", i)
		}
	}
	if _, err := ParseConfig(sceneJSON(`,"requiresValueMasks":true`)); !errors.Is(err, ErrMask) || !strings.Contains(err.Error(), "补填") {
		t.Fatal("missing masks must fail closed with actionable feedback")
	}
}

func TestConfigReadPrivateData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "PRIVATE.json")
	for _, p := range []string{dir, path} {
		if _, err := ReadConfig(p); err == nil || strings.Contains(err.Error(), p) {
			t.Fatal("directory and missing file must not echo the local path")
		}
	}
	if err := os.WriteFile(path, sceneJSON(`,"valueMasks":{"rules":["PRIVATE"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := ReadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := json.Marshal(cfg); err == nil && strings.Contains(string(data), "PRIVATE") {
		t.Fatal("private configuration was serialized")
	}
	if err := os.Truncate(path, maxConfigBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadConfig(path); err == nil {
		t.Fatal("oversized file")
	}
}

func TestSameTarget(t *testing.T) {
	const expected = "https://old.test/orders?tab=one"
	for _, actual := range []string{
		expected, "https://OLD.test:443/orders/?lang=zh&tab=one", "https://old.test/orders////?tab=one&debug=",
	} {
		if !SameTarget(actual, expected) {
			t.Error("valid target refused")
		}
	}
	for _, actual := range []string{
		"https://old.test/login", "https://old.test/orders?tab=two", "https://old.test/orders?tab=one&tab=two",
		"https://sso.test/orders?tab=one", "http://old.test/orders?tab=one", "https://old.test:80/orders?tab=one",
		"https://old.test/orders?tab=one#route", "https://old.test/orders?tab=one&invalid=%zz",
		"https://user@old.test/orders?tab=one", "https://@old.test/orders?tab=one",
		"https://old.test:/orders?tab=one", "https://old.test:0/orders?tab=one", "https://old.test:70000/orders?tab=one",
		"https://old.test/orders%2F?tab=one", "about:blank", "//old.test/orders?tab=one",
	} {
		if SameTarget(actual, expected) {
			t.Error("matched a different target")
		}
	}
	for _, tc := range []struct {
		a, b string
		ok   bool
	}{
		{"https://a/#/login", "https://a/#/orders", false},
		{"https://a/#/orders", "https://a/#%2Forders", false},
		{"https://a/?x=1&x=2&x=1&y", "https://a/?y=&x=1&x=1&x=2", true},
		{"https://a/?x=1&x=2", "https://a/?x=1&x=1&x=2", false},
		{"https://a/?x=1", "https://a/?x=1&y", false},
		{"https://a/?q=one%20two", "https://a/?q=one+two", true},
		{"https://a/?q=one%3Btwo", "https://a/?q=one;two", true},
		{"http://[::1]:80/a", "http://[::1]/a", true},
		{"https://a/", "https://user@a/", false},
		{"https://a/", "https://a/?x=%zz", false},
	} {
		if SameTarget(tc.a, tc.b) != tc.ok {
			t.Error("hash, repeated query or origin mismatch")
		}
	}
}
