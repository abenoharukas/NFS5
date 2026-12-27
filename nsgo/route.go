package main

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

// Route constants matching the Three.js Côte d’Azur route (route.mjs).
const (
	routeStart    = -4000.0
	routeEnd      = 4400.0
	routeDuration = 450.0
)

// RouteStop marks a named landmark along the coastal road.
type RouteStop struct {
	Station float64
	Name    string
}

// routeStops lists the 12 scenic segments from start to finish.
var routeStops = []RouteStop{
	{routeStart, "松林小径"},
	{-3200, "石灰岩山口"},
	{-2330, "山腰拱廊"},
	{-1520, "悬崖公路"},
	{-530, "海湾长坡"},
	{-160, "货轮海湾"},
	{305, "渔村码头"},
	{530, "渔村出口"},
	{1190, "山间花田"},
	{2180, "红岩海岸"},
	{3150, "海角灯塔"},
	{3810, "落日长湾"},
}

// quickJumpStops exposes 5 scenic jump presets mapped to keys 1–5.
var quickJumpStops = []RouteStop{
	{routeStart, "松林起点"},
	{-2330, "山腰拱廊"},
	{-160, "货轮海湾"},
	{305, "渔村码头"},
	{2180, "红岩海岸"},
}

var routeHeights = [][2]float64{
	{-4200, 44}, {-3650, 54}, {-2900, 102}, {-2350, 86}, {-1540, 47},
	{-880, 61}, {260, 5}, {580, 5}, {1350, 55}, {1810, 49},
	{2340, 28}, {2790, 54}, {3300, 17}, {3700, 32}, {4450, 8},
}

var (
	routeMetres  []float64
	routeSeconds []float64
	routeSecScale float64
)

func init() {
	n := int(routeEnd-routeStart) + 1
	routeMetres = make([]float64, n)
	routeSeconds = make([]float64, n)
	for i := 1; i < n; i++ {
		s0 := routeStart + float64(i-1)
		s1 := s0 + 1
		dx := routeX(s1) - routeX(s0)
		dy := routeY(s1) - routeY(s0)
		d := math.Sqrt(1 + dx*dx + dy*dy)
		curv := math.Abs(routeX(s1+1) - 2*routeX(s1) + routeX(s0))
		weight := 1.0 + 0.65*routeBay(s1) + 0.22*routeInland(s1) + 16.0*curv
		routeMetres[i] = routeMetres[i-1] + d
		routeSeconds[i] = routeSeconds[i-1] + d*weight
	}
	routeSecScale = routeDuration / routeSeconds[n-1]
}

func routeElapsed(s float64) float64 {
	if s <= routeStart {
		return 0
	}
	if s >= routeEnd {
		return routeDuration
	}
	idx := s - routeStart
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return routeSeconds[lo] * routeSecScale
	}
	f := idx - float64(lo)
	return (routeSeconds[lo]*(1-f) + routeSeconds[hi]*f) * routeSecScale
}

func routeStation(t float64) float64 {
	if t <= 0 {
		return routeStart
	}
	if t >= routeDuration {
		return routeEnd
	}
	goal := t / routeSecScale
	lo, hi := 0, len(routeSeconds)-1
	for hi-lo > 1 {
		mid := (lo + hi) >> 1
		if routeSeconds[mid] <= goal {
			lo = mid
		} else {
			hi = mid
		}
	}
	span := routeSeconds[hi] - routeSeconds[lo]
	frac := 0.0
	if span > 1e-9 {
		frac = (goal - routeSeconds[lo]) / span
	}
	return routeStart + float64(lo) + frac
}

func smoothstep(a, b, s float64) float64 {
	t := (s - a) / (b - a)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return t * t * (3 - 2*t)
}

func routeInland(s float64) float64 {
	return 1 - smoothstep(-2590, -2220, s) + smoothstep(960, 1250, s) - smoothstep(1860, 2200, s)
}

func routeBay(s float64) float64 {
	return smoothstep(-440, 285, s) - smoothstep(563, 1100, s)
}

func routeX(s float64) float64 {
	harbour := smoothstep(10, 300, s) - smoothstep(530, 880, s)
	return (1-harbour)*(65*math.Sin(s/165)+17*math.Sin(s/47)+9*math.Sin(s/95)) + harbour*(s-424)*0.24
}

func routeY(s float64) float64 {
	for i := 1; i < len(routeHeights); i++ {
		a, h := routeHeights[i-1][0], routeHeights[i-1][1]
		b, k := routeHeights[i][0], routeHeights[i][1]
		if s <= b {
			return h + (k-h)*smoothstep(a, b, s)
		}
	}
	return routeHeights[len(routeHeights)-1][1]
}

// routePos returns the world-space centerline point at longitudinal station s (meters).
// World coordinates are right-handed Y-up with road travel toward -Z.
func routePos(s float64) math3d.Vec3 {
	return math3d.Vec3{
		X: float32(routeX(s)),
		Y: float32(routeY(s)),
		Z: float32(-s),
	}
}

// routeTangent returns the unit forward tangent at station s.
func routeTangent(s float64) math3d.Vec3 {
	p0 := routePos(s - 1.5)
	p1 := routePos(s + 1.5)
	return p1.Sub(p0).Norm()
}

// routeDistance returns arc length in meters from routeStart to station s.
func routeDistance(s float64) float64 {
	if s <= routeStart {
		return 0
	}
	if s >= routeEnd {
		return routeMetres[len(routeMetres)-1]
	}
	idx := s - routeStart
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return routeMetres[lo]
	}
	f := idx - float64(lo)
	return routeMetres[lo]*(1-f) + routeMetres[hi]*f
}

// routeTotalDistance returns the full track length in meters (~8980 m).
func routeTotalDistance() float64 {
	return routeMetres[len(routeMetres)-1]
}

// routeDistrict returns the display name of the section containing station s.
func routeDistrict(s float64) string {
	name := routeStops[0].Name
	for _, st := range routeStops {
		if s >= st.Station {
			name = st.Name
		} else {
			break
		}
	}
	return name
}

// routeCurvature estimates horizontal curvature around station s for autopilot braking.
func routeCurvature(s float64) float64 {
	d := 2.0
	x0 := routeX(s - d)
	x1 := routeX(s)
	x2 := routeX(s + d)
	return math.Abs(x2-2*x1+x0) / (d * d)
}

// yawQuat returns a quaternion facing horizontal direction forward (local -Z is forward).
func yawQuat(forward math3d.Vec3) math3d.Quat {
	yaw := float32(math.Atan2(float64(-forward.X), float64(-forward.Z)))
	return math3d.QuatFromAxisAngle(math3d.Vec3Up(), yaw)
}
