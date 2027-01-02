package capture

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Config contains private entry URLs, selectors and mask rules. Never include
// it in a snapshot, HTTP response or log. Only export a redacted scene.
type Config struct {
	Scenario, Before, After, Scope string
	Allow                          []string
	MaskOptions
	State                  *Rule
	Masks                  []Rule
	Regions                []Rule // nil discovers automatically, [] requests only the viewport
	MaxTiles, Timeout      int
	DialogSelector         map[string]string
	RequiresDialogSelector bool
	RequiresValueMasks     bool
	Pending                []ConfigPending
	DiscoveryIssues        []string
}

func (Config) MarshalJSON() ([]byte, error) {
	return nil, errors.New("禁止直接导出含有隐私的配置文件")
}

func (c Config) DialogSelectors() [2]string {
	return [2]string{c.DialogSelector["before"], c.DialogSelector["after"]}
}

// Rule holds fully resolved targets. Even false, [] and zero insets are
// explicit side-specific overrides when present in the source document.
type Rule struct {
	Key        string    `json:"key,omitempty"`
	Before     Target    `json:"before"`
	After      Target    `json:"after"`
	Match      string    `json:"match,omitempty"`
	Candidates [2]string `json:"candidates,omitzero"`
}

type Target struct {
	Frames   []string `json:"frames,omitempty"`
	Selector string   `json:"selector"`
	Insets   [4]int   `json:"insets"`
	Virtual  bool     `json:"virtual,omitempty"`
}

type ConfigPending struct {
	Pending
	Target Target `json:"target"`
}

func (r Rule) For(side string) Target {
	switch side {
	case "before":
		return r.Before
	case "after":
		return r.After
	default:
		return Target{}
	}
}

const maxConfigBytes = 4 << 20

var (
	errConfigFile     = errors.New("无法读取配置文件，请检查文件、权限和大小（最多 4 MiB）")
	errConfigJSON     = errors.New("配置文件 JSON 无效，请检查字段名、重复项、空值和数据类型")
	errConfigSelector = errors.New("两侧都需要有效的 CSS 选择器，框架路径应是选择器数组")
	errConfigKey      = errors.New("区域名为空、重复或与视口名称冲突")
)

func ReadConfig(path string) (*Config, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfigBytes {
		return nil, errConfigFile
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errConfigFile
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil {
		return nil, errConfigFile
	}
	return ParseConfig(data)
}

// Reject duplicate JSON object keys before decoding. encoding/json otherwise
// silently replaces bindings and merges masks, including case aliases. Null
// would turn explicit field values into defaults, e.g. masks or virtual.
func configValue(dec *json.Decoder, depth int) bool {
	if depth > 12 {
		return false
	}
	token, err := dec.Token()
	if err != nil || token == nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			key, err := dec.Token()
			name, ok := key.(string)
			name = strings.ToUpper(name)
			if err != nil || !ok || seen[name] || !configValue(dec, depth+1) {
				return false
			}
			seen[name] = true
		}
	case json.Delim('['):
		for i := 0; dec.More(); i++ {
			// Bound allocations for lists of empty objects in malformed input.
			if i >= 10000 || !configValue(dec, depth+1) {
				return false
			}
		}
	default:
		// A malformed escaped UTF-16 surrogate would otherwise silently change
		// the matching text of a mask rule to the replacement character.
		if s, ok := token.(string); ok && strings.ContainsRune(s, utf8.RuneError) {
			return false
		}
		return true
	}
	_, err = dec.Token()
	return err == nil
}

type configFile struct {
	Scenario, Before, After, Scope string
	Allow                          []string
	MaskOptions
	State                                      *configRule
	Masks, Regions                             []configRule
	MaxTiles, Timeout                          int
	DialogSelector                             json.RawMessage
	RequiresDialogSelector, RequiresValueMasks bool
	Pending                                    []pendingFile
	Bindings                                   map[string]string
	DiscoveryIssues                            []string
}

type configRule struct {
	Key, Match string
	Candidates []string
	configTarget
	Before, After configTarget
}

type configTarget struct {
	Frames   []string
	Selector *string
	Insets   []int
	Virtual  *bool
}

func validSelector(css string) bool {
	return strings.TrimSpace(css) != "" && !strings.ContainsRune(css, 0)
}

func (t configTarget) apply(base Target) (Target, error) {
	if t.Frames != nil {
		for _, css := range t.Frames {
			if !validSelector(css) {
				return Target{}, errConfigSelector
			}
		}
		base.Frames = t.Frames
	}
	if t.Selector != nil {
		if !validSelector(*t.Selector) {
			return Target{}, errConfigSelector
		}
		base.Selector = *t.Selector
	}
	if t.Insets != nil {
		if len(t.Insets) != 4 || min(t.Insets[0], t.Insets[1], t.Insets[2], t.Insets[3]) < 0 {
			return Target{}, errors.New("insets 需按左、上、右、下填写四个非负整数")
		}
		base.Insets = [4]int(t.Insets)
	}
	if t.Virtual != nil {
		base.Virtual = *t.Virtual
	}
	return base, nil
}

