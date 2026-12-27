package main

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
)

func isInCameraFrustum(cam scene3d.Camera, p math3d.Vec3) bool {
	vp := cam.ProjMatrix().Mul(cam.ViewMatrix())
	c := vp.MulVec4(math3d.Vec4{X: p.X, Y: p.Y + 0.5, Z: p.Z, W: 1})
	if c.W <= 0.1 {
		return false
	}
	nx := math.Abs(float64(c.X / c.W))
	ny := math.Abs(float64(c.Y / c.W))
	return nx <= 1.0 && ny <= 1.0
}

func TestLoadR32AndCoast(t *testing.T) {
	carModel, err := loadR32Model()
	if err != nil {
		t.Fatalf("loadR32Model failed: %v", err)
	}
	if len(carModel.parts) == 0 {
		t.Fatal("expected R32 GLB primitives, got 0")
	}
	if carModel.plateImg == nil {
		t.Fatal("expected decoded R32 Japanese license plate image")
	}
	totalTris, brakeParts := 0, 0
	for _, p := range carModel.parts {
		totalTris += len(p.mesh.Indices) / 3
		if p.isBrake {
			brakeParts++
			if p.isGlass {
				t.Fatalf("brake light part must NOT be marked as cabin glass!")
			}
		}
	}
	if brakeParts == 0 {
		t.Fatal("expected brake light sub-meshes on R32")
	}
	t.Logf("R32 GLB loaded: %d parts (%d brake lights), %d triangles, plate=%v", len(carModel.parts), brakeParts, totalTris, carModel.plateImg.Bounds())

	coast := buildCoast()
	if len(coast.mesh.Indices) == 0 || len(coast.seaMesh.Indices) == 0 {
		t.Fatal("expected non-empty coast and sea meshes")
	}
	treeCount := 0
	for _, insts := range coast.veg.crownInsts {
		treeCount += len(insts)
	}
	t.Logf("Coast built: %d terrain tris, %d instanced trees/shrubs, %d grass + %d flower tufts, route %.2f km",
		len(coast.mesh.Indices)/3, treeCount, len(coast.meadow.grassInsts), len(coast.meadow.flowerInsts), routeTotalDistance()/1000.0)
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

	demo := runDemonstration()
	if demo == nil || demo.Duration < 200 {
		t.Fatalf("expected full ~4:46 demonstration tape, got dur=%.1fs", demo.Duration)
	}
	// 1. LAUNCH CHECK (t = 0 .. 5.5s): Car MUST be focused right inside the camera frame from t = 0.00s!
	if demo.Shots[0].Name != "发车特写" {
		t.Fatalf("expected opening shot at t=0 to be 发车特写 focused on launching R32, got %q", demo.Shots[0].Name)
	}
	for _, probeT := range []float64{0.0, 0.4, 1.0, 1.8, 2.5, 3.8, 5.2} {
		fp := demo.sample(probeT)
		sh := demo.shotAt(probeT)
		camP, _, _, inside := directReplayCamera(fp, sh, 16.0/9.0)
		if !inside && !isInCameraFrustum(camP, fp.Pos) {
			t.Fatalf("launch sequence at t=%.2fs (shot %q) LOST focus on the car!", probeT, sh.Name)
		}
	}

	// 2. FULL-FILM CINEMATOGRAPHY AUDIT:
	// - Fixed roadside tripods dominate (>=75% of shots)
	// - Zero consecutive duplicate shot types
	// - S弯候车 deployed specifically at major S-bends (8..20 times across 8.98 km), verified unseen-approach -> >1.8s carving
	// - Car-focused shots keep the R32 on-screen from frame 1 (>85% total movie car-on-screen time!)
	tripodCount := 0
	counts := map[string]int{}
	fixedSeconds := 0.0
	verifiedSBends := 0
	lastShotName := ""
	for i, sh := range demo.Shots {
		endT := demo.Duration
		if i+1 < len(demo.Shots) {
			endT = demo.Shots[i+1].Start
		}
		dur := endT - sh.Start
		if sh.Name == lastShotName {
			t.Fatalf("shot %d repeated consecutive shot type %q at %.1fs!", i, sh.Name, sh.Start)
		}
		lastShotName = sh.Name
		counts[sh.Name]++
		if sh.HasTrip {
			tripodCount++
			fixedSeconds += dur
		}
		if sh.Name == "S弯候车" {
			if sh.Start < 7.0 {
				t.Fatalf("S弯候车 placed too early during launch at %.1fs", sh.Start)
			}
			fEarly := demo.sample(sh.Start + 0.75)
			camE, gainE, dopE, _ := directReplayCamera(fEarly, sh, 16.0/9.0)
			if isInCameraFrustum(camE, fEarly.Pos) {
				t.Fatalf("S弯候车 @ %.1fs had car already in frame at +0.75s", sh.Start)
			}
			if gainE < 0.20 || dopE <= 1.0 {
				t.Fatalf("S弯候车 @ %.1fs expected audible approaching Doppler engine (gain=%.2f dop=%.3f)", sh.Start, gainE, dopE)
			}
			// After emerging around the S-bend (~1.6s), car must stay cleanly on-screen carving the second apex!
			onScreenSamples := 0
			for p := sh.HoldEnd + 0.20; p <= endT-0.15; p += 0.20 {
				fp := demo.sample(p)
				camP, _, _, _ := directReplayCamera(fp, sh, 16.0/9.0)
				if isInCameraFrustum(camP, fp.Pos) {
					onScreenSamples++
				}
			}
			if onScreenSamples < 6 {
				t.Fatalf("S弯候车 @ %.1fs car did not stay on-screen through the S-bend apex (samples=%d)", sh.Start, onScreenSamples)
			}
			verifiedSBends++
		} else if sh.HasTrip && dur >= 1.5 {
			// Every car-focused fixed shot MUST have the R32 inside the frame right when the cut opens!
			fOpen := demo.sample(sh.Start + 0.05)
			camO, _, _, _ := directReplayCamera(fOpen, sh, 16.0/9.0)
			if !isInCameraFrustum(camO, fOpen.Pos) {
				t.Fatalf("car-focused fixed shot %d (%s @ %.1fs) opened WITHOUT the car in frame!", i, sh.Name, sh.Start)
			}
		}
	}

	onScreenChecks, totalChecks := 0, 0
	for p := 0.0; p <= demo.Duration-0.5; p += 0.25 {
		fp := demo.sample(p)
		sh := demo.shotAt(p)
		camP, _, _, inside := directReplayCamera(fp, sh, 16.0/9.0)
		totalChecks++
		if inside || isInCameraFrustum(camP, fp.Pos) {
			onScreenChecks++
		}
	}
	onScreenPct := float64(onScreenChecks) / float64(totalChecks) * 100.0
	fixedRatio := float64(tripodCount) / float64(len(demo.Shots)) * 100.0
	fixedTimeRatio := fixedSeconds / demo.Duration * 100.0
	if fixedRatio < 75.0 || fixedTimeRatio < 75.0 {
		t.Fatalf("expected fixed roadside cameras >=75%%, got %.1f%% count, %.1f%% time", fixedRatio, fixedTimeRatio)
	}
	if verifiedSBends < 8 || verifiedSBends > 22 {
		t.Fatalf("expected 8..22 curated big S-bend pre-staged shots, got %d", verifiedSBends)
	}
	if onScreenPct < 85.0 {
		t.Fatalf("expected R32 on-screen >=85%% of film duration, got %.1f%%", onScreenPct)
	}
	if counts["长焦迎头"] < 10 || counts["路侧横摇"] < 12 || counts["弯心定机"] < 10 {
		t.Fatalf("expected rich front/side/apex variety, got counts=%v", counts)
	}
	t.Logf("Automotive cinema tape: %.1fs, %d shots -> %d fixed tripods (%.1f%% count, %.1f%% time), car on-screen %.1f%% | breakdown=%v (verified S-bends=%d)",
		demo.Duration, len(demo.Shots), tripodCount, fixedRatio, fixedTimeRatio, onScreenPct, counts, verifiedSBends)
}
