package fixtures

import (
	"encoding/json"
	"html"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"ui-compare/internal/capture"
)

// Parse only the known generated tags in this test. Layout, visibility and
// actual selector resolution are covered separately by edge.TestLocalDemo.
var (
	orderTags = regexp.MustCompile(`<iframe [^>]+>|<div [^>]*data-oracle="[^"]+"[^>]*>`)
	attrs     = regexp.MustCompile(`([a-z-]+)="([^"]*)"`)
	spans     = regexp.MustCompile(`<span id="([^"]+)">([^<]+)</span>`)
)

type trialItem struct {
	candidate capture.Candidate
	oracle    string
}

func extract(t *testing.T, doc string, site *Site, context []string) (items []trialItem) {
	t.Helper()
	if len(context) > 4 {
		t.Fatal("unexpected frame depth")
	}
	refs := map[string]string{}
	for _, span := range spans.FindAllStringSubmatch(doc, -1) {
		refs[span[1]] = span[2]
	}
	for _, tag := range orderTags.FindAllString(doc, -1) {
		a := map[string]string{}
		for _, attr := range attrs.FindAllStringSubmatch(tag, -1) {
			a[attr[1]] = html.UnescapeString(attr[2])
		}
		if strings.HasPrefix(tag, "<iframe") {
			child := a["srcdoc"]
			if site != nil {
				url := a["src"]
				if !site.Owns(url) || (len(context) > 0) != strings.HasPrefix(url, site.Allow[0]+"/") {
					t.Fatal("frame site mismatch")
				}
				child = fetch(t, url, "GET", "", "", 200)
			}
			if child == "" {
				t.Fatal("empty frame")
			}
			items = append(items, extract(t, child, site, append(slices.Clone(context), a["title"]))...)
			continue
		}
		axes := "xy"
		if strings.Contains(tag, "data-line") {
			axes = "x"
		} else if strings.Contains(tag, "data-log") || a["aria-label"] == "详情正文" {
			axes = "y"
		}
		label := a["aria-label"]
		if ref, ok := a["aria-labelledby"]; ok {
			label = refs[ref]
			if label == "" {
				t.Fatal("broken aria-labelledby")
			}
		}
		c := capture.Candidate{Kind: "element", Axes: axes, Label: label, Role: a["role"], Key: a["data-component-code"],
			Viewport: [2]int{398, 176}, Framed: len(context) > 0, Context: context}
		items = append(items, trialItem{c, a["data-oracle"]})
	}
	return items
}

type trial struct {
	pairs   []capture.MatchPair
	pending []capture.Pending
	truth   [2][]string
}

func shuffled(data [2][]trialItem, seed uint64) trial {
	rng := rand.New(rand.NewPCG(1, seed))
	var inputs [2][]capture.Candidate
	var result trial
	for i, list := range data {
		for _, idx := range rng.Perm(len(list)) {
			inputs[i] = append(inputs[i], list[idx].candidate)
			result.truth[i] = append(result.truth[i], list[idx].oracle)
		}
	}
	result.pairs, result.pending = capture.Match(inputs[0], inputs[1])
	return result
}

func TestOfflineAndCrossSiteOrders(t *testing.T) {
	for _, dialog := range []bool{false, true} {
		site := demo(t, true, false, dialog)
		dir := filepath.Join(t.TempDir(), "preview")
		if err := Export(dir, dialog); err != nil {
			t.Fatal(err)
		}
		var data [2][]trialItem
		for i, root := range []string{site.Before, site.After} {
			preview, err := os.ReadFile(filepath.Join(dir, sides[i]+".html"))
			if err != nil {
				t.Fatal(err)
			}
			inline := string(preview)
			if strings.Contains(inline, "http:") || strings.Contains(inline, "https:") || strings.Contains(inline, "data-demo-login") {
				t.Fatal("external address or login in standalone preview")
			}
			live := fetch(t, root, "GET", "", "", 200)
			if dialog {
				_, live, _ = strings.Cut(live, "<dialog ")
				_, inline, _ = strings.Cut(inline, "<dialog ")
			}
			data[i] = extract(t, live, site, nil)
			if !reflect.DeepEqual(extract(t, inline, nil, nil), data[i]) {
				t.Fatal("standalone and multi-origin layouts diverged")
			}
			frames := 0
			for _, item := range data[i] {
				if item.candidate.Framed {
					frames++
					if len(item.candidate.Context) != 3+i {
						t.Fatal("incorrect frame depth")
					}
				}
			}
			if (!dialog && (frames != 2 || len(data[i]) != 10)) || (dialog && (frames != 1 || len(data[i]) != 2)) {
				t.Fatal("wrong template inventory")
			}
		}
		for seed := range uint64(30) {
			run := shuffled(data, seed)
			score := Grade(run.pairs, run.pending, run.truth, dialog)
			want, pending := 7, 6
			if dialog {
				want, pending = 2, 0
			}
			if !score.Passed || len(score.Correct) != want || len(run.pending) != pending {
				t.Fatalf("seed %d %+v", seed, score)
			}
		}
	}
}

