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

// replayShot defines one pre-staged camera cut in the auto-director timeline.
//
// Four distinct 100%-locked fixed-tripod angles rotate without back-to-back repetition:
//  1. "正面候车" (Front oncoming): Locked upstream telephoto/medium lens; ~1.9s empty road + approaching
//     engine whine -> R32 nose & 4 round headlights charge head-on into frame and blast past the lens!
//  2. "斜前候车" (3/4 front-side apex): Locked 45° across an approaching corner; ~1.9s empty corner ->
//     R32 enters showing 3/4 front + side silhouette, carves across the apex, and exits frame!
//  3. "侧面横掠" (Pure side profile): Set 8.5-11m off the road looking 80-90° across; ~1.9s empty
//     scenic backdrop (pines/village/sea) -> R32 streaks horizontally across the screen in side profile!
//  4. "顺向空镜" (Rear vista fly-by, capped at ~22%): Locked downstream vista; ~2.0s empty road ahead
//     with engine roaring from behind -> R32 blasts in from behind and rockets into the distance.
type replayShot struct {
	Start     float64
	Name      string
	HasTrip   bool
	CamPos    math3d.Vec3
	FixedLook math3d.Vec3
	FixedFOV  float64
}

// replayTape holds a recorded run and its precomputed director cut list.
type replayTape struct {
	Frames   []replayFrame
	Duration float64
	Shots    []replayShot
}

var replayOnboardSequence = []string{"车内", "车头特写", "侧后特写"}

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

