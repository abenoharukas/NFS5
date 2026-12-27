package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

// Exact port of drive.mjs + pilot.mjs for the offline full-course demonstration (B 自动观赛),
// producing the exact ~4:39 finish + braking stop (~4:46 total) in <10 ms for instant Cinema Replay!

var r32Ratios = [5]float64{3.21, 1.93, 1.30, 1.0, 0.78}

type simCar struct {
	s, offset, heading, speed, steer, roll float64
	assist, pitch, lean                    float64
	gear                                   int
	rpm, shift, time, load                 float64
	brake, contact, finished               bool
	hasFinish, hasStopped                  bool
	finishTime, stoppedAt                  float64
}

func routeTangentAngle(s float64) float64 {
	return math.Atan((routeX(s+1) - routeX(s-1)) / 2.0)
}

func resetSimCar(s float64) simCar {
	return simCar{
		s:       s,
		offset:  1.6,
		heading: routeTangentAngle(s),
		gear:    1,
		rpm:     900,
	}
}

func followRoadTurn(c *simCar) float64 {
	road := routeTangentAngle(c.s)
	ahead := math.Max(3.0, c.speed*0.18*math.Cos(road))
	yawRate := (routeTangentAngle(c.s+ahead) - road) * c.speed * math.Cos(road) / ahead
	correction := (0.85 - c.offset) * math.Cos(road) * 4.0 / math.Max(10.0, c.speed)
	return (yawRate + correction - 2.0*(c.heading-road)) / math.Min(1.03, 24.0/math.Max(1.0, c.speed))
}

type simInput struct {
	turn, gas, brake float64
}

func stoppingSimInput(c *simCar) simInput {
	pressure := 0.16 + 0.56*smoothstep(0, 0.55, c.time-c.finishTime)
	return simInput{
		turn:  followRoadTurn(c),
		gas:   0,
		brake: pressure * (0.38 + 0.62*smoothstep(0, 6, c.speed)),
	}
}

func clamp64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func advanceSimCar(c *simCar, dt float64, in simInput, onStep func(*simCar)) {
	for dt > 0 && !c.finished {
		h := math.Min(dt, 1.0/120.0)
		dt -= h
		if c.hasFinish {
			in = stoppingSimInput(c)
		}
		s, speed := c.s, c.speed
		road := routeTangentAngle(s)
		grade := (routeY(s+1) - routeY(s-1)) * 0.5
		ease := func(rate float64) float64 { return 1 - math.Exp(-rate*h) }

		steerRate := 11.0
		if in.turn != 0 {
			steerRate = 6.5
		}
		c.steer += (in.turn - c.steer) * ease(steerRate)

		ahead := clamp64(speed*1.1, 12, 55) * math.Cos(road)
		curve := math.Abs(routeTangentAngle(s+ahead)-road) * math.Cos(road) / ahead
		corner := clamp64((speed*speed*curve-6)/6, 0, 1)
		hardTurn := clamp64((math.Abs(c.steer)-0.68)/0.32, 0, 1) * clamp64((speed-19)/18, 0, 1)
		c.assist += (math.Max(corner, hardTurn*0.72) - c.assist) * ease(7)

		pedal := in.brake
		c.brake = pedal > 0.03 || c.assist > 0.15
		c.shift = math.Max(0, c.shift-h)

		revs := func() float64 { return speed * 123.3 * r32Ratios[c.gear-1] }
		if c.shift == 0 {
			old := c.gear
			if revs() > 7200 && old < 5 {
				c.gear++
			} else if revs() < 3300 && old > 1 {
				c.gear--
			}
			if old != c.gear {
				c.shift = 0.22
			}
		}

		if in.gas > 0 && in.brake == 0 && c.shift == 0 {
			c.load = in.gas * clamp64(1-c.assist*6.7, 0, 1)
		} else {
			c.load = 0
		}
		c.rpm += (math.Max(900+c.load*1800, revs()) - c.rpm) * (1 - math.Exp(-17*h))

		drive := c.load * math.Min(6.4, 150/math.Max(speed, 1))
		drag := 0.45 + 0.00042*speed*speed + 9.81*grade*math.Cos(road)
		braking := 0.0
		if pedal > 0 {
			braking = 11 * pedal
		} else if c.brake {
			braking = (c.assist - 0.15) * 8
		}
		accel := drive - drag - braking
		c.speed = clamp64(speed+h*accel, 0, 69)
		push := (c.speed - speed) / h
		c.pitch += (push*0.0016 - c.pitch) * ease(8)

		errH := c.heading - road
		rate := c.steer*math.Min(math.Min(speed*0.15, 1.03), 24/math.Max(speed, 1)) - errH*4.6
		grip := 12 / math.Max(speed, 1)
		if c.hasFinish {
			grip = 1.1
		}
		lateral := speed * clamp64(rate, -grip, grip)
		c.lean += (lateral*0.0025 - c.lean) * ease(7)
		c.heading = road + clamp64(errH+clamp64(rate, -grip, grip)*h, -0.52, 0.52)

		ds := c.speed * h / math.Hypot(1, grade*math.Cos(c.heading))
		c.roll += ds / 0.319
		c.s = s + ds*math.Cos(c.heading)
		c.offset += ds*math.Sin(c.heading) - (routeX(c.s) - routeX(s))

		angle := routeTangentAngle(c.s)
		margin := (0.94 + 2.25*math.Abs(math.Sin(c.heading-angle))) / math.Cos(angle)
		limit := 4.78 - margin
		c.contact = math.Abs(c.offset) > limit
		if c.contact {
			if c.offset < 0 {
				c.offset = -limit
			} else {
				c.offset = limit
			}
			c.speed *= math.Exp(-math.Abs(c.heading-angle)*0.85 - 1.2*h)
			c.heading = angle
		}

		c.time += h
		if c.s >= routeEnd {
			if !c.hasFinish {
				c.hasFinish = true
				c.finishTime = c.time
			}
			if c.speed == 0 {
				if !c.hasStopped {
					c.hasStopped = true
					c.stoppedAt = c.time
				}
				if c.time-c.stoppedAt >= 1.4 {
					c.finished = true
				}
			}
		}
		if onStep != nil {
			onStep(c)
		}
	}
}

