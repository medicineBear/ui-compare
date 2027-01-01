package edge

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/capture"
	"ui-compare/internal/fixtures"
)

func TestDemoRejectsForeignSite(t *testing.T) {
	for _, site := range []*fixtures.Site{nil, {}, {Before: "http://127.0.0.1/", After: "http://localhost/"}} {
		if m, access, err := StartDemo(t.Context(), site, true); err != errDemo || m != nil || access.Confirmed {
			t.Fatal("unverified fixture accepted")
		}
	}
	site, err := fixtures.New(false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer site.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := StartDemo(ctx, site, true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	site.Allow[0] = "http://localhost/"
	if _, _, err := StartDemo(t.Context(), site, true); err != errDemo {
		t.Fatal("mutated allowlist accepted")
	}
}

func TestLocalDemo(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("set UI_COMPARE_EDGE=1 for isolated Edge integration test")
	}
	for _, tc := range []struct {
		name                   string
		complex, login, dialog bool
	}{
		{"simple", false, false, false}, {"orders", true, false, false}, {"login-dialog", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			site, err := fixtures.New(tc.complex, tc.login, tc.dialog)
			if err != nil {
				t.Fatal(err)
			}
			defer site.Close()
			temp := t.TempDir()
			for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
				t.Setenv(key, temp)
			}
			m, access, err := StartDemo(ctx, site, true)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Shutdown()
			if !access.Confirmed || !m.active.state.Managed || access.Before == access.After {
				t.Fatal("missing dedicated browser or binding")
			}
			if tc.login {
				steps := site.Steps()
				if !slices.Equal(steps["before"], []string{"login", "home", "orders"}) || !slices.Equal(steps["after"], []string{"login", "orders"}) {
					t.Fatalf("unexpected simulated login steps %v", steps)
				}
			}
			err = m.withLive(ctx, access, 30*time.Second, func(r *liveRun) error {
				if err := r.automatic("auto", [2]string{}); err != nil {
					return err
				}
				var data [2]inventory
				for i, p := range r.pages {
					if (p.scope.root != "") != tc.dialog {
						t.Fatal("incorrect dialog scope")
					}
					in, err := p.discover()
					if err != nil {
						return err
					}
					data[i] = in
					want, frameCount := 1, 2
					if tc.complex {
						want, frameCount = 10, 2*(3+i)
						if tc.dialog {
							want, frameCount = 2, 3+i
						}
					}
					if len(in.items) != want || in.frames != frameCount {
						t.Fatalf("side %d got %d items, %d frames", i, len(in.items), in.frames)
					}
					if !tc.complex {
						grid := in.items[0]
						if grid.meta.Viewport != [2]int{840, 620} || grid.insets != [4]int{40, 100, 0, 0} {
							t.Fatalf("unexpected grid viewport %v or insets %v", grid.meta.Viewport, grid.insets)
						}
					}
				}
				pairs, pending := capture.Match(data[0].candidates(), data[1].candidates())
				if !tc.complex {
					if len(pairs) != 1 || len(pending) != 0 {
						t.Fatal("simple grid mismatch")
					}
					return r.guard()
				}
				var truth [2][]string
				for i, in := range data {
					for _, item := range in.items {
						if strings.Contains(item.selector, "data-oracle") || strings.Contains(item.selector, "dynamic-") || item.doc == nil {
							t.Fatal("unstable region selector or skipped fixture")
						}
						var value string
						if err := item.doc.value(item.id, `function(){return this.getAttribute("data-oracle")||""}`, &value); err != nil {
							return err
						}
						truth[i] = append(truth[i], value)
					}
				}
				if score := fixtures.Grade(pairs, pending, truth, tc.dialog); !score.Passed {
					t.Fatalf("incorrect region matches %+v", score)
				}
				return r.guard()
			})
			if err != nil {
				t.Fatal(err)
			}
			m.Shutdown()
			files, err := os.ReadDir(temp)
			if err != nil {
				t.Fatal(err)
			}
			for _, file := range files {
				if strings.HasPrefix(file.Name(), "UICompare-demo-") {
					t.Fatal("demo profile remained after shutdown")
				}
			}
		})
	}
}
