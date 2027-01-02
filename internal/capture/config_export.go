package capture

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"

	"ui-compare/internal/comparison"
)

const autoSceneFile = "scene.auto.local.json"

var errConfigExport = errors.New("无法新建自动配置文件，请检查任务目录、同名文件和磁盘空间")

// The wire type is intentionally separate from Config. Discovery files are
// local and still contain entry paths, but never credentials, dialog labels,
// value rules, CSS attribute values, arbitrary warnings or DOM identifiers.
type autoScene struct {
	Scenario               string            `json:"scenario"`
	Before                 string            `json:"before"`
	After                  string            `json:"after"`
	Allow                  []string          `json:"allow"`
	Scope                  string            `json:"scope"`
	DialogSelector         map[string]string `json:"dialogSelector,omitempty"`
	RequiresDialogSelector bool              `json:"requiresDialogSelector,omitempty"`
	IgnoreTime             string            `json:"ignoreTime"`
	DefaultMasks           bool              `json:"defaultMasks,omitempty"`
	ValueMasks             struct {
		Dates bool `json:"dates"`
	} `json:"valueMasks"`
	RequiresValueMasks bool            `json:"requiresValueMasks,omitempty"`
	State              *Rule           `json:"state,omitempty"`
	Masks              []Rule          `json:"masks,omitempty"`
	MaxTiles           int             `json:"maxTiles,omitempty"`
	Timeout            int             `json:"timeout,omitempty"`
	Regions            []Rule          `json:"regions"`
	Pending            []ConfigPending `json:"pending"`
	DiscoveryIssues    []string        `json:"discoveryIssues"`
}

// discover.js emits one nth-of-type path per open shadow root. Retain only
// structural anchors. Empty slots deliberately fail validation until refilled.
var structuralStep = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*:nth-of-type\([1-9][0-9]*\)$`)

func structuralSelector(css string) string {
	switch css {
	case "html", "body", "iframe", "frame", "main", "dialog", "h1", "h2", "h3", "h4", "h5", "h6":
		return css
	}
	for scope := range strings.SplitSeq(css, " >> css=") {
		for step := range strings.SplitSeq(scope, " > ") {
			if !structuralStep.MatchString(step) {
				return ""
			}
		}
	}
	return css
}

// Structural removes non-structural locators from a copy for the local
// discovery file. Never serialize the original target or its business keys.
func (t Target) Structural() Target { return exportTarget(t) }

func exportTarget(t Target) Target {
	t.Selector = structuralSelector(t.Selector)
	t.Frames = slices.Clone(t.Frames)
	for i, css := range t.Frames {
		t.Frames[i] = structuralSelector(css)
	}
	return t
}

func exportRule(r Rule) Rule {
	return Rule{Before: exportTarget(r.Before), After: exportTarget(r.After)}
}

func (c Config) autoScene() (*autoScene, error) {
	if !validConfigName(strings.TrimSpace(c.Scenario)) {
		return nil, errors.New("请设置脱敏场景名")
	}
	urls, err := c.normalizeURLs()
	if err != nil {
		return nil, err
	}
	options, err := c.MaskOptions.Normalize()
	if err != nil {
		return nil, err
	}
	if c.Scope == "" {
		c.Scope = "auto"
	}
	if c.Scope != "auto" && c.Scope != "page" && c.Scope != "dialog" || c.Timeout < 0 || c.MaxTiles < 0 {
		return nil, errConfigJSON
	}
	out := &autoScene{
		Scenario: c.Scenario, Before: urls[0].origin + urls[0].path, After: urls[1].origin + urls[1].path, Allow: c.Allow, Scope: c.Scope,
		IgnoreTime: options.IgnoreTime, DefaultMasks: options.DefaultMasks,
		RequiresValueMasks:     c.RequiresValueMasks || len(options.ValueMasks.Rules) > 0,
		RequiresDialogSelector: c.RequiresDialogSelector, MaxTiles: min(c.MaxTiles, 100), Timeout: min(c.Timeout, 600),
		Regions: make([]Rule, 0, len(c.Regions)), Pending: make([]ConfigPending, 0, len(c.Pending)),
		DiscoveryIssues: discoveryWarnings(len(c.DiscoveryIssues)),
	}
	out.ValueMasks.Dates = options.ValueMasks.Dates
	for side, css := range c.DialogSelector {
		if side != "before" && side != "after" || structuralSelector(css) == "" {
			out.RequiresDialogSelector = true
		}
	}
	if out.RequiresDialogSelector {
		out.Scope = "dialog"
	} else {
		out.DialogSelector = c.DialogSelector
	}
	if c.State != nil {
		state := exportRule(*c.State)
		out.State = &state
	}
	for _, r := range c.Masks {
		out.Masks = append(out.Masks, exportRule(r))
	}
	for i, r := range c.Regions {
		row := exportRule(r)
		row.Key = "Auto-" + CandidateID(i)
		if r.Candidates != [2]string{} {
			for _, id := range r.Candidates {
				if _, ok := candidateIndex(id); !ok {
					return nil, errConfigCandidates
				}
			}
			row.Candidates = r.Candidates
			row.Key = "Auto-" + r.Candidates[0]
			if r.Key == "Manual-"+r.Candidates[0] {
				row.Key = r.Key
			}
		}
		switch r.Match {
		case "业务键", "区域标签", "框架上下文", "唯一滚动类型", "手动配对":
			row.Match = r.Match
		}
		out.Regions = append(out.Regions, row)
	}
	for _, p := range c.Pending {
		meta, err := (pendingFile{Side: p.Side, ID: p.ID, Reason: p.Reason, Category: p.Category}).metadata()
		if err != nil {
			return nil, err
		}
		out.Pending = append(out.Pending, ConfigPending{Pending: meta, Target: exportTarget(p.Target)})
	}
	return out, nil
}

// ExportAuto writes only to a new file inside an existing private task folder.
// Never overwrite evidence, including a pre-existing symbolic link.
func (c *Config) ExportAuto(dir string) error {
	return c.ExportAutoContext(context.Background(), dir)
}

func (c *Config) ExportAutoContext(ctx context.Context, dir string) error {
	if c == nil {
		return errConfigJSON
	}
	out, err := c.autoScene()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil || len(data) > maxConfigBytes {
		return errConfigFile
	}
	root, err := comparison.OutputRoot(ctx, dir)
	if err != nil {
		return errConfigExport
	}
	defer root.Close()
	file, err := root.OpenFile(autoSceneFile, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return errConfigExport
	}
	_, writeErr := file.Write(data)
	if closeErr := file.Close(); writeErr != nil || closeErr != nil {
		_ = root.Remove(autoSceneFile)
		return errConfigExport
	}
	return nil
}
