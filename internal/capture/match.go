package capture

import (
	"fmt"
	"strconv"
	"strings"
)

// Candidate holds only stable structure and metadata from an authorized DOM.
// A nonempty Skip is a fixed diagnostic from the locator or visibility check.
// Business keys and labels must remain in memory.
type Candidate struct {
	Kind     string   `json:"kind"`
	Axes     string   `json:"axes"`
	Viewport [2]int   `json:"viewport"`
	Framed   bool     `json:"framed"`
	Skip     string   `json:"skip,omitempty"`
	Key      string   `json:"-"`
	Label    string   `json:"-"`
	Role     string   `json:"-"`
	Context  []string `json:"-"`
}

// Before, After and Index point back to the caller's private locator arrays.
type MatchPair struct {
	Before     int       `json:"-"`
	After      int       `json:"-"`
	Key        string    `json:"key"`
	Match      string    `json:"match"`
	Candidates [2]string `json:"candidates"`
}

type Pending struct {
	Index    int    `json:"-"`
	Key      string `json:"key"`
	Side     string `json:"side"`
	ID       string `json:"id"`
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

// CandidateID is local to one side and is never used as a matching signal.
func CandidateID(index int) string { return fmt.Sprintf("R%03d", index+1) }

type signature struct {
	kind, key, label, role, axes, context string
	framed                                bool
}

func signatures(c Candidate) [4]signature {
	// Length prefixes preserve distinct paths even if labels contain delimiters.
	var context strings.Builder
	for _, v := range c.Context {
		if v != "" {
			context.WriteString(strconv.Itoa(len(v)))
			context.WriteByte(':')
			context.WriteString(v)
		}
	}
	var result [4]signature
	if c.Key != "" {
		result[0] = signature{kind: c.Kind, key: c.Key}
	}
	if c.Label != "" {
		result[1] = signature{kind: c.Kind, label: c.Label}
	}
	base := signature{kind: c.Kind, key: c.Key, label: c.Label, role: c.Role, axes: c.Axes}
	if context.Len() > 0 {
		result[2] = base
		result[2].context = context.String()
	}
	result[3] = base
	result[3].framed = c.Framed
	return result
}

func compatible(a, b Candidate) bool {
	return a.Key == "" || b.Key == "" || a.Key == b.Key
}

func similarSize(a, b [2]int) bool {
	for i, x := range a {
		y := b[i]
		if min(x, y) <= 0 || float64(min(x, y)) < .65*float64(max(x, y)) {
			return false
		}
	}
	return true
}

// Match uses uniqueness across the entire side, including skipped and previously
// paired candidates. Neither removal of a stronger match nor DOM order can turn
// ambiguous copies into an automatic pair.
func Match(before, after []Candidate) ([]MatchPair, []Pending) {
	items := [2][]Candidate{before, after}
	type row struct {
		keys            [4]signature
		taken, possible bool
	}
	var rows [2][]row
	for side, list := range items {
		rows[side] = make([]row, len(list))
		for i, c := range list {
			rows[side][i].keys = signatures(c)
		}
	}
	pairs := []MatchPair{}
	for rank, reason := range [...]string{"业务键", "区域标签", "框架上下文", "唯一滚动类型"} {
		index := [2]map[signature][]int{{}, {}}
		for side, list := range rows {
			for i, r := range list {
				if k := r.keys[rank]; k != (signature{}) {
					index[side][k] = append(index[side][k], i)
				}
			}
		}
		for i, a := range before {
			left := &rows[0][i]
			k := left.keys[rank]
			for _, j := range index[1][k] {
				b, right := after[j], &rows[1][j]
				if !compatible(a, b) {
					continue
				}
				left.possible, right.possible = true, true
				if len(index[0][k]) != 1 || len(index[1][k]) != 1 || left.taken || right.taken || a.Skip != "" || b.Skip != "" {
					continue
				}
				if rank == 3 && (left.keys[2].context != right.keys[2].context || !similarSize(a.Viewport, b.Viewport)) {
					continue
				}
				left.taken, right.taken = true, true
				ids := [2]string{CandidateID(i), CandidateID(j)}
				pairs = append(pairs, MatchPair{Before: i, After: j, Key: "Auto-" + ids[0], Match: reason, Candidates: ids})
			}
		}
	}
	pending := []Pending{}
	for side, name := range [...]string{"before", "after"} {
		for i, r := range rows[side] {
			if r.taken {
				continue
			}
			category := [2]string{"removed", "added"}[side]
			reason := "另一侧未找到对应区域"
			if skip := items[side][i].Skip; skip != "" {
				category, reason = "skipped", skip
			} else if r.possible {
				category, reason = "ambiguous", "缺少唯一对应区域"
			}
			id := CandidateID(i)
			pending = append(pending, Pending{Index: i, Key: "Single-" + name + "-" + id, Side: name, ID: id, Category: category, Reason: reason})
		}
	}
	return pairs, pending
}
