package main

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
)

// replayFrame stores one 30 Hz snapshot of the R32 for cinema replay.
type replayFrame struct {
	Time       float64
	S          float64
	Offset     float64
	Heading    float64
	Speed      float64
	Steer      float64
	Roll       float64
	Pitch      float64
	Lean       float64
	RPM        float64
	Load       float64
	WheelRoll  float64
	Gear       string
	Brake      bool
	Contact    bool
	FinishTime float64
	HasFinish  bool
	StoppedAt  float64
	HasStopped bool
	Pos        math3d.Vec3
	Rot        math3d.Quat
}

// replayShot defines one camera cut in the automotive replay director.
//
// Cinematography principles:
//  1. Launch Focus ("发车特写" + "侧前领航"): t=0 opens focused directly on the R32 on the starting
//     grid in a low 3/4-front stance, watching it rev, squat, and launch past the lens.
//  2. Big S-Bends ("S弯候车"): Reserved specifically for major S-curves (after launch) where the
//     winding road naturally conceals the approaching R32 for ~1.5s (engine roaring around the blind
//     first bend) before it bursts through the S-inflection and carves the second apex on-screen for >2s!
//  3. Car-Focused Fixed Roadside Tripods ("长焦迎头", "路侧横摇", "弯心定机", "远景送车"): Dominate the
//     film (~80% fixed tripods total) with verified 3D line-of-sight, keeping the R32 in frame from
//     frame 1 across front, 3/4-front, and pure 90° side-profile sweeps while cutting right after the
//     pass so shots never degenerate into repetitive rear views.
type replayShot struct {
	Start     float64
	Name      string
	HasTrip   bool
	CamPos    math3d.Vec3
	BaseFOV   float64
	ZoomTrack bool
	LeadBias  float32
	HasHold   bool
	HoldAim   math3d.Vec3
	HoldEnd   float64
	HoldFOV   float64
	HasVista  bool
	VistaLook math3d.Vec3
}

// replayTape holds a recorded run and its precomputed director cut list.
type replayTape struct {
	Frames   []replayFrame
	Duration float64
	Shots    []replayShot
}

var replayRollingSequence = []string{"侧前领航", "侧翼跟拍", "车头特写", "车内"}

var replayViewModes = []string{"自动", "追随", "领航", "车头特写", "侧后特写", "俯拍", "车内"}

type replayRecorder struct {
	frames []replayFrame
	next   int
}

func newReplayRecorder(initial replayFrame) *replayRecorder {
	return &replayRecorder{
		frames: []replayFrame{initial},
		next:   1,
	}
}

func (rr *replayRecorder) capture(f replayFrame) {
	if f.Time < float64(rr.next)/30.0 {
		return
	}
	rr.frames = append(rr.frames, f)
	rr.next++
}

func (rr *replayRecorder) review(last replayFrame) *replayTape {
	samples := make([]replayFrame, len(rr.frames))
	copy(samples, rr.frames)
	if len(samples) == 0 || last.Time > samples[len(samples)-1].Time {
		samples = append(samples, last)
	}
	dur := 0.0
	if len(samples) > 0 {
		dur = samples[len(samples)-1].Time
	}
	return &replayTape{
		Frames:   samples,
		Duration: dur,
		Shots:    buildDirectorCut(samples),
	}
}

