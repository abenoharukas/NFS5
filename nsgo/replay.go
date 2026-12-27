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

// replayShot defines one editorial camera cut in the auto-director timeline.
//
// Two dominant pre-staged fixed-tripod styles make up >80% of the director cut:
//  1. "远弯预置" (HasTrip && HasHold): Camera is locked still on an empty bend with a telephoto lens
//     while the unseen car's engine roars closer for ~2s; ~2s in, the car sweeps around the curve into
//     frame, and the tripod then smoothly pans through the pass-by.
//  2. "定点空镜" (HasTrip && FixedFlyby): Camera is 100% locked still aiming forward down the scenic
//     road. For the first ~2.05s the car approaches unseen from behind the camera (engine swelling with
//     Doppler shift), then blasts past the lens into the frame and rockets down the road ahead.
type replayShot struct {
	Start      float64
	Name       string
	HasTrip    bool
	Tripod     [3]float64 // station, lateral offset, height
	HasHold    bool
	HoldAim    math3d.Vec3
	HoldTime   float64
	HoldFOV    float64
	FixedFlyby bool
	FixedLook  math3d.Vec3
	FixedFOV   float64
}

// replayTape holds a recorded run and its precomputed director cut list.
type replayTape struct {
	Frames   []replayFrame
	Duration float64
	Shots    []replayShot
}

// 54 curated roadside tripod placements along the 8.98 km Côte d’Azur route (~every 155 m)
// so pre-staged fixed shots chain seamlessly back-to-back (~85%+ of the entire replay!).
// Heights inside the mountain gallery (-2290..-2020) stay <= 2.4 m under its 7.5 m ceiling.
var replayTripods = [][3]float64{
	{-3930, -4.3, 1.15}, {-3775, 4.3, 2.5}, {-3620, -4.4, 1.7}, {-3465, 4.4, 3.0},
	{-3310, -4.3, 2.1}, {-3155, 4.4, 3.3}, {-3000, -4.4, 1.8}, {-2845, 4.3, 2.8},
	{-2690, -4.3, 3.4}, {-2535, 4.3, 2.3}, {-2385, -4.3, 1.9}, {-2235, -4.1, 1.35},
	{-2085, 4.1, 1.55}, {-1930, -4.4, 2.6}, {-1775, 4.4, 3.0}, {-1620, -4.3, 1.6},
	{-1465, 4.4, 2.7}, {-1310, -4.4, 1.8}, {-1155, 4.4, 2.5}, {-1000, -4.4, 1.7},
	{-845, 4.4, 3.4}, {-690, -4.3, 2.2}, {-535, 4.3, 2.9}, {-380, -4.3, 2.0},
	{-225, 4.3, 2.7}, {-75, -4.3, 2.3}, {75, -4.2, 1.4}, {225, 4.1, 1.9},
	{375, 4.1, 1.5}, {525, -4.2, 2.0}, {680, 4.3, 2.3}, {835, -4.4, 1.25},
	{990, 4.4, 2.8}, {1145, -4.3, 1.9}, {1300, 4.3, 2.4}, {1455, -4.3, 2.5},
	{1610, 4.4, 2.1}, {1765, -4.4, 1.8}, {1920, 4.3, 2.7}, {2075, -4.3, 2.2},
	{2230, 4.4, 3.0}, {2385, -4.4, 1.9}, {2540, 4.3, 2.8}, {2695, -4.3, 1.5},
	{2850, 4.4, 2.6}, {3005, -4.4, 1.4}, {3160, 4.3, 2.9}, {3315, -4.3, 2.2},
	{3470, 4.4, 3.1}, {3625, -4.3, 1.6}, {3780, 4.3, 2.4}, {3940, -4.3, 1.8},
	{4110, 4.3, 2.3}, {4285, -4.3, 1.45},
}

var replayOnboardSequence = []string{"车内", "车头特写", "侧后特写", "追随", "领航", "俯拍"}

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

