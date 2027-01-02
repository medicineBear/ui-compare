package capture

import (
	"errors"
	"strings"
)

// Summary is the only display-safe view of a private Config. It deliberately
// omits entry paths, query parameters, fragments, allowed origins, selectors
// and mask expressions. Never serialize Config itself.
type ConfigSummary struct {
	Scenario     string `json:"scenario"`
	Before       string `json:"before"`
	After        string `json:"after"`
	Scope        string `json:"scope"`
	Discover     bool   `json:"discover"`
	Regions      int    `json:"regions"`
	Pending      int    `json:"pending"`
	Masks        int    `json:"masks"`
	ValueMasks   int    `json:"valueMasks"`
	Dates        bool   `json:"dates"`
	Allow        int    `json:"allow"`
	Issues       int    `json:"issues"`
	State        bool   `json:"state"`
	Dialog       bool   `json:"dialog"`
	IgnoreTime   string `json:"ignoreTime"`
	DefaultMasks bool   `json:"defaultMasks"`
	MaxTiles     int    `json:"maxTiles"`
	Timeout      int    `json:"timeout"`
}

func (c *Config) Summary() (ConfigSummary, error) {
	if c == nil || !validConfigName(strings.TrimSpace(c.Scenario)) {
		return ConfigSummary{}, errors.New("请设置脱敏场景名")
	}
	before, err := parseSceneURL(c.Before)
	if err != nil {
		return ConfigSummary{}, err
	}
	after, err := parseSceneURL(c.After)
	if err != nil {
		return ConfigSummary{}, err
	}
	options, err := c.MaskOptions.Normalize()
	if err != nil {
		return ConfigSummary{}, err
	}
	scope := c.Scope
	if scope == "" {
		scope = "auto"
	}
	if scope != "auto" && scope != "page" && scope != "dialog" {
		return ConfigSummary{}, errConfigJSON
	}
	return ConfigSummary{
		Scenario: strings.TrimSpace(c.Scenario), Before: before.origin, After: after.origin,
		Scope: scope, Discover: c.Regions == nil, Regions: len(c.Regions), Pending: len(c.Pending),
		Masks: len(c.Masks), ValueMasks: len(options.ValueMasks.Rules), Dates: options.ValueMasks.Dates,
		Allow: len(c.Allow), Issues: len(c.DiscoveryIssues), State: c.State != nil,
		Dialog: len(c.DialogSelector) == 2, IgnoreTime: options.IgnoreTime,
		DefaultMasks: options.DefaultMasks, MaxTiles: min(c.MaxTiles, 100), Timeout: min(c.Timeout, 600),
	}, nil
}