func (rt *replayTape) sample(t float64) replayFrame {
	n := len(rt.Frames)
	if n == 0 {
		return replayFrame{}
	}
	if n == 1 || t <= rt.Frames[0].Time {
		return rt.Frames[0]
	}
	if t >= rt.Frames[n-1].Time {
		return rt.Frames[n-1]
	}
	lo, hi := 0, n-1
	for hi-lo > 1 {
		mid := (lo + hi) >> 1
		if rt.Frames[mid].Time <= t {
			lo = mid
		} else {
			hi = mid
		}
	}
	a, b := rt.Frames[lo], rt.Frames[hi]
	dt := b.Time - a.Time
	f := 0.0
	if dt > 1e-6 {
		f = (t - a.Time) / dt
	}
	out := a
	out.Time = t
	out.S = a.S + f*(b.S-a.S)
	out.Offset = a.Offset + f*(b.Offset-a.Offset)
	out.Heading = a.Heading + f*(b.Heading-a.Heading)
	out.Speed = a.Speed + f*(b.Speed-a.Speed)
	out.Steer = a.Steer + f*(b.Steer-a.Steer)
	out.Roll = a.Roll + f*(b.Roll-a.Roll)
	out.Pitch = a.Pitch + f*(b.Pitch-a.Pitch)
	out.Lean = a.Lean + f*(b.Lean-a.Lean)
	out.RPM = a.RPM + f*(b.RPM-a.RPM)
	out.Load = a.Load + f*(b.Load-a.Load)
	out.WheelRoll = a.WheelRoll + f*(b.WheelRoll-a.WheelRoll)
	out.Pos = a.Pos.Lerp(b.Pos, float32(f))
	out.Rot = a.Rot.Slerp(b.Rot, float32(f))
	return out
}

func (rt *replayTape) shotAt(t float64) replayShot {
	if len(rt.Shots) == 0 {
		return replayShot{Name: "追随"}
	}
	cur := rt.Shots[0]
	for _, s := range rt.Shots {
		if s.Start <= t {
			cur = s
		} else {
			break
		}
	}
	return cur
}

