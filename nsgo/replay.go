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

// replayShot defines one unhurried (~6–7s) camera cut in the NFS5-style replay director.
//
// Cinematography rhythm (solving rapid-cut strobing & monotonous rear views):
//  1. Opening Launch ("发车定机", t=0..~4.6s): Locked low 3/4-front camera right at the starting
//     grid focused directly on the stationary R32 at t=0; watches it rev, launch head-on past the
//     lens out of frame, and lingers ~2.0s on the start line as the exhaust fades before cutting!
//  2. Three-Act Pre-Staged Fixed Cameras (~90% of shots, ~6.2s average duration, ~44 cuts in 4:46):
//     - Act 1 (~1.8–2.0s): Pre-staged steady frame before the R32 arrives (distant approaching RB26 roar).
//     - Act 2 (~1.6–2.8s): Full, unhurried pass across Front ("正面迎头"), Wide Pure 90° Side ("侧面长镜"),
//       3/4-Front Corner ("斜前定机"), Big S-Bend Front-to-Side Stop-Pan ("S弯摇摄"), or Vista ("海岸远景").
//     - Act 3 (~1.9–2.1s): Car drives completely OUT of frame (no 180° whip-pan to rear!), and the camera
//       lingers ~2.0 calm seconds on the scenery as the Doppler exhaust fades before the next cut.
type replayShot struct {
	Start     float64
	Name      string
	HasTrip   bool
	CamPos    math3d.Vec3
	FixedLook math3d.Vec3
	BaseFOV   float64
	HasPan    bool // S弯摇摄: holds on HoldAim until HoldEnd, pans with car until StopTime, then freezes on StopAim!
	HoldAim   math3d.Vec3
	HoldEnd   float64
	HoldFOV   float64
	StopTime  float64
	StopAim   math3d.Vec3
	StopFOV   float64
}

// replayTape holds a recorded run and its precomputed director cut list.
type replayTape struct {
	Frames   []replayFrame
	Duration float64
	Shots    []replayShot
}

var replayRollingSequence = []string{"侧前领航", "车内"}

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

func approxGroundRelY(s, lat float64) float64 {
	land := routeInland(s)
	field := smoothstep(1160, 1260, s) - smoothstep(1860, 1960, s)
	hill := land * (1.0 - field)
	if lat >= -5.2 && lat <= 4.85 {
		return 0.0
	}
	if lat > 4.85 && lat <= 5.55 && routeBay(s) < 0.98 && land < 0.6 {
		return 0.78 // coastal parapet / guardrail clearance
	}
	if lat > 5.55 {
		if hill < 0.05 {
			return -0.2
		}
		return hill * (0.6 + math.Max(0, lat-10.0)*0.55)
	}
	// Inland (-X) slope rises steeply past -7m.
	return math.Max(0, (-lat-6.5)*1.45)
}

// hasClearSightline verifies that camPos and the 3D ray to carPos+0.55Y never clip terrain banks,
// coastal parapets, convex hilltops, village houses, inland rock/tree walls, or gallery pillars.
func hasClearSightline(camPos, carPos math3d.Vec3) bool {
	target := carPos.Add(math3d.Vec3{Y: 0.55})
	for step := 0; step <= 7; step++ {
		u := float32(step) / 8.0
		p := camPos.Lerp(target, u)
		su := float64(-p.Z)
		lat := float64(p.X) - routeX(su)
		h := float64(p.Y) - routeY(su)
		minClear := 0.20
		if step == 0 {
			minClear = 0.65
		}
		if h < approxGroundRelY(su, lat)+minClear {
			return false
		}
		if su > -2315 && su < -2005 {
			if math.Abs(lat) > 4.50 || h > 4.10 {
				return false
			}
		} else if su > 300 && su < 550 {
			if lat < -7.5 {
				return false
			}
		} else if su <= -2450 {
			if math.Abs(lat) > 6.6 {
				return false // Stay inside alpine fir trunk corridor (±7.5m)
			}
		} else if lat < -5.35 && !(su > 1180 && su < 1920) {
			return false // Blocked by inland rock face / shrubs / pines!
		}
	}
	return true
}

