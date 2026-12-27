package main

import (
	_ "embed"
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/physics3d"
	"github.com/nsgo-dev/nsgo-game/pkg/vehicle3d"
)

//go:embed data/r32.yaml
var r32ConfigYAML []byte

const (
	stepRate = 60
	stepDur  = time.Second / stepRate
)

const (
	layerGround physics3d.LayerMask = 1 << iota
	layerCar
)

// driveSession runs the Côte d’Azur simulation with vehicle3d physics on physics3d.World.
type driveSession struct {
	coast      *coastWorld
	cfg        vehicle3d.Config
	world      *physics3d.World
	car        *vehicle3d.Vehicle
	prevPos    physics3d.Vec3
	prevRot    physics3d.Quat
	steps      int
	finished   bool
	finishT    float64
	bestT      float64
	station    float64
	autopilot  bool
	braking    bool
	contact    bool
	wheelRoll  float64
	steerAngle float64
	rpm        float64
	load       float64
	speedLimit []float64
	rec        *replayRecorder
	lastTape   *replayTape
}

func toPhys(v math3d.Vec3) physics3d.Vec3 {
	return physics3d.Vec3{X: v.X, Y: v.Y, Z: v.Z}
}

func fromPhys(v physics3d.Vec3) math3d.Vec3 {
	return math3d.Vec3{X: v.X, Y: v.Y, Z: v.Z}
}

func toPhysQuat(q math3d.Quat) physics3d.Quat {
	return physics3d.Quat{X: q.X, Y: q.Y, Z: q.Z, W: q.W}
}

func fromPhysQuat(q physics3d.Quat) math3d.Quat {
	return math3d.Quat{X: q.X, Y: q.Y, Z: q.Z, W: q.W}
}

// buildAutopilotSpeedLimit mirrors pilot.mjs: limits lateral acceleration and
// propagates braking distances backwards along the full 8.98 km route.
func buildAutopilotSpeedLimit() []float64 {
	n := int(routeEnd-routeStart) + 1
	limit := make([]float64, n)
	for i := n - 1; i >= 0; i-- {
		s := routeStart + float64(i)
		curv := routeCurvature(s)
		if curv < 1e-5 {
			curv = 1e-5
		}
		village := smoothstep(160, 310, s) - smoothstep(540, 690, s)
		vmax := 44.0 - village*24.0
		l := math.Min(vmax, math.Sqrt(7.2/curv))
		if i+1 < n {
			brakeReach := math.Sqrt(limit[i+1]*limit[i+1] + 9.5)
			if brakeReach < l {
				l = brakeReach
			}
		}
		limit[i] = l
	}
	return limit
}

func newDriveSession(coast *coastWorld) (*driveSession, error) {
	cfg, err := vehicle3d.ParseConfig(r32ConfigYAML)
	if err != nil {
		return nil, fmt.Errorf("parse r32.yaml: %w", err)
	}
	w := physics3d.NewWorld()
	coast.collider.Friction = 1.0
	coast.collider.Layer = layerGround
	w.AddTriMesh(coast.collider)

	floor := w.AddBody(physics3d.NewStaticBody(
		physics3d.BoxShape(physics3d.Box{HalfExtents: physics3d.Vec3{X: 3000, Y: 1, Z: 6000}}),
		physics3d.Vec3{Y: -12},
	))
	floor.Layer = layerGround
	floor.Mask = layerCar

	startS := routeStart + 8
	startPos, startRot := spawnTransform(startS)
	car, err := vehicle3d.New(w, cfg, toPhys(startPos), toPhysQuat(startRot))
	if err != nil {
		return nil, fmt.Errorf("create R32 vehicle: %w", err)
	}
	car.Body.Layer = layerCar
	car.Body.Mask = layerGround

	ds := &driveSession{
		coast:      coast,
		cfg:        cfg,
		world:      w,
		car:        car,
		prevPos:    car.Body.Pos,
		prevRot:    car.Body.Rot,
		station:    startS,
		rpm:        950,
		speedLimit: buildAutopilotSpeedLimit(),
	}
	ds.rec = newReplayRecorder(ds.snapshot())
	return ds, nil
}