func findSampleAtTime(samples []replayFrame, goal float64) int {
	lo, hi := 0, len(samples)-1
	for hi-lo > 1 {
		mid := (lo + hi) >> 1
		if samples[mid].Time <= goal {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi
}

func pointInFixedFrustum(camPos, look math3d.Vec3, vfovDeg float64, aspect float32, pt math3d.Vec3) bool {
	cam := scene3d.NewPerspectiveCamera(camPos, math3d.DegToRad(float32(vfovDeg)), aspect, 0.2, 3600)
	cam.LookAt(look, math3d.Vec3Up())
	vp := cam.ProjMatrix().Mul(cam.ViewMatrix())
	c := vp.MulVec4(math3d.Vec4{X: pt.X, Y: pt.Y + 0.45, Z: pt.Z, W: 1})
	if c.W <= 0.15 {
		return false
	}
	return math.Abs(float64(c.X/c.W)) <= 1.0 && math.Abs(float64(c.Y/c.W)) <= 1.0
}

func roadHeadingAt(s float64) float64 {
	return math.Atan2(routeX(s+1.5)-routeX(s-1.5), 3.0)
}

// sBendInfo detects whether station s sits at the second apex of a genuine big S-bend (大的 S 弯道),
// matching routeX's 17*sin(s/47) + 65*sin(s/165) mountain chicanes (~90m per leg).
func sBendInfo(s float64) (bool, float64) {
	if (s > -2325 && s < -1995) || (s > 260 && s < 580) {
		return false, 1.0 // Skip inside narrow mountain gallery and straight harbour village.
	}
	h0 := roadHeadingAt(s - 170)
	h1 := roadHeadingAt(s - 78)
	h2 := roadHeadingAt(s + 14)
	turn1 := h1 - h0
	turn2 := h2 - h1
	// True S-reversal (left-then-right or right-then-left) with pronounced sweep!
	if turn1*turn2 < 0 && math.Abs(turn1) >= 0.14 && math.Abs(turn2) >= 0.14 && math.Abs(turn1-turn2) >= 0.38 {
		outside := 1.0
		if turn2 > 0 {
			outside = -1.0
		}
		return true, outside
	}
	return false, 1.0
}

// hasClearSightline verifies that the 3D sightline between camPos and carPos+0.55Y never clips
// an inside mountain cliff bank (-X), village wall, gallery pillar/roof, or convex hilltop crest.
func hasClearSightline(camPos, carPos math3d.Vec3) bool {
	target := carPos.Add(math3d.Vec3{Y: 0.55})
	for step := 1; step <= 6; step++ {
		u := float32(step) / 7.0
		p := camPos.Lerp(target, u)
		su := float64(-p.Z)
		lat := float64(p.X) - routeX(su)
		h := float64(p.Y) - routeY(su)
		if h < 0.18 {
			return false // Blocked by convex hilltop crest!
		}
		if su > -2315 && su < -2005 {
			if math.Abs(lat) > 4.55 || h > 4.15 {
				return false
			}
		} else if su > 300 && su < 550 {
			if lat < -7.5 {
				return false
			}
		} else if lat < -5.35 {
			return false // Blocked by inland rock face / shrubs / pines!
		}
	}
	return true
}

// buildSBendShot builds the signature pre-staged S-bend camera ("S弯候车") at big S-curves:
// ~1.4-1.7s holding on the winding S-bend inflection while the R32 roars unseen around the first curve,
// then bursting into view and tracking cleanly through the second apex for ~2.1s!
func buildSBendShot(samples []replayFrame, startT float64) (replayShot, float64, bool) {
	endAll := samples[len(samples)-1].Time
	if startT < 7.5 || startT+3.5 > endAll {
		return replayShot{}, 0, false
	}
	const aspect = float32(16.0 / 9.0)

	// Scan arrival window [startT+2.95 .. startT+4.25] for a big S-bend second apex.
	for dt := 2.95; dt <= 4.25; dt += 0.18 {
		passIdx := findSampleAtTime(samples, startT+dt)
		if passIdx >= len(samples)-3 {
			break
		}
		pass := samples[passIdx]
		if pass.Speed < 10.0 || pass.S >= routeEnd-25 {
			continue
		}
		okS, outSide := sBendInfo(pass.S)
		if !okS {
			continue
		}
		for _, sideSign := range []float64{outSide, -outSide} {
			lat := sideSign * 4.42
			h := 1.28
			if sideSign < 0 {
				h = 1.68
			}
			camPos := math3d.Vec3{
				X: float32(routeX(pass.S) + lat),
				Y: float32(routeY(pass.S) + h),
				Z: float32(-pass.S),
			}
			appearT := startT + 1.55
			appearFr := samples[findSampleAtTime(samples, appearT)]
			earlyFr := samples[findSampleAtTime(samples, startT+0.80)]
			midFr := samples[findSampleAtTime(samples, (appearT+pass.Time)*0.5)]
			if !hasClearSightline(camPos, appearFr.Pos) || !hasClearSightline(camPos, midFr.Pos) {
				continue
			}
			holdFOV := 15.0
			halfHFOV := math.Atan(math.Tan(holdFOV*math.Pi/360.0) * float64(aspect))
			ex := float64(earlyFr.Pos.X - camPos.X)
			ez := float64(earlyFr.Pos.Z - camPos.Z)
			ax := float64(appearFr.Pos.X - camPos.X)
			az := float64(appearFr.Pos.Z - camPos.Z)
			bEarly := math.Atan2(ex, -ez)
			bAppear := math.Atan2(ax, -az)
			diff := bEarly - bAppear
			for diff > math.Pi {
				diff -= 2 * math.Pi
			}
			for diff < -math.Pi {
				diff += 2 * math.Pi
			}
			if math.Abs(diff) < 0.055 {
				continue
			}
			sign := 1.0
			if diff < 0 {
				sign = -1.0
			}
			offsetAngle := math.Max(0.05, halfHFOV*0.92-math.Min(halfHFOV*0.75, math.Abs(diff)*0.55))
			bAim := bAppear - sign*offsetAngle
			distXZ := math.Hypot(ax, az)
			aim := math3d.Vec3{
				X: camPos.X + float32(math.Sin(bAim)*distXZ),
				Y: appearFr.Pos.Y + 0.54,
				Z: camPos.Z - float32(math.Cos(bAim)*distXZ),
			}
			if !pointInFixedFrustum(camPos, aim, holdFOV, aspect, earlyFr.Pos) &&
				pointInFixedFrustum(camPos, aim, holdFOV, aspect, appearFr.Pos) {
				endT := math.Min(endAll, pass.Time+0.42)
				return replayShot{
					Start:   startT,
					Name:    "S弯候车",
					HasTrip: true,
					CamPos:  camPos,
					BaseFOV: 32.0,
					HasHold: true,
					HoldAim: aim,
					HoldEnd: appearT,
					HoldFOV: holdFOV,
				}, endT, true
			}
		}
	}
	return replayShot{}, 0, false
}

// buildCarFocusedFixed builds one of 4 car-focused roadside fixed-tripod angles where the R32 is
// ALREADY in focus inside the frame at startT, with verified 3D line-of-sight and zero rear-view linger:
//
//	0 = 长焦迎头 (Telephoto head-on front compression — cuts right before pass, 100% front!)
//	1 = 路侧横摇 (Wide lateral fixed-tripod pan across 3/4-front -> 90° pure side silhouette!)
//	2 = 弯心定机 (Ultra-low curb-apex fixed tripod watching R32 dive past at 3/4 front-side!)
//	3 = 远景送车 (Elevated scenic terrace picking up R32 and showing 4 round brake lights into vista)
func buildCarFocusedFixed(samples []replayFrame, startT float64, kind int, sideSign float64) (replayShot, float64, bool) {
	endAll := samples[len(samples)-1].Time
	startFr := samples[findSampleAtTime(samples, startT)]

	switch kind {
	case 0: // 长焦迎头: Pure oncoming front telephoto compression!
		passIdx := findSampleAtTime(samples, startT+2.85)
		pass := samples[passIdx]
		if pass.Time-startT < 2.0 || pass.Time > endAll-0.2 || pass.S >= routeEnd-10 {
			return replayShot{}, 0, false
		}
		s := pass.S
		inGallery := s > -2315 && s < -2005
		if s > 295 && s < 550 && sideSign < 0 {
			sideSign = 1.0
		}
		lat := sideSign * 4.15
		if inGallery {
			lat = sideSign * 3.95
		}
		h := 1.05
		if sideSign < 0 && !inGallery {
			h = 1.48
		}
		camPos := math3d.Vec3{X: float32(routeX(s) + lat), Y: float32(routeY(s) + h), Z: float32(-s)}
		midFr := samples[findSampleAtTime(samples, startT+1.35)]
		if !hasClearSightline(camPos, startFr.Pos) || !hasClearSightline(camPos, midFr.Pos) {
			return replayShot{}, 0, false
		}
		endT := math.Min(endAll, pass.Time-0.08)
		if endT-startT < 2.1 {
			return replayShot{}, 0, false
		}
		return replayShot{
			Start:     startT,
			Name:      "长焦迎头",
			HasTrip:   true,
			CamPos:    camPos,
			BaseFOV:   15.0,
			ZoomTrack: true,
		}, endT, true

	case 1: // 路侧横摇: Wide lateral fixed tripod sweeping 3/4-front -> 90° pure side silhouette!
		passIdx := findSampleAtTime(samples, startT+2.15)
		pass := samples[passIdx]
		s := pass.S
		if pass.Time-startT < 1.6 || pass.Time+0.55 > endAll || (s > -2315 && s < -2005) || s >= routeEnd-10 {
			return replayShot{}, 0, false
		}
		inMeadow := s > 1180 && s < 1920
		inAlpine := s <= -2450
		useSide := sideSign
		lat, h, fov := 10.8, 2.45, 27.0
		if inAlpine {
			lat, h, fov = useSide*5.8, 1.85, 34.0
		} else if inMeadow {
			lat, h, fov = useSide*10.2, 2.20, 27.0
		} else {
			useSide = 1.0 // Seaward looking inland across road at cliffs / village / bell tower!
		}
		camPos := math3d.Vec3{X: float32(routeX(s) + lat), Y: float32(routeY(s) + h), Z: float32(-s)}
		if !hasClearSightline(camPos, startFr.Pos) || !hasClearSightline(camPos, pass.Pos) {
			return replayShot{}, 0, false
		}
		endT := math.Min(endAll, pass.Time+0.58)
		return replayShot{
			Start:    startT,
			Name:     "路侧横摇",
			HasTrip:  true,
			CamPos:   camPos,
			BaseFOV:  fov,
			LeadBias: 0.85,
		}, endT, true

	case 2: // 弯心定机: Ultra-low curb-apex fixed tripod watching R32 dive past in 3/4 front-side!
		passIdx := findSampleAtTime(samples, startT+2.30)
		pass := samples[passIdx]
		s := pass.S
		if pass.Time-startT < 1.7 || pass.Time+0.35 > endAll || s >= routeEnd-10 {
			return replayShot{}, 0, false
		}
		inGallery := s > -2315 && s < -2005
		if s > 295 && s < 550 && sideSign < 0 {
			sideSign = 1.0
		}
		lat := sideSign * 4.35
		if inGallery {
			lat = sideSign * 4.0
		}
		h := 0.82
		if sideSign < 0 && !inGallery {
			h = 1.22
		}
		camPos := math3d.Vec3{X: float32(routeX(s) + lat), Y: float32(routeY(s) + h), Z: float32(-s)}
		midFr := samples[findSampleAtTime(samples, startT+1.15)]
		if !hasClearSightline(camPos, startFr.Pos) || !hasClearSightline(camPos, midFr.Pos) {
			return replayShot{}, 0, false
		}
		endT := math.Min(endAll, pass.Time+0.35)
		return replayShot{
			Start:     startT,
			Name:      "弯心定机",
			HasTrip:   true,
			CamPos:    camPos,
			BaseFOV:   18.5,
			ZoomTrack: true,
			LeadBias:  0.50,
		}, endT, true

	case 3: // 远景送车: Elevated scenic overlook placed ~9m behind startFr, framing R32 & 4 round brake lights into vista!
		s := math.Max(routeStart+5, startFr.S-9.0)
		if startT+2.35 > endAll || s >= routeEnd-45 {
			return replayShot{}, 0, false
		}
		inGallery := s > -2315 && s < -2005
		inMeadow := s > 1180 && s < 1920
		lat := 5.35
		if inMeadow && sideSign < 0 {
			lat = -5.2
		}
		h := 3.65
		if inGallery {
			lat = sideSign * 4.05
			h = 1.85
		}
		camPos := math3d.Vec3{X: float32(routeX(s) + lat), Y: float32(routeY(s) + h), Z: float32(-s)}
		endT := math.Min(endAll, startT+2.45)
		endFr := samples[findSampleAtTime(samples, endT-0.15)]
		if !hasClearSightline(camPos, startFr.Pos) || !hasClearSightline(camPos, endFr.Pos) {
			return replayShot{}, 0, false
		}
		lookS := math.Min(routeEnd+35, startFr.S+45.0)
		biasX := 0.0
		if s > -220 && s < 90 {
			biasX = 6.5 // frame coastal freighter!
		} else if s > 3180 && s < 3320 {
			biasX = 5.0 // frame cape lighthouse!
		}
		vista := math3d.Vec3{X: float32(routeX(lookS) + biasX), Y: float32(routeY(lookS) + 1.1), Z: float32(-lookS)}
		return replayShot{
			Start:     startT,
			Name:      "远景送车",
			HasTrip:   true,
			CamPos:    camPos,
			BaseFOV:   34.0,
			HasVista:  true,
			VistaLook: vista,
		}, endT, true
	}
	return replayShot{}, 0, false
}

func buildDirectorCut(samples []replayFrame) []replayShot {
	if len(samples) == 0 {
		return []replayShot{{Start: 0, Name: "追随"}}
	}
	var shots []replayShot
	endAll := samples[len(samples)-1].Time
	cursor := 0.0
	rollingIdx := 0
	fixedRun := 0
	lastName := ""
	sideToggle := -1.0
	lastSBendEnd := -20.0

	addRolling := func(dur float64) {
		until := math.Min(endAll, cursor+dur)
		if until-cursor < 0.45 {
			return
		}
		name := replayRollingSequence[rollingIdx%len(replayRollingSequence)]
		rollingIdx++
		if name == lastName {
			name = replayRollingSequence[rollingIdx%len(replayRollingSequence)]
			rollingIdx++
		}
		shots = append(shots, replayShot{Start: cursor, Name: name})
		lastName = name
		cursor = until
		fixedRun = 0
	}

	// 1. OPENING LAUNCH FOCUS (t = 0): Focus right on the R32 on the starting grid!
	s0 := samples[0].S
	launchTargetS := s0 + 10.5
	launchPassIdx := -1
	for i := 1; i < len(samples); i++ {
		if samples[i].Time > 4.2 {
			break
		}
		if samples[i].S >= launchTargetS {
			launchPassIdx = i
			break
		}
	}
	if launchPassIdx > 0 && endAll > 3.2 {
		sTrip := launchTargetS
		camPos := math3d.Vec3{
			X: float32(routeX(sTrip) - 3.25),
			Y: float32(routeY(sTrip) + 0.88),
			Z: float32(-sTrip),
		}
		launchEnd := math.Min(endAll, samples[launchPassIdx].Time+0.70)
		shots = append(shots, replayShot{
			Start:     0,
			Name:      "发车特写",
			HasTrip:   true,
			CamPos:    camPos,
			BaseFOV:   24.0,
			ZoomTrack: true,
			LeadBias:  0.20,
		})
		lastName = "发车特写"
		cursor = launchEnd
		// Follow immediately with a crisp 3.0s low 3/4-front hero rolling shot as R32 rows through gears!
		if endAll-cursor > 3.6 {
			addRolling(3.0)
		}
	} else {
		addRolling(math.Min(endAll, 3.2))
	}

	// 2. MAIN ROUTE: Fixed roadside cameras dominate (~80%+), deploying S弯候车 specifically at
	// big S-bends and rotating front / side-pan / curb-apex / scenic-overlook car-focused fixed cameras!
	cycle := []int{0, 1, 2, 1, 0, 3, 2}
	cyclePos := 0

	for cursor < endAll-2.8 {
		// Every 5 consecutive fixed shots, insert one 2.6s car-to-car hero tracking accent.
		if fixedRun >= 5 && cursor+5.0 < endAll {
			addRolling(2.6)
			continue
		}

		// Priority at major S-bends (spaced >=13s apart): signature pre-staged S-bend reveal!
		if cursor-lastSBendEnd >= 13.0 && lastName != "S弯候车" {
			if sh, endT, ok := buildSBendShot(samples, cursor); ok {
				shots = append(shots, sh)
				cursor = endT
				lastSBendEnd = endT
				lastName = sh.Name
				sideToggle = -sideToggle
				fixedRun++
				continue
			}
		}

		placed := false
		for attempt := 0; attempt < len(cycle); attempt++ {
			kind := cycle[(cyclePos+attempt)%len(cycle)]
			for _, side := range []float64{sideToggle, -sideToggle} {
				sh, endT, ok := buildCarFocusedFixed(samples, cursor, kind, side)
				if ok && sh.Name != lastName {
					shots = append(shots, sh)
					cursor = endT
					lastName = sh.Name
					sideToggle = -side
					cyclePos = (cyclePos + attempt + 1) % len(cycle)
					fixedRun++
					placed = true
					break
				}
			}
			if placed {
				break
			}
		}

		if !placed {
			addRolling(2.4)
		}
	}

	if samples[len(samples)-1].HasFinish && endAll > cursor+0.2 {
		shots = append(shots, replayShot{Start: cursor, Name: "侧前领航"})
	} else if len(shots) == 0 {
		shots = append(shots, replayShot{Start: 0, Name: "侧前领航"})
	}
	return shots
}

// directReplayCamera computes the camera, distance audio gain, Doppler pitch ratio,
// and cockpit flag for a replay frame + shot.
func directReplayCamera(f replayFrame, shot replayShot, aspect float32) (scene3d.Camera, float64, float64, bool) {
	if aspect <= 0 {
		aspect = 16.0 / 9.0
	}
	fwd := f.Rot.RotateVec3(math3d.Vec3{Z: -1})
	right := f.Rot.RotateVec3(math3d.Vec3{X: 1})
	fwd.Y, right.Y = 0, 0
	if fwd.LenSq() < 1e-4 {
		fwd = math3d.Vec3{Z: -1}
	}
	fwd = fwd.Norm()
	right = right.Norm()

	inside := shot.Name == "车内"
	if inside {
		chassis := math3d.TRS(f.Pos.Add(math3d.Vec3{Y: -0.44}), f.Rot, math3d.Vec3One())
		eye := chassis.TransformPoint(math3d.Vec3{X: 0.345, Y: 1.125, Z: 0.08})
		look := chassis.TransformPoint(math3d.Vec3{X: 0.345, Y: 0.25, Z: -10})
		cam := scene3d.NewPerspectiveCamera(eye, math3d.DegToRad(64), aspect, 0.15, 3600)
		cam.LookAt(look, math3d.Vec3Up())
		return *cam, 1.0, 1.0, true
	}

	var eye, look math3d.Vec3
	fov := 40.0
	gain := 1.0
	doppler := 1.0

	if shot.HasTrip {
		eye = shot.CamPos
		toCam := eye.Sub(f.Pos)
		rng := float64(toCam.Len())
		cutIn := smoothstep(shot.Start, shot.Start+0.18, f.Time)
		gain = cutIn * math.Min(1.0, 0.20+24.0/(rng+12.0))

		if rng > 0.5 && f.Speed > 1.0 {
			vel := fwd.Scale(float32(f.Speed))
			radial := float64(vel.Dot(toCam.Scale(1.0 / float32(rng))))
			radial = clamp64(radial, -48, 48)
			doppler = clamp64(343.0/(343.0-radial), 0.88, 1.13)
		}

		carAim := f.Pos.Add(fwd.Scale(shot.LeadBias)).Add(math3d.Vec3{Y: 0.48})
		if shot.HasHold {
			// S弯候车: Hold steady on S-bend inflection while R32 approaches unseen around first bend,
			// then smoothly track the R32 as it carves through the second apex!
			pan := smoothstep(shot.HoldEnd-0.15, shot.HoldEnd+1.05, f.Time)
			look = shot.HoldAim.Lerp(carAim, float32(pan))
			trackFOV := clamp64(17.0+160.0/(rng+5.0), 22.0, 35.0)
			fov = shot.HoldFOV*(1.0-pan) + trackFOV*pan
		} else if shot.HasVista {
			look = carAim.Lerp(shot.VistaLook, 0.22)
			fov = shot.BaseFOV
		} else {
			look = carAim
			fov = shot.BaseFOV
			if shot.ZoomTrack {
				fov = clamp64(shot.BaseFOV-1.5+170.0/(rng+5.0), shot.BaseFOV, 36.0)
			}
		}
	} else {
		drift := float32(math.Sin(f.Time * 0.64))
		var forward, side, h float32
		switch shot.Name {
		case "侧前领航", "领航":
			forward, side, h, fov = 6.0+0.6*drift, -2.15, 0.88+0.18*drift, 32
		case "侧翼跟拍":
			sideDist := float32(-3.65)
			if f.S > -2315 && f.S < -2005 {
				sideDist = -2.85
			}
			forward, side, h, fov = 0.35+0.25*drift, sideDist, 0.80+0.10*drift, 36
		case "车头特写":
			forward, side, h, fov = 4.5+0.35*drift, 1.02+0.28*drift, 0.66+0.10*drift, 34
		case "侧后特写":
			forward, side, h, fov = -4.5, -2.25+0.36*drift, 1.05, 38
		case "俯拍":
			forward, side, h, fov = -10.5, 2.8*drift, 6.7, 44
		default: // 追随
			forward, side, h, fov = -8.6, 1.35*drift, 2.65, 42
		}
		eye = f.Pos.Add(fwd.Scale(forward)).Add(right.Scale(side)).Add(math3d.Vec3{Y: h})
		focus := float32(0)
		if shot.Name == "车头特写" {
			focus = 1.35
		} else if shot.Name == "侧前领航" {
			focus = 0.45
		} else if shot.Name == "侧后特写" {
			focus = -1.1
		}
		look = f.Pos.Add(fwd.Scale(focus)).Add(math3d.Vec3{Y: 0.45})
	}

	cam := scene3d.NewPerspectiveCamera(eye, math3d.DegToRad(float32(fov)), aspect, 0.2, 3600)
	cam.LookAt(look, math3d.Vec3Up())
	return *cam, gain, doppler, false
}