// measureFixedPass steps at 0.06s across [startT .. maxT] to verify the complete 3-act fixed shot:
//  1. Unseen approach [startT .. firstIn] of ~1.7-2.4s
//  2. Continuous on-screen pass [firstIn .. lastIn] of >= minOnScreen with clear 3D sightlines
//  3. Complete exit from frustum at lastIn followed by postHold (~2.0s) of empty lingering frame!
func measureFixedPass(samples []replayFrame, sh replayShot, startT, minPre, maxPre, minOnScreen, postHold float64) (float64, bool) {
	endAll := samples[len(samples)-1].Time
	const aspect = float32(16.0 / 9.0)
	maxProbe := math.Min(endAll, startT+8.2)
	firstIn := -1.0
	lastIn := -1.0
	exited := false

	for t := startT; t <= maxProbe; t += 0.06 {
		fr := samples[findSampleAtTime(samples, t)]
		cam, _, _, _ := directReplayCamera(fr, sh, aspect)
		vp := cam.ProjMatrix().Mul(cam.ViewMatrix())
		c := vp.MulVec4(math3d.Vec4{X: fr.Pos.X, Y: fr.Pos.Y + 0.45, Z: fr.Pos.Z, W: 1})
		inFrame := c.W > 0.15 && math.Abs(float64(c.X/c.W)) <= 1.0 && math.Abs(float64(c.Y/c.W)) <= 1.0
		if inFrame {
			if firstIn < 0 {
				firstIn = t
				if firstIn-startT < minPre || firstIn-startT > maxPre {
					return 0, false
				}
			} else if exited && t-lastIn > 0.25 {
				// Re-entered frame after exiting; reject so post-exit hold stays clean!
				return 0, false
			}
			lastIn = t
			exited = false
		} else if firstIn >= 0 {
			exited = true
			if t-lastIn >= postHold {
				break
			}
		}
	}
	if firstIn < 0 || !exited {
		return 0, false
	}
	onDur := lastIn - firstIn
	if onDur < minOnScreen {
		return 0, false
	}
	endT := lastIn + postHold
	if endT > endAll-0.3 {
		return 0, false
	}
	// Verify clear 3D sightline while the car is traversing the frame!
	for _, probe := range []float64{firstIn + 0.18, (firstIn + lastIn) * 0.5, lastIn - 0.18} {
		fr := samples[findSampleAtTime(samples, probe)]
		if !hasClearSightline(sh.CamPos, fr.Pos) {
			return 0, false
		}
	}
	return endT, true
}

