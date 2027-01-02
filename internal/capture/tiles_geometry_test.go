package capture

import (
	"context"
	"encoding/json"
	"math"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"ui-compare/internal/comparison"
)

func TestTileGeometryNestedClip(t *testing.T) {
	m := Measurement{X: 10, Y: 10, W: 800, H: 600, Width: 2400, Height: 1900, L: 10, T: 10, R: 810, D: 610, SX: 720, SY: 450,
		Corners: [][]float64{{10, 10, 1, 1, 7, 9}}}
	owner := Measurement{X: -30, Y: 10, L: 0, T: 10, R: 800, D: 700, Corners: [][]float64{{-30, 10, 1, 1, 12, 12}}}
	top := Measurement{X: 5, Y: 20, L: 5, T: 20, R: 900, D: 750, Corners: [][]float64{{5, 20, 1, 1, 10, 10}}}
	g := measured(t, m, owner, top)
	if g.Clip != [4]int{5, 40, 785, 640} || g.Offset != [2]int{740, 450} || g.Bounds != [4]int{-15, 40, 800, 600} {
		t.Fatalf("bad ancestor clipping: %+v", g)
	}
	step, err := g.stride([4]int{40, 100, 0, 0})
	if err != nil || step != [2]int{684, 450} {
		t.Fatalf("visible body stride: %v %v", step, err)
	}
	trimmed := g.trim([4]int{40, 100, 0, 0})
	if trimmed.Clip != [4]int{25, 140, 785, 640} || trimmed.Offset != [2]int{760, 550} {
		t.Fatalf("wrong fixed trim: %+v", trimmed)
	}
	want := [][]float64{{-40, -100, 1, 1, 7, 9}, {-50, -110, 1, 1, 12, 12}, {-20, -120, 1, 1, 10, 10}}
	if !reflect.DeepEqual(trimmed.Corners, want) || m.Corners[0][0] != 10 || g.Corners[0][0] != -20 {
		t.Fatalf("moved corner origins: %v", trimmed.Corners)
	}
}

func TestTileGeometryFractionalOrigins(t *testing.T) {
	for _, top := range []float64{80.25, 80.5, 80.75} {
		for _, scroll := range []float64{0, 468, 1280} {
			child := Measurement{W: 840, H: 620, Width: 2440, Height: 1900, R: 840, D: 620, SY: scroll}
			frame := Measurement{X: .25, Y: top, L: .25, T: top, R: 880.25, D: top + 660}
			g := measured(t, child, frame)
			y := 81
			if top == 80.25 {
				y = 80
			}
			if g.Clip != [4]int{0, y, 840, y + 620} || g.Bounds != [4]int{0, y, 840, 620} || g.Offset != [2]int{0, int(scroll)} {
				t.Fatalf("fractional owner lost a row or column: %+v", g)
			}
			frame.D = 695.75
			if measured(t, child, frame).Clip[3] != 695 {
				t.Fatal("partially clipped edge rounded outwards")
			}
		}
	}
}

func TestTileGeometrySeparateSurface(t *testing.T) {
	child := Measurement{X: 5.35, Y: 8.65, L: 5.35, T: 8.65, R: 35.35, D: 38.65, W: 30, H: 30}
	frame := Measurement{X: 10.35, Y: 12.65, L: 10.35, T: 12.65, R: 110.35, D: 112.65, W: 100, H: 100}
	if got := measured(t, child, frame).Clip; got != [4]int{16, 21, 46, 51} {
		t.Fatalf("same surface %v", got)
	}
	frame.SeparateSurface = true
	if got := measured(t, child, frame).Clip; got != [4]int{15, 22, 45, 52} {
		t.Fatalf("independent surfaces %v", got)
	}
	child.L, child.D = 8.2, 35.8
	if got := measured(t, child, frame).Clip; got != [4]int{19, 22, 45, 48} {
		t.Fatalf("ancestor clip %v", got)
	}
}