func tripodWorldPos(tr [3]float64) math3d.Vec3 {
	return math3d.Vec3{
		X: float32(routeX(tr[0]) + tr[1]),
		Y: float32(routeY(tr[0]) + tr[2]),
		Z: float32(-tr[0]),
	}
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

func buildDirectorCut(samples []replayFrame) []replayShot {
	if len(samples) == 0 {
		return []replayShot{{Start: 0, Name: "追随"}}
	}
	var shots []replayShot
	cursor := 0.0
	seqIdx := 0
	fixedRun := 0

	fillOnboard := func(until float64) {
		if until-cursor < 0.4 {
			return
		}
		count := int(math.Round((until - cursor) / 3.4))
		if count < 1 {
			count = 1
		}
		for i := 0; i < count; i++ {
			shots = append(shots, replayShot{
				Start: cursor + (until-cursor)*float64(i)/float64(count),
				Name:  replayOnboardSequence[seqIdx%len(replayOnboardSequence)],
			})
			seqIdx++
		}
		cursor = until
		fixedRun = 0
	}

	for _, tripod := range replayTripods {
		at := -1
		for i, fr := range samples {
			if fr.S >= tripod[0] {
				at = i
				break
			}
		}
		if at <= 2 {
			continue
		}
		pass := samples[at]
		if pass.Speed < 5.5 {
			continue
		}

		// After 7 consecutive pre-staged fixed shots, allow one short ~2.5s onboard accent if room permits.
		if fixedRun >= 7 && pass.Time-cursor > 6.5 {
			fillOnboard(cursor + 2.5)
		}

		camPos := tripodWorldPos(tripod)
		station := tripod[0]

		// Try Style 1 ("远弯预置"): pre-stage ~2.85s before pass looking upstream at an oncoming curve!
		// Allow trimming the previous shot's exit tail slightly (as long as the previous shot played >= 3.3s)
		// so oncoming bend reveals and downstream locked fly-bys alternate richly across the whole course!
		earlyT := pass.Time - 2.85
		appearT := pass.Time - 0.90
		endBendT := math.Min(samples[len(samples)-1].Time, pass.Time+1.45)
		minPrevEnd := cursor
		if len(shots) > 0 {
			minPrevEnd = math.Max(shots[len(shots)-1].Start+3.3, cursor-1.15)
		}

		usedBend := false
		if earlyT >= minPrevEnd && earlyT >= samples[0].Time+0.2 {
			earlyFr := samples[findSampleAtTime(samples, earlyT)]
			appearFr := samples[findSampleAtTime(samples, appearT)]

			toEarly := earlyFr.Pos.Sub(camPos)
			toAppear := appearFr.Pos.Sub(camPos)
			bEarly := math.Atan2(float64(toEarly.X), float64(-toEarly.Z))
			bAppear := math.Atan2(float64(toAppear.X), float64(-toAppear.Z))
			diff := bEarly - bAppear
			for diff > math.Pi {
				diff -= 2 * math.Pi
			}
			for diff < -math.Pi {
				diff += 2 * math.Pi
			}

			// Upstream bend turns across the frame by at least ~7.5 degrees.
			if math.Abs(diff) >= 0.13 && station-appearFr.S > 12 {
				const holdVFOV = 18.0 // tight telephoto: half-hFOV at 16:9 is ~0.275 rad (~15.7 deg)
				const halfHFOV = 0.275
				sign := 1.0
				if diff > 0 {
					sign = -1.0
				}
				// Ensure aimBearing pushes earlyFr outside the telephoto frustum for the first ~1.8-2.0s!
				bias := math.Max(0.15, halfHFOV*1.12-math.Abs(diff)*0.55)
				aimBearing := bAppear + sign*bias
				distXZ := math.Hypot(float64(toAppear.X), float64(toAppear.Z))
				holdAim := math3d.Vec3{
					X: camPos.X + float32(math.Sin(aimBearing)*distXZ),
					Y: appearFr.Pos.Y + 0.38,
					Z: camPos.Z - float32(math.Cos(aimBearing)*distXZ),
				}

				checkFr := samples[findSampleAtTime(samples, earlyT+1.05)]
				toCheck := checkFr.Pos.Sub(camPos)
				bCheck := math.Atan2(float64(toCheck.X), float64(-toCheck.Z))
				dCheck := math.Abs(bCheck - aimBearing)
				if dCheck > math.Pi {
					dCheck = 2*math.Pi - dCheck
				}
				if dCheck > halfHFOV*0.95 {
					startT := earlyT
					if startT-cursor > 3.8 {
						fillOnboard(startT)
					} else if len(shots) == 0 {
						startT = 0
					}
					shots = append(shots, replayShot{
						Start:    startT,
						Name:     "远弯预置",
						HasTrip:  true,
						Tripod:   tripod,
						HasHold:  true,
						HoldAim:  holdAim,
						HoldTime: appearT,
						HoldFOV:  holdVFOV,
					})
					cursor = endBendT
					fixedRun++
					usedBend = true
				}
			}
		}
		if usedBend {
			continue
		}

		// Style 2 ("定点空镜"): 100% locked-off fixed camera aiming forward down the scenic road!
		// Cut in 2.05s BEFORE the car reaches the tripod: for the first 2.0s the car is behind the camera
		// (unseen, pure approaching 6-cylinder engine roar), then blasts into frame at ~2.05s!
		flyStartT := pass.Time - 2.05
		flyEndT := math.Min(samples[len(samples)-1].Time, pass.Time+2.35)
		if flyStartT < cursor-0.25 || flyEndT-math.Max(cursor, flyStartT) < 2.8 {
			continue
		}
		startT := math.Max(cursor, flyStartT)
		// Chain directly from the previous fixed shot unless the gap is > 3.8s!
		if startT-cursor > 3.8 {
			fillOnboard(startT)
		} else if len(shots) == 0 && pass.Time <= 4.5 {
			startT = 0
		}

		lookAhead := 36.0
		if station > -2300 && station < -2020 {
			lookAhead = 26.0 // keep sightline inside mountain gallery curve
		}
		lookS := math.Min(routeEnd+40, station+lookAhead)
		// Subtle scenic framing bias (e.g. glance slightly toward the freighter in the bay or lighthouse).
		biasX := -tripod[1] * 0.25
		if station > -220 && station < 90 {
			biasX += 5.5 // frame the coastal freighter alongside the road!
		} else if station > 3180 && station < 3300 {
			biasX += 4.5 // frame the cape lighthouse!
		}
		fixedLook := math3d.Vec3{
			X: float32(routeX(lookS) + biasX),
			Y: float32(routeY(lookS) + 1.05),
			Z: float32(-lookS),
		}
		shots = append(shots, replayShot{
			Start:      startT,
			Name:       "定点空镜",
			HasTrip:    true,
			Tripod:     tripod,
			FixedFlyby: true,
			FixedLook:  fixedLook,
			FixedFOV:   38.0,
		})
		cursor = flyEndT
		fixedRun++
	}

	end := samples[len(samples)-1].Time
	if samples[len(samples)-1].HasFinish && end > cursor {
		fin := samples[len(samples)-1].FinishTime
		if fin-cursor > 1.2 {
			fillOnboard(fin)
		}
		// Final finish-line locked roadside shot watching the R32 brake to a stop.
		shots = append(shots, replayShot{Start: math.Max(cursor, fin), Name: "追随"})
	} else if len(shots) == 0 || end-cursor > 1.0 {
		fillOnboard(end)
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
		eye = tripodWorldPos(shot.Tripod)
		toCam := eye.Sub(f.Pos)
		rng := float64(toCam.Len())

		// Realistic trackside distance gain: clearly audible (~0.24..0.55) during the 2s unseen approach,
		// swelling to 1.0 at pass-by, with a smooth 0.22s micro-fade at cut start to avoid audio clicks!
		cutIn := smoothstep(shot.Start, shot.Start+0.22, f.Time)
		gain = cutIn * math.Min(1.0, 0.16+22.0/(rng+14.0))

		// Subtle acoustic Doppler pitch shift on fixed roadside cameras!
		if rng > 0.5 && f.Speed > 1.0 {
			vel := fwd.Scale(float32(f.Speed))
			radial := float64(vel.Dot(toCam.Scale(1.0 / float32(rng))))
			radial = clamp64(radial, -48, 48)
			doppler = clamp64(343.0/(343.0-radial), 0.88, 1.13)
		}

		if shot.FixedFlyby {
			// 100% locked-off fixed camera: zero panning! Car is unseen behind lens for ~2s, then blasts into frame!
			look = shot.FixedLook
			fov = shot.FixedFOV
		} else if shot.HasHold {
			// Locked still on the empty bend for ~2s, then smoothly unlocks & pans as the R32 enters and passes!
			pan := float32(smoothstep(shot.HoldTime-0.10, shot.HoldTime+0.85, f.Time))
			carAim := f.Pos.Add(math3d.Vec3{Y: 0.45})
			look = shot.HoldAim.Lerp(carAim, pan)
			passFOV := math.Min(68, 16+210/math.Max(rng, 2.5))
			fov = shot.HoldFOV*(1-float64(pan)) + passFOV*float64(pan)
		} else {
			look = f.Pos.Add(math3d.Vec3{Y: 0.45})
			fov = math.Min(72, 14+220/math.Max(rng, 2.0))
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