// buildSBendPanShot builds the signature NFS5 S-bend limited-arc camera ("S弯摇摄"):
// ~1.8s holding steady on the S-bend inflection (engine roaring around blind first curve),
// ~2.3s panning across front -> 3/4-front -> 90° side profile, then STOPPING the tripod pan so
// the R32 drives cleanly out of the frame, lingering ~2.0s after exit before cutting!
func buildSBendPanShot(samples []replayFrame, startT float64) (replayShot, float64, bool) {
	endAll := samples[len(samples)-1].Time
	if startT < 7.0 || startT+6.2 > endAll {
		return replayShot{}, 0, false
	}
	const aspect = float32(16.0 / 9.0)
	const postHold = 1.95

	for dt := 3.7; dt <= 4.7; dt += 0.25 {
		passIdx := findSampleAtTime(samples, startT+dt)
		if passIdx >= len(samples)-4 {
			break
		}
		pass := samples[passIdx]
		if pass.Speed < 10.0 || pass.S >= routeEnd-40 {
			continue
		}
		okS, outSide := sBendInfo(pass.S)
		if !okS {
			continue
		}
		for _, sideSign := range []float64{outSide, -outSide} {
			lat := sideSign * 4.42
			h := 1.25
			if sideSign < 0 {
				h = 1.65
			}
			camPos := math3d.Vec3{X: float32(routeX(pass.S) + lat), Y: float32(routeY(pass.S) + h), Z: float32(-pass.S)}
			appearT := startT + 1.95
			appearFr := samples[findSampleAtTime(samples, appearT)]
			holdFOV := 15.0
			stopT := pass.Time - 0.28
			stopFr := samples[findSampleAtTime(samples, stopT)]
			stopAim := stopFr.Pos.Add(math3d.Vec3{Y: 0.48})
			stopRng := float64(camPos.Sub(stopFr.Pos).Len())
			stopFOV := clamp64(17.0+135.0/(stopRng+5.0), 22.0, 32.0)

			for _, shift := range []float32{-11.0, 11.0, -15.5, 15.5, -20.5, 20.5} {
				holdAim := math3d.Vec3{
					X: appearFr.Pos.X + shift,
					Y: appearFr.Pos.Y + 0.52,
					Z: appearFr.Pos.Z,
				}
				sh := replayShot{
					Start:    startT,
					Name:     "S弯摇摄",
					HasTrip:  true,
					CamPos:   camPos,
					HasPan:   true,
					HoldAim:  holdAim,
					HoldEnd:  appearT,
					HoldFOV:  holdFOV,
					StopTime: stopT,
					StopAim:  stopAim,
					StopFOV:  stopFOV,
				}
				if endT, ok := measureFixedPass(samples, sh, startT, 1.50, 2.40, 1.40, postHold); ok {
					return sh, endT, true
				}
			}
		}
	}
	return replayShot{}, 0, false
}

