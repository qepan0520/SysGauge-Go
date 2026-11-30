package ui

import (
	"math"
	"testing"
	"time"

	"github.com/qepan0520/SysGauge-Go/internal/win32"
)

func f64(v float64) *float64 { return &v }

func TestAppendFirstPointDoesNotPanicAndFollows(t *testing.T) {
	chart := NewChart(false)
	chart.SetWindow(60)
	chart.Append(1000, f64(10), f64(20))

	if len(chart.X) != 1 || chart.X[0] != 0 {
		t.Fatalf("X = %v, want [0]", chart.X)
	}
	if chart.ViewMax != 0 || chart.ViewMin != 0 {
		t.Fatalf("first view range = %v..%v, want 0..0", chart.ViewMin, chart.ViewMax)
	}

	chart.Append(1030, f64(30), nil)
	if chart.X[1] != 30 {
		t.Fatalf("second X = %v, want 30", chart.X[1])
	}
	if !math.IsNaN(chart.Mem[1]) {
		t.Fatal("nil memory must become NaN")
	}
	if chart.ViewMax != 30 {
		t.Fatalf("ViewMax = %v, want 30", chart.ViewMax)
	}
	if chart.ViewMin < 0 {
		t.Fatalf("ViewMin = %v, must not be negative while following", chart.ViewMin)
	}
}

func TestClearingResetsTheTimeline(t *testing.T) {
	chart := NewChart(false)
	chart.Append(5000, f64(1), f64(2))
	chart.Clear()
	chart.Append(9000, f64(3), f64(4))
	if chart.X[0] != 0 {
		t.Fatalf("first point after clear = %v, want 0", chart.X[0])
	}
}

func TestZoomAndPanKeepFollowingState(t *testing.T) {
	chart := NewChart(false)
	chart.SetWindow(60)
	for i := 0; i < 120; i++ {
		chart.Append(1000+float64(i), f64(float64(i%50)), f64(40))
	}
	last := chart.X[len(chart.X)-1]

	span := chart.ViewMax - chart.ViewMin
	pivot := chart.ViewMin + span/2
	chart.Zoom(0.5, pivot)
	if newSpan := chart.ViewMax - chart.ViewMin; newSpan >= span {
		t.Fatalf("zoom in did not narrow the range: %v -> %v", span, newSpan)
	}
	if chart.Follow {
		t.Fatal("zooming into the middle must stop following the right edge")
	}

	before := chart.ViewMin
	chart.PanPixels(200, 600)
	if chart.ViewMin == before {
		t.Fatal("pan had no effect")
	}

	chart.ResetView()
	if !chart.Follow {
		t.Fatal("reset must resume following")
	}
	if chart.ViewMax != last {
		t.Fatalf("reset ViewMax = %v, want %v", chart.ViewMax, last)
	}
}

func TestSetHoverFindsNearestPoint(t *testing.T) {
	chart := NewChart(false)
	for i := 0; i < 10; i++ {
		chart.Append(1000+float64(i), f64(float64(i)), f64(float64(i)))
	}
	if !chart.SetHover(4.4) {
		t.Fatal("hover should find a point")
	}
	if chart.HoverIdx != 4 {
		t.Fatalf("hover index = %d, want 4", chart.HoverIdx)
	}
	if chart.SetHover(-10) {
		t.Fatal("hover outside the data range must return false")
	}
	if chart.Hovering {
		t.Fatal("Hovering must be cleared outside the data range")
	}
}

func TestBuildPathsHandlesGapsAndDecimation(t *testing.T) {
	x := make([]float64, 0, 4000)
	cpu := make([]float64, 0, 4000)
	for i := 0; i < 4000; i++ {
		x = append(x, float64(i))
		if i >= 1000 && i < 1100 {
			cpu = append(cpu, math.NaN())
			continue
		}
		cpu = append(cpu, float64(i%100))
	}
	plot := Rect{X: 0, Y: 0, W: 400, H: 200}

	paths := buildPaths(x, cpu, 0, 3999, plot, 0, 100)
	if len(paths) < 2 {
		t.Fatalf("expected the NaN gap to split the line, got %d paths", len(paths))
	}
	points := 0
	for _, path := range paths {
		points += len(path)
		if len(path) > plot.W*8 {
			t.Fatalf("decimation kept too many points: %d", len(path))
		}
	}
	if points == 0 {
		t.Fatal("no points were produced")
	}
}

func TestBuildPathsBreaksTheLineAcrossSleepGaps(t *testing.T) {
	x := []float64{0, 1, 2, 3, 4, 5, 6, 4000, 4001, 4002}
	cpu := []float64{10, 20, 30, 40, 50, 60, 70, 80, 81, 82}
	plot := Rect{X: 0, Y: 0, W: 400, H: 200}

	paths := buildPaths(x, cpu, 0, 4002, plot, 0, 100)
	if len(paths) != 2 {
		t.Fatalf("sleep gap must split the line into 2 paths, got %d", len(paths))
	}
	if len(paths[0]) != 7 || len(paths[1]) != 3 {
		t.Fatalf("path lengths = %d, %d, want 7, 3", len(paths[0]), len(paths[1]))
	}
}