func spawnTransform(s float64) (math3d.Vec3, math3d.Quat) {
	p := routePos(s).Add(math3d.Vec3{Y: 0.9})
	q := yawQuat(routeTangent(s))
	return p, q
}

func (ds *driveSession) snapshot() replayFrame {
	return replayFrame{
		Time:       float64(ds.steps) / stepRate,
		S:          ds.station,
		Offset:     float64(ds.car.Body.Pos.X) - routeX(ds.station),
		Speed:      float64(ds.speedMS()),
		Steer:      ds.steerAngle,
		RPM:        ds.rpm,
		Load:       ds.load,
		WheelRoll:  ds.wheelRoll,
		Gear:       ds.gearLabel(),
		Brake:      ds.braking,
		Contact:    ds.contact,
		FinishTime: ds.finishT,
		HasFinish:  ds.finished,
		Pos:        fromPhys(ds.car.Body.Pos),
		Rot:        fromPhysQuat(ds.car.Body.Rot),
	}
}

func (ds *driveSession) reviewReplay() *replayTape {
	if ds.rec == nil {
		return nil
	}
	t := ds.rec.review(ds.snapshot())
	ds.lastTape = t
	return t
}

func (ds *driveSession) jumpTo(s float64) {
	if s < routeStart+6 {
		s = routeStart + 6
	}
	if s > routeEnd-40 {
		s = routeEnd - 40
	}
	p, q := spawnTransform(s)
	ds.car.Body.Pos = toPhys(p)
	ds.car.Body.Rot = toPhysQuat(q)
	ds.car.Body.Vel = physics3d.Vec3{}
	ds.car.Body.AngVel = physics3d.Vec3{}
	ds.prevPos = ds.car.Body.Pos
	ds.prevRot = ds.car.Body.Rot
	ds.station = s
	ds.wheelRoll = 0
	ds.steerAngle = 0
	ds.rpm = 950
	ds.load = 0
	ds.braking = false
	ds.contact = false
	if s <= routeStart+12 {
		ds.steps = 0
		ds.finished = false
		ds.finishT = 0
		ds.rec = newReplayRecorder(ds.snapshot())
	} else {
		ds.rec = newReplayRecorder(ds.snapshot())
	}
}

func (ds *driveSession) respawnOnRoad() {
	p, q := spawnTransform(ds.station)
	ds.car.Body.Pos = toPhys(p)
	ds.car.Body.Rot = toPhysQuat(q)
	ds.car.Body.Vel = physics3d.Vec3{}
	ds.car.Body.AngVel = physics3d.Vec3{}
	ds.prevPos = ds.car.Body.Pos
	ds.prevRot = ds.car.Body.Rot
}

func (ds *driveSession) restart() {
	ds.autopilot = false
	ds.jumpTo(routeStart + 8)
}

func (ds *driveSession) pose(alpha float32) (math3d.Vec3, math3d.Quat) {
	p := fromPhys(ds.prevPos).Lerp(fromPhys(ds.car.Body.Pos), alpha)
	q := fromPhysQuat(ds.prevRot).Slerp(fromPhysQuat(ds.car.Body.Rot), alpha)
	return p, q
}

func (ds *driveSession) speedMS() float32 {
	return ds.car.Body.Vel.Len()
}

func (ds *driveSession) speedKMH() float32 {
	return ds.speedMS() * 3.6
}

func (ds *driveSession) gearLabel() string {
	fwd := fromPhysQuat(ds.car.Body.Rot).RotateVec3(math3d.Vec3{Z: -1})
	signed := fromPhys(ds.car.Body.Vel).Dot(fwd)
	if signed < -0.5 {
		return "R"
	}
	kmh := signed * 3.6
	switch {
	case kmh < 42:
		return "D1"
	case kmh < 82:
		return "D2"
	case kmh < 126:
		return "D3"
	case kmh < 170:
		return "D4"
	default:
		return "D5"
	}
}