// buildThreeActFixed builds one of 4 locked pre-staged fixed camera angles, each verified to have
// ~1.8-2.0s pre-entry unseen engine approach, ~1.5-2.8s rich on-screen pass, and ~2.0s post-exit linger!
//
//	0 = 正面迎头 (Locked oncoming front telephoto/tarmac shot — R32 charges 50-65m head-on & blasts out!)
//	1 = 侧面长镜 (Wide stand-back 90° pure side-profile postcard shot across village/cliffs/pines/meadow!)
//	2 = 斜前定机 (Locked 3/4-front diagonal corner camera — nose + coupe side carving 40m across frame!)
//	3 = 海岸远景 (Locked downstream scenic overlook — 4 round red GT-R brake lights into distant bend!)
func buildThreeActFixed(samples []replayFrame, startT float64, kind int, sideSign float64) (replayShot, float64, bool) {
	endAll := samples[len(samples)-1].Time
	if startT+5.4 > endAll {
		return replayShot{}, 0, false
	}
	const postHold = 1.95

	switch kind {
	case 0: // 正面迎头: Locked oncoming front camera — ~1.9s empty road -> ~2.0s head-on charge -> ~2.0s hold!
		for _, dt := range []float64{3.95, 4.35, 3.60} {
			pass := samples[findSampleAtTime(samples, startT+dt)]
			s := pass.S
			if pass.Time-startT < 3.2 || s >= routeEnd-15 {
				continue
			}
			inGallery := s > -2315 && s < -2005
			useSide := sideSign
			if s > 295 && s < 550 && useSide < 0 {
				useSide = 1.0
			}
			lat := useSide * 4.25
			if inGallery {
				lat = useSide * 3.95
			}
			h := 1.08
			if useSide < 0 && !inGallery {
				h = 1.55
			}
			camPos := math3d.Vec3{X: float32(routeX(s) + lat), Y: float32(routeY(s) + h), Z: float32(-s)}
			enterFr := samples[findSampleAtTime(samples, startT+1.95)]
			nearFr := samples[findSampleAtTime(samples, pass.Time-0.55)]
			midPos := enterFr.Pos.Lerp(nearFr.Pos, 0.55)

			// Try both lateral apex framing (for curved entries) and low-tarmac pitch framing (for straights!).
			cands := []struct {
				look math3d.Vec3
				fov  float64
			}{
				{math3d.Vec3{X: midPos.X - float32(useSide*3.0), Y: midPos.Y + 0.35, Z: midPos.Z}, 26.0},
				{math3d.Vec3{X: midPos.X + float32(useSide*3.0), Y: midPos.Y + 0.35, Z: midPos.Z}, 26.0},
				{math3d.Vec3{X: nearFr.Pos.X - float32(useSide*2.2), Y: nearFr.Pos.Y - 0.25, Z: nearFr.Pos.Z}, 24.0},
				{math3d.Vec3{X: midPos.X - float32(useSide*5.2), Y: midPos.Y + 0.35, Z: midPos.Z}, 27.0},
				{math3d.Vec3{X: midPos.X + float32(useSide*5.2), Y: midPos.Y + 0.35, Z: midPos.Z}, 27.0},
				{math3d.Vec3{X: midPos.X - float32(useSide*7.5), Y: midPos.Y + 0.35, Z: midPos.Z}, 28.0},
			}
			for _, c := range cands {
				sh := replayShot{
					Start:     startT,
					Name:      "正面迎头",
					HasTrip:   true,
					CamPos:    camPos,
					FixedLook: c.look,
					BaseFOV:   c.fov,
				}
				if endT, ok := measureFixedPass(samples, sh, startT, 1.55, 2.40, 1.30, postHold); ok {
					return sh, endT, true
				}
			}
		}

	case 1: // 侧面长镜: Wide stand-back pure 90° side-profile postcard shot (~35-42m road span + 2s post-exit hold)!
		for _, dt := range []float64{2.35, 2.75, 3.15, 3.55} {
			pass := samples[findSampleAtTime(samples, startT+dt)]
			s := pass.S
			if (s > -2315 && s < -2005) || s >= routeEnd-15 {
				continue
			}
			inMeadow := s > 1180 && s < 1920
			inAlpine := s <= -2450
			land := routeInland(s)
			field := smoothstep(1160, 1260, s) - smoothstep(1860, 1960, s)
			hill := land * (1.0 - field)

			useSide := sideSign
			var lat, h, fov, backShift float64
			if inAlpine {
				lat, h, fov, backShift = useSide*6.1, 1.85, 44.0, 9.5
			} else if inMeadow {
				lat, h, fov, backShift = useSide*27.5, 3.80, 38.0, 3.0
			} else if hill > 0.15 {
				useSide = 1.0
				lat, h, fov, backShift = 16.5, 5.60, 42.0, 5.0
			} else {
				useSide = 1.0
				lat, h, fov, backShift = 28.5, 4.30, 38.0, 3.0
			}
			camPos := math3d.Vec3{X: float32(routeX(s) + lat), Y: float32(routeY(s) + h), Z: float32(-s)}
			lookS := s - backShift
			look := math3d.Vec3{
				X: float32(routeX(lookS) - useSide*2.5),
				Y: float32(routeY(lookS) + 0.85),
				Z: float32(-lookS),
			}
			sh := replayShot{
				Start:     startT,
				Name:      "侧面长镜",
				HasTrip:   true,
				CamPos:    camPos,
				FixedLook: look,
				BaseFOV:   fov,
			}
			if endT, ok := measureFixedPass(samples, sh, startT, 1.55, 2.40, 0.95, postHold); ok {
				return sh, endT, true
			}
		}

	case 2: // 斜前定机: Locked 3/4-front diagonal corner camera (~40m diagonal sweep + 2.0s post-exit hold)!
		for _, dt := range []float64{3.15, 3.55, 3.95, 4.35} {
			pass := samples[findSampleAtTime(samples, startT+dt)]
			s := pass.S
			if s >= routeEnd-15 {
				continue
			}
			inGallery := s > -2315 && s < -2005
			inAlpine := s <= -2450
			inMeadow := s > 1180 && s < 1920
			useSide := sideSign
			lat, h := 9.2, 2.20
			if inGallery {
				lat, h = useSide*4.05, 1.38
			} else if inAlpine {
				lat, h = useSide*5.6, 1.75
			} else if inMeadow {
				lat, h = useSide*9.4, 2.10
			} else {
				useSide = 1.0
				lat, h = 9.6, 2.40
			}
			camPos := math3d.Vec3{X: float32(routeX(s) + lat), Y: float32(routeY(s) + h), Z: float32(-s)}
			lookS := s - 22.0
			for _, crossBias := range []float64{-useSide * 3.2, -useSide * 6.5, useSide * 2.5, -useSide * 9.5} {
				look := math3d.Vec3{
					X: float32(routeX(lookS) + crossBias),
					Y: float32(routeY(lookS) + 0.72),
					Z: float32(-lookS),
				}
				sh := replayShot{
					Start:     startT,
					Name:      "斜前定机",
					HasTrip:   true,
					CamPos:    camPos,
					FixedLook: look,
					BaseFOV:   31.0,
				}
				if endT, ok := measureFixedPass(samples, sh, startT, 1.55, 2.40, 1.25, postHold); ok {
					return sh, endT, true
				}
			}
		}

	case 4: // 路侧摇摄: Pre-staged roadside tripod that holds ~1.85s, pans across 3/4-front -> 90° side, STOPS pan, and lingers 2s!
		for _, dt := range []float64{3.90, 4.30, 3.55} {
			pass := samples[findSampleAtTime(samples, startT+dt)]
			s := pass.S
			if pass.Time-startT < 3.2 || s >= routeEnd-20 {
				continue
			}
			inGallery := s > -2315 && s < -2005
			inAlpine := s <= -2450
			inMeadow := s > 1180 && s < 1920
			useSide := sideSign
			lat, h := 6.2, 1.85
			if inGallery {
				lat, h = useSide*4.05, 1.35
			} else if inAlpine {
				lat, h = useSide*5.5, 1.75
			} else if inMeadow {
				lat, h = useSide*7.5, 1.95
			} else {
				useSide = 1.0
				lat, h = 7.8, 2.15
			}
			camPos := math3d.Vec3{X: float32(routeX(s) + lat), Y: float32(routeY(s) + h), Z: float32(-s)}
			appearT := startT + 1.90
			appearFr := samples[findSampleAtTime(samples, appearT)]
			holdFOV := 16.0
			stopT := pass.Time - 0.25
			stopFr := samples[findSampleAtTime(samples, stopT)]
			stopAim := stopFr.Pos.Add(math3d.Vec3{Y: 0.48})
			stopRng := float64(camPos.Sub(stopFr.Pos).Len())
			stopFOV := clamp64(18.0+130.0/(stopRng+5.0), 23.0, 33.0)

			for _, shift := range []float32{-11.5, 11.5, -16.0, 16.0, -21.5, 21.5} {
				holdAim := math3d.Vec3{
					X: appearFr.Pos.X + shift,
					Y: appearFr.Pos.Y + 0.52,
					Z: appearFr.Pos.Z,
				}
				sh := replayShot{
					Start:    startT,
					Name:     "路侧摇摄",
					HasTrip:  true,
					CamPos:   camPos,
					HasPan:   true,
					HoldAim:  holdAim,
					HoldEnd:  appearT,
					HoldFOV:  holdFOV,
					StopTime: stopT,
					StopAim:  stopAim,
					StopFOV:  stopFOV,
				}
				if endT, ok := measureFixedPass(samples, sh, startT, 1.55, 2.40, 1.45, postHold); ok {
					return sh, endT, true
				}
			}
		}

	case 3: // 海岸远景: Locked scenic vista (~1.9s unseen roar from behind -> R32 & 4 round brake lights rocket into coast vista)!
		pass := samples[findSampleAtTime(samples, startT+1.95)]
		s := pass.S
		if startT+6.2 > endAll || s >= routeEnd-65 {
			return replayShot{}, 0, false
		}
		inGallery := s > -2315 && s < -2005
		useSide := sideSign
		if s > 295 && s < 550 && useSide < 0 {
			useSide = 1.0
		}
		lat := useSide * 4.35
		h := 1.75
		if !inGallery && useSide > 0 {
			h = 2.25
		}
		camPos := math3d.Vec3{X: float32(routeX(s) + lat), Y: float32(routeY(s) + h), Z: float32(-s)}
		lookAhead := 44.0
		if inGallery {
			lookAhead = 28.0
		}
		lookS := math.Min(routeEnd+35, s+lookAhead)
		biasX := -lat * 0.25
		if s > -220 && s < 90 {
			biasX += 5.5
		} else if s > 3180 && s < 3320 {
			biasX += 4.5
		}
		look := math3d.Vec3{X: float32(routeX(lookS) + biasX), Y: float32(routeY(lookS) + 1.05), Z: float32(-lookS)}
		sh := replayShot{
			Start:     startT,
			Name:      "海岸远景",
			HasTrip:   true,
			CamPos:    camPos,
			FixedLook: look,
			BaseFOV:   36.0,
		}
		// Either car curves out of vista frustum + 1.95s, or let the vista breathe a calm 6.2s!
		if endT, ok := measureFixedPass(samples, sh, startT, 1.55, 2.35, 1.60, postHold); ok {
			return sh, endT, true
		}
		earlyFr := samples[findSampleAtTime(samples, startT+1.15)]
		afterFr := samples[findSampleAtTime(samples, pass.Time+0.55)]
		farFr := samples[findSampleAtTime(samples, startT+4.2)]
		if !pointInFixedFrustum(camPos, look, 36.0, 16.0/9.0, earlyFr.Pos) &&
			pointInFixedFrustum(camPos, look, 36.0, 16.0/9.0, afterFr.Pos) &&
			hasClearSightline(camPos, afterFr.Pos) && hasClearSightline(camPos, farFr.Pos) {
			return sh, math.Min(endAll, startT+6.2), true
		}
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
	lastSBendEnd := -25.0

	addRolling := func(dur float64) {
		until := math.Min(endAll, cursor+dur)
		if until-cursor < 1.2 {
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

	// 1. OPENING LAUNCH SHOT (t = 0.00s): Locked low 3/4-front camera focused directly on the R32
	// on the starting grid! Car launches toward lens, roars out of frame, AND camera waits ~2.0s
	// after the car leaves before cutting calmly to Shot 2!
	s0 := samples[0].S
	sLaunchCam := s0 + 22.0
	camPos0 := math3d.Vec3{
		X: float32(routeX(sLaunchCam) - 3.75),
		Y: float32(routeY(sLaunchCam) + 1.05),
		Z: float32(-sLaunchCam),
	}
	look0 := math3d.Vec3{
		X: float32(routeX(s0+5.0) - 0.5),
		Y: float32(routeY(s0+5.0) + 0.52),
		Z: float32(-(s0 + 5.0)),
	}
	launchShot := replayShot{
		Start:     0,
		Name:      "发车定机",
		HasTrip:   true,
		CamPos:    camPos0,
		FixedLook: look0,
		BaseFOV:   31.0,
	}
	launchExitT := -1.0
	if pointInFixedFrustum(camPos0, look0, 31.0, 16.0/9.0, samples[0].Pos) {
		for t := 0.1; t <= math.Min(endAll, 6.0); t += 0.05 {
			fr := samples[findSampleAtTime(samples, t)]
			if !pointInFixedFrustum(camPos0, look0, 31.0, 16.0/9.0, fr.Pos) {
				launchExitT = t
				break
			}
		}
	}
	if launchExitT > 1.5 && launchExitT+1.95 < endAll {
		shots = append(shots, launchShot)
		lastName = launchShot.Name
		cursor = launchExitT + 1.95 // Wait ~2.0s AFTER launching R32 blasts out of frame!
		fixedRun = 1
	} else {
		addRolling(math.Min(endAll, 4.8))
	}

	// 2. MAIN COASTAL RUN: ~6.2s 3-act fixed shots dominate (~90% of film), rotating Front (0),
	// Wide Side (1), 3/4-Front Corner (2), Roadside Stop-Pan (4), Big S-Bend Stop-Pan, and rare Vista (3)!
	cycle := []int{0, 1, 2, 4, 0, 1, 2, 3}
	cyclePos := 0
	lastVistaEnd := -30.0

	for cursor < endAll-5.5 {
		// Only once every 11 consecutive fixed shots (~65s), insert one unhurried 5.2s cockpit/hero breather.
		if fixedRun >= 11 && cursor+9.0 < endAll {
			addRolling(5.2)
			continue
		}

		// At big S-bends (spaced >=16s apart): deploy signature NFS5 limited-arc S-bend pan + 2s exit hold!
		if cursor-lastSBendEnd >= 16.0 && lastName != "S弯摇摄" {
			if sh, endT, ok := buildSBendPanShot(samples, cursor); ok {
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
			if kind == 3 && cursor-lastVistaEnd < 24.0 {
				continue // Cap rear-facing 海岸远景 to at most ~1 every 30s!
			}
			for _, side := range []float64{sideToggle, -sideToggle} {
				sh, endT, ok := buildThreeActFixed(samples, cursor, kind, side)
				if ok && sh.Name != lastName {
					shots = append(shots, sh)
					if kind == 3 {
						lastVistaEnd = endT
					}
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
			addRolling(4.8)
		}
	}

	if endAll > cursor+0.8 {
		if len(shots) > 0 && !shots[len(shots)-1].HasTrip {
			// Let the final rolling shot glide smoothly to the finish without an extra cut.
		} else {
			shots = append(shots, replayShot{Start: cursor, Name: "侧前领航"})
		}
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
		// Smooth 0.32s audio cross-in & cross-out so shot transitions never sound abrupt!
		cutIn := smoothstep(shot.Start, shot.Start+0.32, f.Time)
		gain = cutIn * math.Min(1.0, 0.18+24.0/(rng+13.0))

		if rng > 0.5 && f.Speed > 1.0 {
			vel := fwd.Scale(float32(f.Speed))
			radial := float64(vel.Dot(toCam.Scale(1.0 / float32(rng))))
			radial = clamp64(radial, -48, 48)
			doppler = clamp64(343.0/(343.0-radial), 0.88, 1.13)
		}

		if shot.HasPan {
			// S弯摇摄:
			//  1. Before HoldEnd: steady on HoldAim (blind S-bend entry)
			//  2. HoldEnd .. StopTime: smooth tripod pan tracking the R32 across front -> side
			//  3. After StopTime: tripod smoothly comes to rest on StopAim so the R32 drives OUT of frame!
			panIn := smoothstep(shot.HoldEnd, shot.HoldEnd+1.10, f.Time)
			carAim := f.Pos.Add(math3d.Vec3{Y: 0.48})
			stopLock := smoothstep(shot.StopTime-0.25, shot.StopTime+0.10, f.Time)
			liveTarget := carAim.Lerp(shot.StopAim, float32(stopLock))
			look = shot.HoldAim.Lerp(liveTarget, float32(panIn))

			liveFOV := clamp64(17.0+135.0/(rng+5.0), 22.0, 33.0)*(1.0-stopLock) + shot.StopFOV*stopLock
			fov = shot.HoldFOV*(1.0-panIn) + liveFOV*panIn
		} else {
			look = shot.FixedLook
			fov = shot.BaseFOV
		}
	} else {
		drift := float32(math.Sin(f.Time * 0.45))
		var forward, side, h float32
		switch shot.Name {
		case "侧前领航", "领航":
			forward, side, h, fov = 6.2+0.5*drift, -2.15, 0.90+0.14*drift, 32
		case "侧翼跟拍":
			sideDist := float32(-3.65)
			if f.S > -2315 && f.S < -2005 {
				sideDist = -2.85
			}
			forward, side, h, fov = 0.35+0.25*drift, sideDist, 0.80+0.10*drift, 36
		case "车头特写":
			forward, side, h, fov = 4.5+0.30*drift, 1.02+0.24*drift, 0.66+0.08*drift, 34
		case "侧后特写":
			forward, side, h, fov = -4.5, -2.25+0.30*drift, 1.05, 38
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