// buildFixedCandidate builds one of the 4 distinct locked-off fixed camera styles around passIdx,
// guaranteeing ~1.8-2.1s of unseen approach (car outside frustum, engine roaring closer) before entry!
//
// kind: 0 = 正面候车 (front oncoming), 1 = 侧面横掠 (side profile), 2 = 斜前候车 (3/4 front-side), 3 = 顺向空镜 (rear fly-by)
func buildFixedCandidate(samples []replayFrame, passIdx int, kind int, sideSign float64, minStart float64) (replayShot, float64, bool) {
	pass := samples[passIdx]
	s := pass.S
	inGallery := s > -2315 && s < -2005
	inVillage := s > 295 && s < 550

	// Keep camera clear of village west walls (-X) and gallery outer pillars.
	if inVillage && sideSign < 0 {
		sideSign = 1.0
	}

	const aspect = float32(16.0 / 9.0)
	endAll := samples[len(samples)-1].Time

	switch kind {
	case 0: // 正面候车: Locked upstream lens — R32 charges nose-first into frame at ~1.75s and blasts past!
		startT := pass.Time - 2.15
		if startT < minStart || pass.Time+0.35 > endAll {
			return replayShot{}, 0, false
		}
		appearFr := samples[findSampleAtTime(samples, pass.Time-0.42)]
		earlyFr := samples[findSampleAtTime(samples, startT+1.10)]

		lat := sideSign * 4.50
		if inGallery {
			lat = sideSign * 4.05
		}
		h := 1.12
		if sideSign < 0 && !inGallery {
			h = 1.65
		}
		camPos := math3d.Vec3{
			X: float32(routeX(s) + lat),
			Y: float32(routeY(s) + h),
			Z: float32(-s),
		}
		// Aim ~13-16m upstream with a subtle cross-lane angle so far-upstream (>30m, first ~1.5-1.7s)
		// stays outside the frame edge even on straights, then the R32 charges head-on into the lens!
		fov := 23.0
		lookS := s - 14.0
		candidates := []math3d.Vec3{
			{X: float32(routeX(lookS) - sideSign*2.8), Y: float32(routeY(lookS) + 0.52), Z: float32(-lookS)},
			{X: float32(routeX(lookS) - sideSign*4.2), Y: float32(routeY(lookS) + 0.52), Z: float32(-lookS)},
			{X: appearFr.Pos.X - float32(sideSign*3.4), Y: appearFr.Pos.Y + 0.52, Z: appearFr.Pos.Z},
			{X: appearFr.Pos.X + float32(sideSign*3.4), Y: appearFr.Pos.Y + 0.52, Z: appearFr.Pos.Z},
			{X: appearFr.Pos.X - float32(sideSign*6.0), Y: appearFr.Pos.Y + 0.52, Z: appearFr.Pos.Z},
			{X: appearFr.Pos.X + float32(sideSign*6.0), Y: appearFr.Pos.Y + 0.52, Z: appearFr.Pos.Z},
		}
		for _, look := range candidates {
			if !pointInFixedFrustum(camPos, look, fov, aspect, earlyFr.Pos) &&
				pointInFixedFrustum(camPos, look, fov, aspect, appearFr.Pos) {
				endT := math.Min(endAll, pass.Time+0.38)
				return replayShot{
					Start:     startT,
					Name:      "正面候车",
					HasTrip:   true,
					CamPos:    camPos,
					FixedLook: look,
					FixedFOV:  fov,
				}, endT, true
			}
		}

	case 1: // 侧面横掠: Pure side-profile camera set 6-11m off the road looking ~75-85° across!
		if inGallery {
			return replayShot{}, 0, false // Gallery pillars block wide lateral placement.
		}
		startT := pass.Time - 2.05
		if startT < minStart || pass.Time+0.95 > endAll {
			return replayShot{}, 0, false
		}
		inMeadow := s > 1180 && s < 1920
		inAlpine := s <= -2450
		useSide := sideSign
		lat := 11.0
		h := 2.35
		fov := 33.0
		if inAlpine {
			// Inside the alpine tree line (±7.5m) and cleanly above roadside shrubs/verge.
			lat = useSide * 6.0
			h = 1.90
			fov = 38.0
		} else if !inMeadow {
			// On coastal cliffs, village, and inland hills, seaward (+X) at +11m sits cleanly above
			// the 0.72m parapet looking inland across the road with cliffs/village/bell-tower behind!
			useSide = 1.0
			lat = 11.0
			h = 2.45
		} else {
			lat = useSide * 10.4
			h = 2.25
		}
		camPos := math3d.Vec3{
			X: float32(routeX(s) + lat),
			Y: float32(routeY(s) + h),
			Z: float32(-s),
		}
		// Aim ~76° across the road so the car stays unseen for ~1.75s, then streaks horizontally
		// across the entire frame in crisp full side profile!
		lookS := s - 2.5
		look := math3d.Vec3{
			X: float32(routeX(lookS) - useSide*2.5),
			Y: float32(routeY(lookS) + 0.82),
			Z: float32(-lookS),
		}
		earlyFr := samples[findSampleAtTime(samples, startT+1.15)]
		passFr := samples[findSampleAtTime(samples, pass.Time)]
		if !pointInFixedFrustum(camPos, look, fov, aspect, earlyFr.Pos) &&
			pointInFixedFrustum(camPos, look, fov, aspect, passFr.Pos) {
			endT := math.Min(endAll, pass.Time+0.95)
			return replayShot{
				Start:     startT,
				Name:      "侧面横掠",
				HasTrip:   true,
				CamPos:    camPos,
				FixedLook: look,
				FixedFOV:  fov,
			}, endT, true
		}

	case 2: // 斜前候车: 45° front-side corner apex fixed camera — shows 3/4 front nose + side sweeping past!
		startT := pass.Time - 2.15
		if startT < minStart || pass.Time+0.75 > endAll {
			return replayShot{}, 0, false
		}
		lat := sideSign * 5.85
		if sideSign < 0 {
			lat = -5.15 // Inside -5.4m shrubs and -7.2m rock blobs.
		}
		if inGallery {
			lat = sideSign * 4.15
		}
		h := 1.65
		if inGallery {
			h = 1.35
		}
		camPos := math3d.Vec3{
			X: float32(routeX(s) + lat),
			Y: float32(routeY(s) + h),
			Z: float32(-s),
		}
		// Aim ~11m upstream and across to the opposite verge: 45° 3/4 front-profile view!
		lookS := s - 11.0
		fov := 30.0
		for _, crossBias := range []float64{-sideSign * 4.5, -sideSign * 7.5, sideSign * 3.5, -sideSign * 10.5} {
			look := math3d.Vec3{
				X: float32(routeX(lookS) + crossBias),
				Y: float32(routeY(lookS) + 0.78),
				Z: float32(-lookS),
			}
			earlyFr := samples[findSampleAtTime(samples, startT+1.10)]
			appearFr := samples[findSampleAtTime(samples, pass.Time-0.28)]
			if !pointInFixedFrustum(camPos, look, fov, aspect, earlyFr.Pos) &&
				pointInFixedFrustum(camPos, look, fov, aspect, appearFr.Pos) {
				endT := math.Min(endAll, pass.Time+0.75)
				return replayShot{
					Start:     startT,
					Name:      "斜前候车",
					HasTrip:   true,
					CamPos:    camPos,
					FixedLook: look,
					FixedFOV:  fov,
				}, endT, true
			}
		}

	case 3: // 顺向空镜: Locked downstream vista — car unseen behind lens for 2.0s, then blasts away ahead!
		startT := pass.Time - 2.05
		if startT < minStart || pass.Time+1.85 > endAll {
			return replayShot{}, 0, false
		}
		lat := sideSign * 4.35
		h := 1.55
		if !inGallery && sideSign > 0 {
			h = 2.15
		}
		camPos := math3d.Vec3{
			X: float32(routeX(s) + lat),
			Y: float32(routeY(s) + h),
			Z: float32(-s),
		}
		lookAhead := 36.0
		if inGallery {
			lookAhead = 25.0
		}
		lookS := math.Min(routeEnd+40, s+lookAhead)
		biasX := -lat * 0.25
		if s > -220 && s < 90 {
			biasX += 5.5 // frame the freighter!
		} else if s > 3180 && s < 3300 {
			biasX += 4.5 // frame the lighthouse!
		}
		look := math3d.Vec3{
			X: float32(routeX(lookS) + biasX),
			Y: float32(routeY(lookS) + 1.0),
			Z: float32(-lookS),
		}
		fov := 38.0
		earlyFr := samples[findSampleAtTime(samples, startT+1.15)]
		afterFr := samples[findSampleAtTime(samples, pass.Time+0.45)]
		if !pointInFixedFrustum(camPos, look, fov, aspect, earlyFr.Pos) &&
			pointInFixedFrustum(camPos, look, fov, aspect, afterFr.Pos) {
			endT := math.Min(endAll, pass.Time+1.85)
			return replayShot{
				Start:     startT,
				Name:      "顺向空镜",
				HasTrip:   true,
				CamPos:    camPos,
				FixedLook: look,
				FixedFOV:  fov,
			}, endT, true
		}
	}
	return replayShot{}, 0, false
}

