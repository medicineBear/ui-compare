package capture

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func gridCandidate() Candidate {
	return Candidate{Kind: "element", Axes: "xy", Viewport: [2]int{840, 620}}
}

func TestMatchPriorities(t *testing.T) {
	a, b := gridCandidate(), gridCandidate()
	a.Key, b.Key = "A", "B"
	a.Label, b.Label = "已付款", "待处理"
	x, y := b, a
	x.Label, y.Label = a.Label, b.Label
	y.Framed, y.Axes = true, "x"
	pairs, pending := Match([]Candidate{a, b}, []Candidate{x, y})
	if len(pairs) != 2 || len(pending) != 0 || pairs[0].After != 1 || pairs[1].After != 0 || pairs[0].Key != "Auto-R001" || pairs[0].Match != "业务键" || pairs[0].Candidates != [2]string{"R001", "R002"} {
		t.Fatalf("unexpected key match %+v, %+v", pairs, pending)
	}
	// A lower rank cannot claim a region that already has a key match.
	b.Key = ""
	y.Label = b.Label
	pairs, pending = Match([]Candidate{a, b}, []Candidate{y})
	if len(pairs) != 1 || pairs[0].Before != 0 || len(pending) != 1 || pending[0].Category != "ambiguous" {
		t.Fatal(pairs, pending)
	}
}

func TestMatchUniquenessAndSkip(t *testing.T) {
	c := gridCandidate()
	a, b := c, c
	a.Label, b.Label = "同名", "同名"
	pairs, pending := Match([]Candidate{a, b}, []Candidate{a, b})
	if len(pairs) != 0 || len(pending) != 4 {
		t.Fatal("matched by position")
	}
	for _, p := range pending {
		if p.Category != "ambiguous" || p.Key != "Single-"+p.Side+"-"+p.ID {
			t.Fatal(p)
		}
	}
	b.Skip = "当前不可见"
	pairs, pending = Match([]Candidate{a, b}, []Candidate{a})
	if len(pairs) != 0 || len(pending) != 3 || pending[1].Category != "skipped" || pending[1].Reason != b.Skip || pending[2].Category != "ambiguous" {
		t.Fatal(pairs, pending)
	}
	a, b = c, c
	a.Key, b.Key = "A", "B"
	a.Label, b.Label = "未入库", "未入库"
	pairs, pending = Match([]Candidate{a}, []Candidate{b})
	if len(pairs) != 0 || len(pending) != 2 || pending[0].Category != "removed" || pending[1].Category != "added" {
		t.Fatal(pairs, pending)
	}
}

func TestMatchStructuralLimits(t *testing.T) {
	a := gridCandidate()
	a.Viewport = [2]int{100, 200}
	cases := []struct {
		edit     func(*Candidate)
		match    string
		category string
	}{
		{func(c *Candidate) { c.Viewport = [2]int{65, 130} }, "唯一滚动类型", ""},
		{func(c *Candidate) { c.Viewport = [2]int{64, 131} }, "", "ambiguous"},
		{func(c *Candidate) { c.Viewport = [2]int{100, 129} }, "", "ambiguous"},
		{func(c *Candidate) { c.Framed = true }, "", "removed"},
		{func(c *Candidate) { c.Kind = "document" }, "", "removed"},
		{func(c *Candidate) { c.Role = "table" }, "", "removed"},
		{func(c *Candidate) { c.Axes = "x" }, "", "removed"},
		{func(c *Candidate) { c.Context = []string{"仓库"} }, "", "ambiguous"},
	}
	for i, tc := range cases {
		b := a
		tc.edit(&b)
		pairs, pending := Match([]Candidate{a}, []Candidate{b})
		if tc.match != "" {
			if len(pairs) != 1 || pairs[0].Match != tc.match || len(pending) != 0 {
				t.Errorf("case %d: %+v %+v", i, pairs, pending)
			}
		} else if len(pairs) != 0 || len(pending) != 2 || pending[0].Category != tc.category {
			t.Errorf("case %d: %+v %+v", i, pairs, pending)
		}
	}
}

func TestMatchContextIsStructuralAndPrivate(t *testing.T) {
	a, b := gridCandidate(), gridCandidate()
	a.Label, b.Label = "private-label", "private-label"
	a.Framed, b.Framed = true, true
	a.Context = []string{"private-frame", "A\x00B"}
	b.Context = []string{"private-frame\x00A", "B"}
	x, y := b, a
	x.Context = []string{"", "private-frame\x00A", "", "B"}
	pairs, pending := Match([]Candidate{a, b}, []Candidate{x, y})
	if len(pairs) != 2 || len(pending) != 0 || pairs[0].After != 1 || pairs[1].After != 0 || pairs[0].Match != "框架上下文" {
		t.Fatal(pairs, pending)
	}
	a.Role, a.Key = "private-role", "private-key"
	data, err := json.Marshal([]any{a, b, pairs, pending})
	if err != nil || strings.Contains(string(data), "private") {
		t.Fatal("business metadata escaped")
	}
}

// The benchmark has seven unambiguous regions, two interchangeable copies,
// one addition and one removal. Shuffle each side independently to check that
// a correct count can never hide swapped identities.
func TestMatchOrdersAcrossReordering(t *testing.T) {
	type sample struct {
		name string
		c    Candidate
	}
	orders := func(after bool) []sample {
		var items []sample
		for _, name := range []string{"overview", "overview2", "east", "west", "paid", "open", "log", "copy1", "copy2", "different"} {
			c := gridCandidate()
			switch name {
			case "overview", "overview2":
				c.Key = name
			case "east", "west":
				c.Label = "明细"
				c.Framed = true
				c.Context = []string{name}
				if after {
					c.Context = []string{"", name, ""}
				}
			case "paid", "open":
				c.Label = name
			case "log":
				c.Axes = "y"
			case "different":
				c.Key = fmt.Sprint(after)
			}
			items = append(items, sample{name, c})
		}
		return items
	}
	rng := rand.New(rand.NewPCG(1, 2))
	shuffle := func(items []sample) []Candidate {
		rng.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
		cs := make([]Candidate, len(items))
		for i, item := range items {
			cs[i] = item.c
		}
		return cs
	}
	for range 100 {
		before, after := orders(false), orders(true)
		pairs, pending := Match(shuffle(before), shuffle(after))
		if len(pairs) != 7 || len(pending) != 6 {
			t.Fatal(pairs, pending)
		}
		for _, pair := range pairs {
			if before[pair.Before].name != after[pair.After].name {
				t.Fatal("crossed a business identity")
			}
		}
		counts := map[string]int{}
		for _, item := range pending {
			counts[item.Category]++
		}
		if counts["ambiguous"] != 4 || counts["added"] != 1 || counts["removed"] != 1 {
			t.Fatal(counts)
		}
	}
}