func TestTileGeometryRejectsUnsupported(t *testing.T) {
	for _, m := range []Measurement{
		{Unsupported: true}, {RTL: true}, {R: math.Inf(1)}, {SX: math.NaN()},
		{Corners: [][]float64{{0, 0, 0, 1, 4, 5}}}, {Corners: [][]float64{{1, 2, 3}}},
	} {
		if _, err := ComposeGeometry(m); err == nil {
			t.Fatalf("accepted %+v", m)
		}
	}
	m := Measurement{W: 40, H: 30, Width: 100, Height: 50, R: 40, D: 30}
	if _, err := ComposeGeometry(m, Measurement{Unsupported: true}); err == nil {
		t.Fatal("accepted rotated parent")
	}
	for _, insets := range [][4]int{{40, 0, 0, 0}, {0, 10, 0, 20}, {-1, 0, 0, 0}, {0, 0, math.MaxInt, 0}} {
		if _, err := measured(t, m).stride(insets); err == nil {
			t.Fatal("accepted invalid fixed bands")
		}
	}
	m.Width = 12_000_000
	if _, err := measured(t, m).stride([4]int{}); err == nil {
		t.Fatal("accepted oversized canvas")
	}
	m.Width, m.L = 100, 38
	if _, err := measured(t, m).stride(fixed); err == nil {
		t.Fatal("fixed edge hid visible body")
	}
}

func TestTileGeometryScripts(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is optional for this browser script unit test")
	}
	// A DOM double for script behavior only. The Node process is never used
	// by the application, and does not substitute for testing actual Edge.
	const fixture = `
    const assert=require('node:assert/strict')
    const innerWidth=100,innerHeight=80
    const document={scrollingElement:null}
    const getComputedStyle=e=>e.computed
    const element={
      isConnected:true,localName:'section',clientLeft:2,clientTop:1,
      clientWidth:40,clientHeight:30,offsetWidth:54,offsetHeight:43,
      scrollLeft:4.5,scrollTop:2,scrollWidth:100,scrollHeight:60,
      getBoundingClientRect:()=>({left:3,top:8,right:57,bottom:51,width:54,height:43}),
      getRootNode:()=>({host:null}),
      scrollTo({left,top,behavior}){ assert.equal(behavior,'instant'); this.scrollLeft=left; this.scrollTop=top },
      computed:{transform:'none',overflowX:'auto',overflowY:'auto',direction:'ltr',
        borderTopLeftRadius:'7px 10px',borderTopRightRadius:'0px',
        borderBottomLeftRadius:'0px',borderBottomRightRadius:'0px',
        borderLeftWidth:'2px',borderRightWidth:'2px',borderTopWidth:'1px',borderBottomWidth:'2px'}
    }
    const expected=measure.call(element)
    assert.deepEqual(expected.gutter,[10,10])
    assert.deepEqual(expected.corners,[[5,9,1,1,5,9]])
    element.computed.scale='1.2'
    assert.equal(measure.call(element).unsupported,true)
    element.computed.scale='none'
    assert.equal(scroll.call(element,50,20),true)
    assert.equal(measure(element).sx,50)
    overlay.call(element)() // occupies space, so no style write
    element.offsetWidth=44; element.offsetHeight=33
    let changed=false
    const style=element.style={
      value:'thin',priority:'',
      setProperty(k,v,p){assert.equal(k,'scrollbar-width');this.value=v;this.priority=p;if(changed)element.clientWidth=v==='none'?41:40},
      getPropertyValue(){return this.value},getPropertyPriority(){return this.priority}
    }
    element.hasAttribute=()=>true
    const cleanup=overlay.call(element)
    assert.equal(style.value,'none')
    assert.equal(cleanup(),true)
    assert.equal(style.value,'thin')
    assert.equal(style.priority,'')
    changed=true
    overlay(element)
    assert.equal(style.value,'thin')
    assert.equal(element.clientWidth,40)
    console.log(JSON.stringify(expected))
    `
	cmd := exec.CommandContext(t.Context(), node, "-")
	cmd.Stdin = strings.NewReader("const measure=" + GeometryJS + ",overlay=" + HideOverlayJS + ",scroll=" + ScrollJS + ";\n" + fixture)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("geometry script: %s", data)
	}
	var m Measurement
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	g := measured(t, m)
	if g.Bounds != [4]int{5, 9, 40, 30} || g.Size != [2]int{100, 60} || g.Offset != [2]int{4, 2} || g.Gutter != [2]float64{10, 10} {
		t.Fatalf("JS to Go geometry mismatch: %+v", g)
	}
}