func (ds *driveSession) autopilotInput() vehicle3d.Input {
	pos := fromPhys(ds.car.Body.Pos)
	spd := float64(ds.speedMS())
	lookS := ds.station + 20.0 + spd*0.34
	if lookS > routeEnd-10 {
		lookS = routeEnd - 10
	}
	target := routePos(lookS)
	toTarget := target.Sub(pos)
	toTarget.Y = 0
	if toTarget.LenSq() < 1e-4 {
		return vehicle3d.Input{}
	}
	fwd := fromPhysQuat(ds.car.Body.Rot).RotateVec3(math3d.Vec3{Z: -1})
	right := fromPhysQuat(ds.car.Body.Rot).RotateVec3(math3d.Vec3{X: 1})
	fwd.Y, right.Y = 0, 0
	fwd = fwd.Norm()
	right = right.Norm()
	dir := toTarget.Norm()

	cross := dir.Dot(right)
	steer := float32(math.Max(-1, math.Min(1, float64(cross)*2.5)))

	idx := int(math.Floor(math.Min(routeEnd, ds.station+spd*0.32) - routeStart))
	if idx < 0 {
		idx = 0
	}
	if idx >= len(ds.speedLimit) {
		idx = len(ds.speedLimit) - 1
	}
	targetSpeed := ds.speedLimit[idx]
	if ds.finished || ds.station > routeEnd-85 {
		targetSpeed = 0
	}
	err := targetSpeed - spd
	throttle := float32(math.Max(0, math.Min(1, 0.24+err*0.48)))
	brake := float32(math.Max(0, math.Min(1, (-err-0.55)*0.36)))
	if fwd.Dot(dir) < 0 {
		throttle = 0.35
	}
	return vehicle3d.Input{
		Throttle: throttle,
		Brake:    brake,
		Steer:    steer,
	}
}

func (ds *driveSession) step(in vehicle3d.Input) {
	ds.prevPos = ds.car.Body.Pos
	ds.prevRot = ds.car.Body.Rot

	if ds.autopilot || ds.finished {
		in = ds.autopilotInput()
	}

	ds.car.SetInput(in)
	ds.car.Step(ds.world, stepDur)
	ds.world.Step(stepDur)

	s := float64(-ds.car.Body.Pos.Z)
	if s < routeStart {
		s = routeStart
	}
	if s > routeEnd {
		s = routeEnd
	}
	ds.station = s

	// Roadside curb/barrier soft scrape telemetry.
	off := math.Abs(float64(ds.car.Body.Pos.X) - routeX(s))
	ds.contact = off > 4.95 && ds.speedMS() > 3

	// Update visual wheel spin, steering, brake state (manual brake, handbrake, or corner assist), RPM, and load.
	dt := stepDur.Seconds()
	spd := float64(ds.speedMS())
	ds.wheelRoll += spd * dt / 0.33
	ds.steerAngle += (float64(in.Steer) - ds.steerAngle) * 0.2
	ds.braking = in.Brake > 0.03 || in.Handbrake

	kmh := spd * 3.6
	var gearMax float64 = 46
	switch ds.gearLabel() {
	case "D2":
		gearMax = 88
	case "D3":
		gearMax = 132
	case "D4":
		gearMax = 176
	case "D5":
		gearMax = 228
	}
	targetRPM := 950.0 + (kmh/gearMax)*6400.0 + float64(in.Throttle)*650.0
	if targetRPM > 7900 {
		targetRPM = 7900
	}
	ds.rpm += (targetRPM - ds.rpm) * 0.14
	ds.load += (float64(in.Throttle) - ds.load) * 0.16

	// Auto-recovery if flipped or off the cliff.
	up := fromPhysQuat(ds.car.Body.Rot).RotateVec3(math3d.Vec3Up())
	roadH := routeY(s)
	if up.Y < 0.2 || float64(ds.car.Body.Pos.Y) < roadH-8.0 {
		ds.respawnOnRoad()
		return
	}

	ds.steps++
	ds.rec.capture(ds.snapshot())

	if !ds.finished && ds.station >= routeEnd-25 {
		ds.finished = true
		ds.finishT = float64(ds.steps) / stepRate
		if ds.bestT == 0 || ds.finishT < ds.bestT {
			ds.bestT = ds.finishT
		}
	}
}