func (raw configRule) resolve() (Rule, error) {
	common, err := raw.configTarget.apply(Target{})
	if err != nil {
		return Rule{}, err
	}
	left, err := raw.Before.apply(common)
	if err != nil {
		return Rule{}, err
	}
	right, err := raw.After.apply(common)
	if err != nil {
		return Rule{}, err
	}
	if left.Selector == "" || right.Selector == "" {
		return Rule{}, errConfigSelector
	}
	rule := Rule{Key: strings.TrimSpace(raw.Key), Before: left, After: right, Match: raw.Match}
	if raw.Candidates != nil {
		if len(raw.Candidates) != 2 || raw.Candidates[0] == "" || raw.Candidates[1] == "" {
			return Rule{}, errConfigCandidates
		}
		rule.Candidates = [2]string(raw.Candidates)
	}
	return rule, nil
}

func configDialog(raw json.RawMessage) (map[string]string, error) {
	if raw == nil {
		return nil, nil
	}
	var shared string
	var sides map[string]string
	if json.Unmarshal(raw, &shared) == nil {
		sides = map[string]string{"before": shared, "after": shared}
	} else if json.Unmarshal(raw, &sides) != nil || len(sides) == 0 {
		return nil, errors.New("dialogSelector 需填写弹窗选择器或两侧各自的选择器")
	}
	for side, css := range sides {
		if (side != "before" && side != "after") || !validSelector(css) {
			return nil, errConfigSelector
		}
	}
	return sides, nil
}

func validConfigName(name string) bool {
	return name != "" && !strings.Contains(name, "://") && strings.IndexFunc(name, unicode.IsControl) < 0
}

// ParseConfig accepts both handwritten scenes and the local discovery JSON
// from v1. All errors are independent of file paths, URLs and business text.
func ParseConfig(data []byte) (*Config, error) {
	if len(data) > maxConfigBytes {
		return nil, errConfigFile
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	check := json.NewDecoder(bytes.NewReader(data))
	if !utf8.Valid(data) || !configValue(check, 0) {
		return nil, errConfigJSON
	}
	if _, err := check.Token(); err != io.EOF {
		return nil, errConfigJSON
	}
	raw := configFile{Scope: "auto", MaxTiles: 100, Timeout: 600}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, errConfigJSON
	}
	c := &Config{
		Scenario: strings.TrimSpace(raw.Scenario), Before: raw.Before, After: raw.After, Scope: raw.Scope, Allow: raw.Allow,
		MaxTiles: min(raw.MaxTiles, 100), Timeout: min(raw.Timeout, 600),
		RequiresValueMasks: raw.RequiresValueMasks, RequiresDialogSelector: raw.RequiresDialogSelector,
	}
	if !validConfigName(c.Scenario) {
		return nil, errors.New("请设置脱敏场景名")
	}
	if c.MaxTiles < 1 || c.Timeout < 1 {
		return nil, errors.New("maxTiles 和 timeout 必须是正整数")
	}
	if c.Scope != "auto" && c.Scope != "page" && c.Scope != "dialog" {
		return nil, errors.New("scope 必须为 auto、page 或 dialog")
	}
	if _, err := c.normalizeURLs(); err != nil {
		return nil, err
	}
	var err error
	c.MaskOptions, err = raw.MaskOptions.Normalize()
	if err != nil {
		return nil, err
	}
	if c.RequiresValueMasks && len(c.ValueMasks.Rules) == 0 {
		return nil, maskError("自动配置已省略遮挡原文，请补填 valueMasks.rules")
	}
	c.DialogSelector, err = configDialog(raw.DialogSelector)
	if err != nil {
		return nil, err
	}
	if c.RequiresDialogSelector && (c.Scope != "dialog" || len(c.DialogSelector) != 2) {
		return nil, errors.New("手动选区仅限当次任务，请为两侧补填 dialogSelector 并使用 dialog 范围")
	}
	if raw.State != nil {
		rule, err := raw.State.resolve()
		if err != nil {
			return nil, fmt.Errorf("state 配置无效，%w", err)
		}
		c.State = &rule
	}
	for i, r := range raw.Masks {
		rule, err := r.resolve()
		if err != nil {
			if errors.Is(err, errConfigSelector) {
				return nil, maskError(fmt.Sprintf("请检查并补填 masks 中第 %d 个强制遮挡锚点（两侧选择器无效）", i+1))
			}
			return nil, maskError(fmt.Sprintf("请检查并补填 masks 中第 %d 个强制遮挡锚点", i+1))
		}
		c.Masks = append(c.Masks, rule)
	}
	if raw.Regions != nil {
		c.Regions = make([]Rule, 0, len(raw.Regions))
	}
	for i, r := range raw.Regions {
		rule, err := r.resolve()
		if err != nil {
			return nil, fmt.Errorf("第 %d 个区域配置无效，%w", i+1, err)
		}
		c.Regions = append(c.Regions, rule)
	}
	if err := c.bindCandidates(raw); err != nil {
		return nil, err
	}
	return c, nil
}