func TestTileGeometryPersistentDriftAndDisappearingContainer(t *testing.T) {
	dir := t.TempDir()
	source := gridFixture(t)
	origin := source.Measure
	round := 1
	source.Measure = func(ctx context.Context) (Geometry, error) {
		g, err := origin(ctx)
		if round == 3 {
			g.Clip = [4]int{}
		} else if g.Scroll[0] > 0 {
			g.Bounds[2], g.Window[0], g.Clip[2], g.Gutter[0] = 29, 29, 41, 11
		}
		return g, err
	}
	source.OnAttempt = func(_ *comparison.CaptureRegion) error { round++; return nil }
	e, err := ScanTiles(t.Context(), dir, TilePlan{Insets: fixed}, source)
	if err != nil {
		t.Fatal(err)
	}
	a := history(t, e)
	if !e.Unknown || e.Selected != 2 || len(a) != 3 || a[0].After.Gutter[0] != 11 || a[1].Tiles != 1 ||
		a[2].Reason != "重新测量时容器不可见" || len(e.Tiles) != 1 {
		t.Fatalf("drift not retained: %+v", a)
	}
	checkTiles(t, dir, e)
}

func TestTileGeometryRightAndBottomAreReachedOnce(t *testing.T) {
	// Vary both edges of each axis. A final partial step must not reintroduce
	// fixed corner pixels, even when a body is only one CSS pixel wide.
	for width := 1; width <= 9; width++ {
		for left := 0; left < width; left++ {
			for right := 0; right < width-left; right++ {
				for extra := 0; extra <= 18; extra++ {
					m := Measurement{W: width, H: 1, Width: width + extra, Height: 1, R: float64(width), D: 1}
					initial := measured(t, m)
					insets := [4]int{left, 0, right, 0}
					step, err := initial.stride(insets)
					if err != nil {
						t.Fatal(err)
					}
					hits := make([]int, m.Width)
					last := -1
					for x, y := range initial.positions(step) {
						if x <= last || x > extra || y != 0 {
							t.Fatal("duplicate or out-of-range position")
						}
						last = x
						m.SX = float64(x)
						tile := measured(t, m).trim(insets)
						if !tile.insideCanvas() {
							t.Fatal("fixed tile escaped canvas")
						}
						for k := tile.Offset[0]; k < tile.Offset[0]+tile.Clip[2]-tile.Clip[0]; k++ {
							hits[k]++
						}
					}
					if last != extra {
						t.Fatal("missed final position")
					}
					for x, n := range hits {
						if n == 0 || ((x < left || x >= m.Width-right) && n != 1) {
							t.Fatalf("coverage width=%d left=%d right=%d extra=%d hits=%v", width, left, right, extra, hits)
						}
					}
				}
			}
		}
	}
}

func TestTileParentClippingIsPartial(t *testing.T) {
	dir := t.TempDir()
	source := gridFixture(t)
	original := source.Measure
	source.Measure = func(ctx context.Context) (Geometry, error) {
		g, err := original(ctx)
		g.Clip[0] += 3
		g.Offset[0] += 3
		return g, err
	}
	e, err := ScanTiles(t.Context(), dir, TilePlan{Insets: fixed}, source)
	if err != nil {
		t.Fatal(err)
	}
	a := history(t, e)
	if len(a) != 1 || a[0].Reason != clipped || a[0].Covered != 67*50 || a[0].Conflicts != 0 {
		t.Fatalf("clipped pixels claimed as covered: %+v", a)
	}
}