func (c *simCar) toReplayFrame() replayFrame {
	grade := (routeY(c.s+1) - routeY(c.s-1)) * 0.5
	px := float32(routeX(c.s) + c.offset)
	py := float32(routeY(c.s) + 0.45)
	pz := float32(-c.s)

	// Compose exact Three.js XYZ Euler + local pitch/lean matching r32.js:149-151.
	qPitch := math3d.QuatFromAxisAngle(math3d.Vec3{X: 1}, float32(math.Atan(grade)+c.pitch))
	qYaw := math3d.QuatFromAxisAngle(math3d.Vec3Up(), float32(-c.heading))
	qRoll := math3d.QuatFromAxisAngle(math3d.Vec3{Z: 1}, float32(c.lean))
	rot := qYaw.Mul(qPitch).Mul(qRoll)

	return replayFrame{
		Time:       c.time,
		S:          c.s,
		Offset:     c.offset,
		Heading:    c.heading,
		Speed:      c.speed,
		Steer:      c.steer,
		Roll:       c.roll,
		Pitch:      c.pitch,
		Lean:       c.lean,
		RPM:        c.rpm,
		Load:       c.load,
		WheelRoll:  c.roll,
		Gear:       fmt.Sprintf("D%d", c.gear),
		Brake:      c.brake,
		Contact:    c.contact,
		FinishTime: c.finishTime,
		HasFinish:  c.hasFinish,
		StoppedAt:  c.stoppedAt,
		HasStopped: c.hasStopped,
		Pos:        math3d.Vec3{X: px, Y: py, Z: pz},
		Rot:        rot,
	}
}

// runDemonstration runs the entire 8.98 km Côte d’Azur autonomous lap offline (~5 ms)
// and returns the complete Cinema Replay tape with all 18 tripods + 4 corner reveals!
func runDemonstration() *replayTape {
	n := int(routeEnd-routeStart) + 1
	limit := make([]float64, n)
	for i := n - 1; i >= 0; i-- {
		s := routeStart + float64(i)
		curv := math.Abs(routeTangentAngle(s+4)-routeTangentAngle(s-4)) * math.Cos(routeTangentAngle(s)) / 8.0
		if curv < 1e-6 {
			curv = 1e-6
		}
		village := smoothstep(160, 310, s) - smoothstep(540, 690, s)
		nextLim := 49.0
		if i+1 < n {
			nextLim = limit[i+1]
		}
		limit[i] = math.Min(49.0-village*28.0, math.Min(math.Sqrt(6.3/curv), math.Sqrt(nextLim*nextLim+10.0)))
	}

	car := resetSimCar(routeStart)
	rec := newReplayRecorder(car.toReplayFrame())
	capture := func(c *simCar) {
		rec.capture(c.toReplayFrame())
	}

	for car.s < routeEnd && car.time < 600 {
		turn := followRoadTurn(&car)
		idx := int(math.Floor(math.Min(routeEnd, car.s+car.speed*0.32) - routeStart))
		if idx < 0 {
			idx = 0
		}
		if idx >= n {
			idx = n - 1
		}
		errV := limit[idx] - car.speed
		gas := clamp64(0.24+errV*0.52, 0, 1)
		brake := clamp64((-errV-0.55)*0.36, 0, 1)
		advanceSimCar(&car, 1.0/30.0, simInput{turn: turn, gas: gas, brake: brake}, capture)
	}
	for !car.finished && car.time < 630 {
		advanceSimCar(&car, 1.0/30.0, simInput{}, capture)
	}
	return rec.review(car.toReplayFrame())
}
