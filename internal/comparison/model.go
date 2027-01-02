// Package comparison compares saved, already redacted evidence without a browser.
package comparison

import (
	"bytes"
	"encoding/json"
	"errors"
)

const maxPixels = 12_000_000

var sides = []string{"before", "after"}

type Options struct {
	Mode           string
	Before, After  string
	Source, Output string
	Folder         *RunFolder
	Threshold      int
	Missing        bool
	// DPI is only used by the pdf mode; zero selects pdfrender.DefaultDPI.
	DPI int
	// Nil keeps the original replay mapping. An empty map removes all pairs.
	Pairs map[string]string
}

// v1 comparison fields. Replay copies the original JSON as well so capture-only
// metadata (including the selected round and scroll positions) survives intact.
type snapshot struct {
	Version    int                `json:"version"`
	Scenario   string             `json:"scenario"`
	Side       string             `json:"side"`
	Regions    map[string]*region `json:"regions"`
	Errors     []string           `json:"errors"`
	Inventory  []any              `json:"inventory"`
	Env        any                `json:"env,omitempty"`
	IgnoreTime string             `json:"ignoreTime,omitempty"`
	Planned    []string           `json:"plannedRegions,omitempty"`
	ValueMasks *MaskStats         `json:"valueMasks,omitempty"`
	Skipped    []SkippedFrame     `json:"skippedFrames,omitempty"`
}

type SkippedFrame struct {
	Index  int    `json:"index"`
	Reason string `json:"reason"`
}

type MaskStats struct {
	Dates bool  `json:"dates"`
	Count int   `json:"ruleCount"`
	Hits  []int `json:"hits"`
}

// v1 records refer to rules by number. Reject raw rule text before copying
// the snapshot, even if a configuration was accidentally used as evidence.
func (m *MaskStats) UnmarshalJSON(data []byte) error {
	type stats MaskStats
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode((*stats)(m))
}

type region struct {
	Size          []int           `json:"size"`
	Tiles         []tile          `json:"tiles"`
	Issues        []string        `json:"issues"`
	Unknown       bool            `json:"unknown,omitempty"`
	Bounds        []int           `json:"bounds,omitempty"`
	Insets        []int           `json:"insets,omitempty"`
	FixedIncluded *bool           `json:"fixedIncluded,omitempty"`
	Single        *Single         `json:"single,omitempty"`
	Attempts      json.RawMessage `json:"attempts,omitempty"`
	Selected      int             `json:"selectedAttempt,omitempty"`
}

type tile struct {
	File    string      `json:"file"`
	X       int         `json:"x"`
	Y       int         `json:"y"`
	Corners [][]float64 `json:"corners,omitempty"`
	Clip    []int       `json:"clip,omitempty"`
	Scroll  []float64   `json:"scroll,omitempty"`
}

// Zero is an actual coordinate, so a missing or null offset must not decode
// as a tile at the origin.
func (t *tile) UnmarshalJSON(data []byte) error {
	type fields tile
	v := struct {
		*fields
		X *int `json:"x"`
		Y *int `json:"y"`
	}{fields: (*fields)(t)}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if v.X == nil || v.Y == nil {
		return errors.New("分块缺少坐标")
	}
	t.X, t.Y = *v.X, *v.Y
	return nil
}

type Single struct {
	ID       string `json:"id"`
	Side     string `json:"side"`
	Category string `json:"category"`
}

type Result struct {
	ReportIdentity   *ReportIdentity           `json:"-"`
	Dir              string                    `json:"-"`
	Run              string                    `json:"run"`
	Scenario         string                    `json:"scenario"`
	Status           string                    `json:"status"`
	ComparisonStatus string                    `json:"comparisonStatus"`
	Verdict          string                    `json:"verdict"`
	Threshold        int                       `json:"threshold"`
	Engine           string                    `json:"engine"`
	Elapsed          float64                   `json:"elapsed"`
	EvidenceBytes    int64                     `json:"evidenceBytes"`
	Errors           []string                  `json:"errors"`
	Regions          []*Row                    `json:"regions"`
	Environment      any                       `json:"environment"`
	IgnoreTime       string                    `json:"ignoreTime"`
	ManualPairs      map[string]string         `json:"manualPairs"`
	SingleCounts     map[string]int            `json:"singleCounts"`
	ScrollCoverage   map[string]ProgressCount  `json:"scrollCoverage"`
	Inventory        map[string][]any          `json:"inventory"`
	SkippedFrames    map[string][]SkippedFrame `json:"skippedFrames"`
	ValueMasks       map[string]*MaskStats     `json:"valueMasks"`
	Precheck         json.RawMessage           `json:"precheck,omitempty"`
	// Report-only presentation flags, derived from the run directory and rows.
	HasSingle   bool `json:"-"`
	HasPairings bool `json:"-"`
	HasMatching bool `json:"-"`
}

type ProgressCount struct {
	Planned int `json:"planned"`
	Full    int `json:"full"`
}

type Row struct {
	Key        string               `json:"key"`
	Single     *Single              `json:"single,omitempty"`
	Issues     []string             `json:"issues"`
	Sides      map[string]*Evidence `json:"sides"`
	Layout     bool                 `json:"layout"`
	Comparable int                  `json:"comparablePixels"`
	Changed    *int                 `json:"changed"`
	Boxes      [][4]int             `json:"boxes"`
	Image      string               `json:"image,omitempty"`
	Details    []Detail             `json:"details,omitempty"`
	// Report-only flag marking the first single-side row for the #single anchor.
	FirstSingle bool `json:"-"`
}

type Detail struct {
	Box   [4]int   `json:"box"`
	Files []string `json:"files"`
}

type Evidence struct {
	Size       []int           `json:"size"`
	Bounds     []int           `json:"bounds"`
	Insets     []int           `json:"insets,omitempty"`
	Tiles      int             `json:"tiles"`
	Total      int             `json:"totalPixels"`
	Covered    int             `json:"coveredPixels"`
	Coverage   *float64        `json:"coverage"`
	Comparable *float64        `json:"comparable"`
	Excluded   int             `json:"excluded"`
	Conflicts  int             `json:"conflicts"`
	Image      string          `json:"image"`
	Fixed      *FixedCoverage  `json:"fixedCoverage,omitempty"`
	Attempts   json.RawMessage `json:"attempts,omitempty"`
	Selected   int             `json:"selectedAttempt,omitempty"`
}

type Area struct {
	Total    int      `json:"total"`
	Covered  int      `json:"covered"`
	Coverage *float64 `json:"coverage"`
}

type FixedCoverage struct {
	Area
	Included bool `json:"included"`
	Rows     Area `json:"rows"`
	Columns  Area `json:"columns"`
	Corners  Area `json:"corners"`
}
