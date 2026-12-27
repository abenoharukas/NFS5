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
	stepRate      = 60
	stepDur       = time.Second / stepRate
	ghostInterval = 3
)

const (
	layerGround physics3d.LayerMask = 1 << iota
	layerCar
)

// driveSession runs the Côte d’Azur simulation with vehicle3d physics on physics3d.World.
type driveSession struct {
	coast    *coastWorld
	cfg      vehicle3d.Config
	world    *physics3d.World
	car      *vehicle3d.Vehicle
	prevPos  physics3d.Vec3
	prevRot  physics3d.Quat
	steps    int
	finished bool
	finishT  float64
	bestT    float64
	station  float64
	autopilot bool
	ghostRec vehicle3d.GhostRecorder
	lastGhost *vehicle3d.Ghost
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

func newDriveSession(coast *coastWorld) (*driveSession, error) {
	cfg, err := vehicle3d.ParseConfig(r32ConfigYAML)
	if err != nil {
		return nil, fmt.Errorf("parse r32.yaml: %w", err)
	}
	w := physics3d.NewWorld()
	coast.collider.Friction = 1.0
	coast.collider.Layer = layerGround
	w.AddTriMesh(coast.collider)

	// Safety sea floor below y = 0 so a car falling off never enters NaN space.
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

	return &driveSession{
		coast:    coast,
		cfg:      cfg,
		world:    w,
		car:      car,
		prevPos:  car.Body.Pos,
		prevRot:  car.Body.Rot,
		station:  startS,
		ghostRec: vehicle3d.GhostRecorder{Interval: ghostInterval},
	}, nil
}

func spawnTransform(s float64) (math3d.Vec3, math3d.Quat) {
	p := routePos(s).Add(math3d.Vec3{Y: 0.9})
	q := yawQuat(routeTangent(s))
	return p, q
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
	if s <= routeStart+12 {
		ds.steps = 0
		ds.finished = false
		ds.finishT = 0
		ds.ghostRec.Reset()
	}
}

func (ds *driveSession) respawnOnRoad() {
	ds.jumpTo(ds.station)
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
	// Estimate 5-speed automatic gear label from speed and reverse velocity.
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
	lookS := ds.station + 22.0 + float64(ds.speedMS())*0.35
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

	// Positive steer turns right (+X) in vehicle3d controls.
	cross := dir.Dot(right)
	steer := float32(math.Max(-1, math.Min(1, float64(cross)*2.4)))

	// Slow down smoothly for upcoming bends and finish line.
	curv := math.Max(routeCurvature(ds.station+25), routeCurvature(ds.station+55))
	targetSpeed := 34.0
	if curv > 0.008 {
		targetSpeed = 23.0
	}
	if curv > 0.016 {
		targetSpeed = 16.0
	}
	if ds.station > routeEnd-90 {
		targetSpeed = 0
	}
	spd := float64(ds.speedMS())
	var throttle, brake float32
	if spd < targetSpeed-1.0 {
		throttle = 0.92
	} else if spd > targetSpeed+2.5 {
		brake = 0.65
	}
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

	if ds.autopilot {
		in = ds.autopilotInput()
	}

	ds.car.SetInput(in)
	ds.car.Step(ds.world, stepDur)
	ds.world.Step(stepDur)

	// Track longitudinal station directly from world Z (-s).
	s := float64(-ds.car.Body.Pos.Z)
	if s < routeStart {
		s = routeStart
	}
	if s > routeEnd {
		s = routeEnd
	}
	ds.station = s

	// Gentle recovery if flipped or plunged far below the road height.
	up := fromPhysQuat(ds.car.Body.Rot).RotateVec3(math3d.Vec3Up())
	roadH := routeY(s)
	if up.Y < 0.2 || float64(ds.car.Body.Pos.Y) < roadH-8.0 {
		ds.respawnOnRoad()
		return
	}

	ds.steps++
	ds.ghostRec.Record(ds.car.Body.Pos, ds.car.Body.Rot)

	if !ds.finished && ds.station >= routeEnd-25 {
		ds.finished = true
		ds.finishT = float64(ds.steps) / stepRate
		if ds.bestT == 0 || ds.finishT < ds.bestT {
			ds.bestT = ds.finishT
		}
		ds.ghostRec.Finish(ds.car.Body.Pos, ds.car.Body.Rot)
		ds.lastGhost = ds.ghostRec.Ghost(stepRate, ds.steps)
	}
}
