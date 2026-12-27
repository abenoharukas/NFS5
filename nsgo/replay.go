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
type replayShot struct {
	Start   float64
	Name    string
	HasTrip bool
	Tripod  [3]float64 // station, lateral offset, height
	HasHold bool
	HoldS   float64
	HoldOff float64
	HoldT   float64
}

// replayTape holds a recorded run and its precomputed director cut list.
type replayTape struct {
	Frames   []replayFrame
	Duration float64
	Shots    []replayShot
}

// 18 roadside tripod cameras along Côte d’Azur (matching replay.mjs).
var replayTripods = [][3]float64{
	{-3955, -4.6, 1.1}, {-3510, 4.6, 4.0}, {-3080, -4.6, 2.0}, {-2580, 4.6, 4.5},
	{-2175, -4.6, 1.2}, {-1650, 4.6, 3.0}, {-1120, -4.6, 1.6}, {-620, 4.6, 4.0},
	{-65, -4.6, 3.2}, {421, 4.6, 2.2}, {855, -4.6, 1.1}, {1390, 4.6, 4.0},
	{1840, -4.6, 2.0}, {2340, 4.6, 3.0}, {2780, -4.6, 1.3}, {3280, 4.6, 4.0},
	{3830, -4.6, 2.4}, {4390, -4.6, 1.5},
}

var replayApproaches = map[float64]bool{
	-3080: true, -620: true, 2340: true, 2780: true,
}

var replaySequence = []string{"车头特写", "追随", "领航", "俯拍", "侧后特写", "追随"}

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

func buildDirectorCut(samples []replayFrame) []replayShot {
	if len(samples) == 0 {
		return []replayShot{{Start: 0, Name: "追随"}}
	}
	var shots []replayShot
	cursor := 0.0
	seqIdx := 0

	fill := func(until float64) {
		count := int(math.Round((until - cursor) / 4.6))
		if count < 1 {
			count = 1
		}
		for i := 0; i < count; i++ {
			shots = append(shots, replayShot{
				Start: cursor + (until-cursor)*float64(i)/float64(count),
				Name:  replaySequence[seqIdx%len(replaySequence)],
			})
			seqIdx++
		}
		cursor = until
	}

	for _, tripod := range replayTripods {
		at := -1
		for i, fr := range samples {
			if fr.S >= tripod[0] {
				at = i
				break
			}
		}
		if at <= 0 {
			continue
		}
		pass := samples[at]
		if pass.Speed < 6 {
			continue
		}
		a, b := at, at
		for a > 0 && pass.S-samples[a-1].S < 46 && pass.Time-samples[a-1].Time < 2.5 {
			a--
		}
		for b+1 < len(samples) && samples[b+1].S-pass.S < 38 && samples[b+1].Time-pass.Time < 1.9 {
			b++
		}
		var hasHold bool
		var holdS, holdOff, holdT float64
		if replayApproaches[tripod[0]] && pass.Time-cursor > 7 {
			first := a
			for i, fr := range samples {
				if fr.Time >= pass.Time-5.2 {
					first = i
					break
				}
			}
			aimIdx := at
			for i, fr := range samples {
				if fr.Time >= pass.Time-1.25 {
					aimIdx = i
					break
				}
			}
			aim := samples[aimIdx]
			station, side := tripod[0], tripod[1]
			bearing := func(fr replayFrame) float64 {
				return math.Atan2(routeX(fr.S)+fr.Offset-routeX(station)-side, station-fr.S)
			}
			if math.Abs(bearing(samples[first])-bearing(aim)) > 0.24 && station-aim.S > 14 {
				a = first
				hasHold = true
				holdS, holdOff, holdT = aim.S, aim.Offset, aim.Time
			}
		}
		st := samples[a].Time
		if st < cursor || samples[b].Time-st < 1.25 {
			continue
		}
		if st-cursor >= 1.6 {
			fill(st)
		} else if len(shots) == 0 && samples[0].S < pass.S-50 {
			continue
		}
		name := "路旁摇摄"
		if hasHold {
			name = "弯道远景"
		}
		shotStart := st
		if len(shots) == 0 {
			shotStart = 0
		}
		shots = append(shots, replayShot{
			Start:   shotStart,
			Name:    name,
			HasTrip: true,
			Tripod:  tripod,
			HasHold: hasHold,
			HoldS:   holdS,
			HoldOff: holdOff,
			HoldT:   holdT,
		})
		cursor = samples[b].Time
	}

	end := samples[len(samples)-1].Time
	if samples[len(samples)-1].HasFinish && end > cursor {
		fin := samples[len(samples)-1].FinishTime
		if fin > cursor {
			fill(fin)
		}
		shots = append(shots, replayShot{Start: math.Max(cursor, fin), Name: "追随"})
	} else if len(shots) == 0 || end-cursor > 1 {
		fill(end)
	}
	return shots
}

// directReplayCamera computes the camera and audio gain for a replay frame + shot.
func directReplayCamera(f replayFrame, shot replayShot, aspect float32) (scene3d.Camera, float64, bool) {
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
		eye := f.Pos.Add(fwd.Scale(0.28)).Add(right.Scale(0.32)).Add(math3d.Vec3{Y: 0.72})
		look := eye.Add(fwd.Scale(28)).Sub(math3d.Vec3{Y: 0.6})
		cam := scene3d.NewPerspectiveCamera(eye, math3d.DegToRad(62), aspect, 0.15, 1600)
		cam.LookAt(look, math3d.Vec3Up())
		return *cam, 1.0, true
	}

	drift := float32(math.Sin(f.Time * 0.64))
	var eye, look math3d.Vec3
	fov := 40.0
	gain := 1.0

	if shot.HasTrip {
		station, lateral, height := shot.Tripod[0], shot.Tripod[1], shot.Tripod[2]
		eye = math3d.Vec3{
			X: float32(routeX(station) + lateral),
			Y: float32(routeY(station) + height),
			Z: float32(-station),
		}
		d := eye.Sub(f.Pos)
		rng := math.Sqrt(float64(d.X*d.X + d.Z*d.Z + (d.Y-0.7)*(d.Y-0.7)))
		fov = math.Min(78, 14+220/math.Max(rng, 2))
		gain = math.Min(1, 10/(rng+3))
		look = f.Pos.Add(math3d.Vec3{Y: 0.45})
	} else {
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

	if shot.HasHold {
		pan := float32(smoothstep(shot.HoldT-0.85, shot.HoldT+0.4, f.Time))
		holdPos := math3d.Vec3{
			X: float32(routeX(shot.HoldS) + shot.HoldOff),
			Y: float32(routeY(shot.HoldS) + 0.55),
			Z: float32(-shot.HoldS),
		}
		look = holdPos.Lerp(look, pan)
		fov = 22*(1-float64(pan)) + fov*float64(pan)
		gain *= smoothstep(shot.Start+0.95, shot.Start+2.65, f.Time)
	}

	cam := scene3d.NewPerspectiveCamera(eye, math3d.DegToRad(float32(fov)), aspect, 0.2, 1600)
	cam.LookAt(look, math3d.Vec3Up())
	return *cam, gain, false
}