func buildDirectorCut(samples []replayFrame) []replayShot {
	if len(samples) == 0 {
		return []replayShot{{Start: 0, Name: "追随"}}
	}
	var shots []replayShot
	cursor := 0.0
	onboardIdx := 0
	fixedRun := 0
	lastKind := -1
	sideToggle := -1.0

	// Preferred rotation strongly prioritizes FRONT (0), SIDE PROFILE (1), and 3/4 FRONT-SIDE (2),
	// using REAR VISTA (3) only once every 5th cycle (~20%) so you never get rear-view fatigue!
	cycle := []int{0, 1, 2, 0, 3, 1, 2}
	cyclePos := 0

	fillOnboard := func(until float64) {
		if until-cursor < 0.45 {
			return
		}
		shots = append(shots, replayShot{
			Start: cursor,
			Name:  replayOnboardSequence[onboardIdx%len(replayOnboardSequence)],
		})
		onboardIdx++
		cursor = until
		fixedRun = 0
		lastKind = -1
	}

	// Walk along the recorded timeline placing pre-staged fixed cameras back-to-back!
	endAll := samples[len(samples)-1].Time
	for cursor < endAll-3.2 {
		// Every 8 consecutive fixed shots, insert one crisp 2.3s cockpit/hood accent for pacing variety.
		if fixedRun >= 8 && cursor+5.5 < endAll {
			fillOnboard(cursor + 2.3)
			continue
		}

		// Target pass-by time ~2.18s after cursor so all 4 fixed shot types open cleanly at cursor!
		targetPassT := cursor + 2.18
		if len(shots) == 0 {
			targetPassT = math.Min(endAll*0.5, 2.4)
		}
		passIdx := findSampleAtTime(samples, targetPassT)
		// Advance slightly if car is still accelerating from standstill at the start line.
		for passIdx < len(samples)-1 && samples[passIdx].Speed < 6.0 && samples[passIdx].Time < 3.5 {
			passIdx++
		}
		if passIdx >= len(samples)-2 || samples[passIdx].S >= routeEnd-5 {
			break
		}

		placed := false
		for attempt := 0; attempt < len(cycle); attempt++ {
			kind := cycle[(cyclePos+attempt)%len(cycle)]
			if kind == lastKind {
				continue // NEVER repeat the same camera orientation twice in a row!
			}
			for _, side := range []float64{sideToggle, -sideToggle} {
				sh, endT, ok := buildFixedCandidate(samples, passIdx, kind, side, cursor-0.05)
				if ok {
					if len(shots) == 0 {
						sh.Start = 0
					} else {
						sh.Start = cursor
					}
					shots = append(shots, sh)
					cursor = endT
					lastKind = kind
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
			// Fallback: step forward 2.0s with a brief onboard cut.
			nextT := math.Min(endAll, cursor+2.0)
			fillOnboard(nextT)
		}
	}

	if samples[len(samples)-1].HasFinish && endAll > cursor {
		shots = append(shots, replayShot{Start: cursor, Name: "侧后特写"})
	} else if len(shots) == 0 {
		shots = append(shots, replayShot{Start: 0, Name: "追随"})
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
		look = shot.FixedLook
		fov = shot.FixedFOV

		toCam := eye.Sub(f.Pos)
		rng := float64(toCam.Len())
		cutIn := smoothstep(shot.Start, shot.Start+0.20, f.Time)
		gain = cutIn * math.Min(1.0, 0.18+22.0/(rng+14.0))

		if rng > 0.5 && f.Speed > 1.0 {
			vel := fwd.Scale(float32(f.Speed))
			radial := float64(vel.Dot(toCam.Scale(1.0 / float32(rng))))
			radial = clamp64(radial, -48, 48)
			doppler = clamp64(343.0/(343.0-radial), 0.88, 1.13)
		}
	} else {
		drift := float32(math.Sin(f.Time * 0.64))
		var forward, side, h float32
		switch shot.Name {
		case "领航":
			forward, side, h, fov = 7.8+drift, -2.2, 1.18+0.28*drift, 34
		case "车头特写":
			forward, side, h, fov = 4.6+0.35*drift, 0.85+0.32*drift, 0.68+0.12*drift, 36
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
			focus = 1.4
		} else if shot.Name == "侧后特写" {
			focus = -1.1
		}
		look = f.Pos.Add(fwd.Scale(focus)).Add(math3d.Vec3{Y: 0.45})
	}

	cam := scene3d.NewPerspectiveCamera(eye, math3d.DegToRad(float32(fov)), aspect, 0.2, 3600)
	cam.LookAt(look, math3d.Vec3Up())
	return *cam, gain, doppler, false
}