func TestBuildPathsKeepsNaNSegmentsIndependent(t *testing.T) {
	x := []float64{0, 1, 2, 3, 4, 5, 6}
	cpu := []float64{10, 20, 30, math.NaN(), 50, 60, 70}
	plot := Rect{X: 0, Y: 0, W: 400, H: 200}

	paths := buildPaths(x, cpu, 0, 6, plot, 0, 100)
	if len(paths) != 2 {
		t.Fatalf("NaN gap must split the line into 2 paths, got %d", len(paths))
	}
	if len(paths[0]) != 3 || len(paths[1]) != 3 {
		t.Fatalf("path lengths = %d, %d, want 3, 3", len(paths[0]), len(paths[1]))
	}
	if got, want := paths[0][0].Y, 180.0; got != want {
		t.Fatalf("first path was overwritten by the second: Y = %v, want %v", got, want)
	}
}

func TestClipSegmentKeepsCurvesInsideThePlot(t *testing.T) {
	plot := Rect{X: 10, Y: 20, W: 100, H: 50}

	x0, y0, x1, y1, ok := clipSegment(0, 0, 1000, 1000, plot)
	if !ok || x0 != 20 || y0 != 20 || x1 != 70 || y1 != 70 {
		t.Fatalf("diagonal clip = (%v,%v)-(%v,%v,%v), want (20,20)-(70,70)", x0, y0, x1, y1, ok)
	}
	if _, _, _, _, ok := clipSegment(-1000, 5, 1000, 5, plot); ok {
		t.Fatal("a segment above the plot must be dropped")
	}
	if _, _, _, _, ok := clipSegment(200, 0, 300, 100, plot); ok {
		t.Fatal("a segment right of the plot must be dropped")
	}
	x0, y0, x1, y1, ok = clipSegment(50, -10, 50, 500, plot)
	if !ok || x0 != 50 || y0 != 20 || x1 != 50 || y1 != 70 {
		t.Fatalf("vertical clip = (%v,%v)-(%v,%v,%v), want (50,20)-(50,70)", x0, y0, x1, y1, ok)
	}
}

func TestDrawChartClipsCurvesToPlotArea(t *testing.T) {
	theme := LightTheme()
	surf := win32.NewSurface()
	if !surf.Resize(320, 240) {
		t.Skip("drawing surface unavailable")
	}
	defer surf.Free()
	surf.Fill(theme.Panel)
	paint := &win32.Paint{}
	paint.Ensure(surf.W, surf.H)

	chart := NewChart(false)
	chart.SetWindow(60)
	for i := 0; i < 60; i++ {
		chart.Append(1000+float64(i), f64(50), f64(40))
	}
	// Keep the view over the dense samples, then add one point far beyond it
	// (the sleep/resume situation that used to shoot the curve across the UI).
	chart.Follow = false
	chart.ViewMin, chart.ViewMax = 0, 59
	chart.Append(4600, f64(50), f64(40))

	plot := Rect{X: 60, Y: 40, W: 200, H: 160}
	(&Ctx{S: surf, P: paint, T: theme, Scale: 1}).DrawChart(chart, plot)

	packed := uint32(0xFF)<<24 | uint32(theme.CPU.R)<<16 | uint32(theme.CPU.G)<<8 | uint32(theme.CPU.B)
	inside := 0
	for y := 0; y < surf.H; y++ {
		for x := 0; x < surf.W; x++ {
			if surf.Pix[y*surf.W+x] != packed {
				continue
			}
			if x < plot.X || x >= plot.Right() || y < plot.Y || y >= plot.Bottom() {
				t.Fatalf("CPU curve painted outside the plot at (%d,%d)", x, y)
			}
			inside++
		}
	}
	if inside == 0 {
		t.Fatal("CPU curve was not drawn inside the plot")
	}
}

func TestAutoScaleRangeCoversVisibleData(t *testing.T) {
	chart := NewChart(false)
	chart.SetWindow(10)
	chart.SetAutoScale(true)
	for i := 0; i < 30; i++ {
		chart.Append(1000+float64(i), f64(float64(40+i%10)), f64(50))
	}
	chart.updateRange(Rect{X: 0, Y: 0, W: 400, H: 200})
	if !chart.showLowHigh {
		t.Fatal("auto scale markers are missing")
	}
	if chart.yMin >= chart.lowVal || chart.yMax <= chart.highVal {
		t.Fatalf("range %v..%v does not contain %v..%v", chart.yMin, chart.yMax, chart.lowVal, chart.highVal)
	}
	if chart.yMin < 0 || chart.yMax > 100 {
		t.Fatalf("auto range escaped 0..100: %v..%v", chart.yMin, chart.yMax)
	}
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		duration time.Duration
		want     string
	}{
		{5 * time.Second, "5 s"},
		{65 * time.Second, "1 min 5 s"},
		{3665 * time.Second, "1 h 1 min 5 s"},
	}
	for _, item := range cases {
		if got := formatDuration(item.duration); got != item.want {
			t.Fatalf("formatDuration(%v) = %q, want %q", item.duration, got, item.want)
		}
	}
}
