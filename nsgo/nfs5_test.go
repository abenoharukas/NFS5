package main

import (
	"math"
	"testing"
)

func TestLoadR32AndCoast(t *testing.T) {
	parts, err := loadR32Model()
	if err != nil {
		t.Fatalf("loadR32Model failed: %v", err)
	}
	if len(parts) == 0 {
		t.Fatal("expected R32 GLB primitives, got 0")
	}
	totalTris := 0
	for _, p := range parts {
		totalTris += len(p.mesh.Indices) / 3
	}
	t.Logf("R32 GLB loaded: %d parts, %d triangles", len(parts), totalTris)

	coast := buildCoast()
	if len(coast.mesh.Indices) == 0 || len(coast.seaMesh.Indices) == 0 {
		t.Fatal("expected non-empty coast and sea meshes")
	}
	t.Logf("Coast built: %d coast verts, %d coast tris, total route %.2f km",
		len(coast.mesh.Positions), len(coast.mesh.Indices)/3, routeTotalDistance()/1000.0)
}

func TestVehicle3DAutopilotAndStops(t *testing.T) {
	coast := buildCoast()
	ds, err := newDriveSession(coast)
	if err != nil {
		t.Fatalf("newDriveSession failed: %v", err)
	}
	startS := ds.station
	ds.autopilot = true
	for range 300 {
		ds.step(ds.autopilotInput())
	}
	pos := ds.car.Body.Pos
	if math.IsNaN(float64(pos.X)) || math.IsNaN(float64(pos.Y)) || math.IsNaN(float64(pos.Z)) {
		t.Fatalf("car pose became NaN: %+v", pos)
	}
	if ds.station <= startS+15 {
		t.Fatalf("expected R32 to advance down road, startS=%.1f now=%.1f speed=%.1f km/h",
			startS, ds.station, ds.speedKMH())
	}
	t.Logf("After 5s autopilot: station=%.1fm, speed=%.1f km/h, gear=%s, pos=(%.1f, %.1f, %.1f)",
		ds.station, ds.speedKMH(), ds.gearLabel(), pos.X, pos.Y, pos.Z)

	for _, st := range quickJumpStops {
		ds.jumpTo(st.Station)
		for range 30 {
			ds.step(ds.autopilotInput())
		}
		if math.IsNaN(float64(ds.car.Body.Pos.Y)) {
			t.Fatalf("stop %s produced NaN", st.Name)
		}
	}
}

func TestReplayDirectorAndEngineAudio(t *testing.T) {
	coast := buildCoast()
	ds, err := newDriveSession(coast)
	if err != nil {
		t.Fatalf("newDriveSession failed: %v", err)
	}
	ds.autopilot = true
	for range 600 {
		ds.step(ds.autopilotInput())
	}
	tape := ds.reviewReplay()
	if tape == nil || tape.Duration < 9.0 {
		t.Fatalf("expected >=9s replay tape, got %+v", tape)
	}
	if len(tape.Shots) == 0 {
		t.Fatal("expected non-empty director cut list")
	}
	mid := tape.sample(tape.Duration * 0.5)
	if mid.RPM <= 0 || math.IsNaN(mid.Speed) {
		t.Fatalf("invalid interpolated replay frame: %+v", mid)
	}
	t.Logf("Replay tape: %.1fs, %d frames, %d director shots, mid speed=%.1f km/h rpm=%.0f",
		tape.Duration, len(tape.Frames), len(tape.Shots), mid.Speed*3.6, mid.RPM)

	loop := bakeCombustionLoop(engineSampleRate)
	if len(loop) == 0 {
		t.Fatal("expected non-empty 6-cylinder combustion buffer")
	}
	var peak float32
	for _, s := range loop {
		if a := float32(math.Abs(float64(s))); a > peak {
			peak = a
		}
	}
	if peak < 0.05 {
		t.Fatalf("combustion loop too quiet: peak=%f", peak)
	}
	t.Logf("Engine audio loop: %d samples, peak=%.3f", len(loop), peak)
}