func sample(t *testing.T) trial {
	t.Helper()
	var data [2][]trialItem
	for i, side := range sides {
		data[i] = extract(t, orders(nil, side, "", "", false), nil, nil)
	}
	return shuffled(data, 42)
}

func TestScoreRejectsInvalidResults(t *testing.T) {
	check := func(t *testing.T, x trial) Score {
		t.Helper()
		score := Grade(x.pairs, x.pending, x.truth, false)
		if score.Passed {
			t.Fatal("false pass")
		}
		return score
	}
	x := sample(t)
	a, b := &x.pairs[0], &x.pairs[1]
	a.After, b.After = b.After, a.After
	a.Candidates[1], b.Candidates[1] = b.Candidates[1], a.Candidates[1]
	if score := check(t, x); len(score.Wrong) != 2 || len(score.Missed) != 2 {
		t.Fatal("incorrect swap count")
	}
	for name, mutate := range map[string]func(*trial){
		"missing pair":         func(x *trial) { x.pairs = x.pairs[1:] },
		"missing single":       func(x *trial) { x.pending = x.pending[1:] },
		"duplicate pair":       func(x *trial) { x.pairs = append(x.pairs, x.pairs[0]) },
		"duplicate single":     func(x *trial) { x.pending[0] = x.pending[1] },
		"duplicate truth":      func(x *trial) { x.truth[0] = append(x.truth[0], x.truth[0][0]) },
		"missing truth":        func(x *trial) { x.truth[1] = x.truth[1][1:] },
		"invalid side":         func(x *trial) { x.pending[0].Side = "unknown" },
		"invalid category":     func(x *trial) { x.pending[0].Category = "skipped" },
		"invalid pair id":      func(x *trial) { x.pairs[0].Candidates[1] = "R000" },
		"invalid single id":    func(x *trial) { x.pending[0].ID = "R000" },
		"invalid pair index":   func(x *trial) { x.pairs[0].After = -1 },
		"invalid single index": func(x *trial) { x.pending[0].Index = 999 },
	} {
		t.Run(name, func(t *testing.T) { x := sample(t); mutate(&x); check(t, x) })
	}
}

func TestScoreFiles(t *testing.T) {
	x := sample(t)
	score := Grade(x.pairs, x.pending, x.truth, false)
	dir := t.TempDir()
	if err := SaveScore(dir, score); err != nil {
		t.Fatal(err)
	}
	var decoded Score
	raw, err := os.ReadFile(filepath.Join(dir, "matching.json"))
	if err != nil || json.Unmarshal(raw, &decoded) != nil || !reflect.DeepEqual(decoded, score) {
		t.Fatal("score did not round-trip")
	}
	web, err := os.ReadFile(filepath.Join(dir, "matching.html"))
	if err != nil || !strings.Contains(string(web), "正确 7 / 7") || !strings.Contains(string(web), "新版调拨单") {
		t.Fatal("incomplete report")
	}
	x.truth[0][0] = "private-marker"
	x.pairs[0].Match = "private-marker"
	x.pairs[0].Key = "private-marker"
	x.pending[0].Reason = "private-marker"
	score = Grade(x.pairs, x.pending, x.truth, false)
	if score.Passed {
		t.Fatal("unknown candidate accepted")
	}
	score.Issues = append(score.Issues, "<script>invalid()</script>")
	dir = t.TempDir()
	if err := SaveScore(dir, score); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"matching.html", "matching.json"} {
		body, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || strings.Contains(string(body), "private-marker") || strings.Contains(string(body), "<script>") {
			t.Fatal("unsafe score output")
		}
	}
}
