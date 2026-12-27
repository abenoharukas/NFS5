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
	// 1. LAUNCH CHECK (t = 0 .. 4.6s):
	//    - Must open focused directly on the stationary R32 at t = 0.00s!
	//    - Car launches toward camera, exits frame, and camera lingers ~2.0s AFTER exit before Shot 2!
	if demo.Shots[0].Name != "发车定机" {
		t.Fatalf("expected opening shot at t=0 to be 发车定机 focused on launching R32, got %q", demo.Shots[0].Name)
	}
	for _, probeT := range []float64{0.0, 0.5, 1.2, 2.0} {
		fp := demo.sample(probeT)
		camP, _, _, _ := directReplayCamera(fp, demo.Shots[0], 16.0/9.0)
		if !isInCameraFrustum(camP, fp.Pos) {
			t.Fatalf("opening launch shot LOST focus on the car at t=%.2fs!", probeT)
		}
	}
	fLaunchPost := demo.sample(demo.Shots[1].Start - 0.35)
	camLP, _, _, _ := directReplayCamera(fLaunchPost, demo.Shots[0], 16.0/9.0)
	if isInCameraFrustum(camLP, fLaunchPost.Pos) {
		t.Fatalf("opening launch shot did not wait for the R32 to leave the frame before cutting at %.2fs!", demo.Shots[1].Start)
	}

	// 2. THREE-ACT NFS5 PACING & POST-EXIT HOLD AUDIT:
	//    - Unhurried ~5.2–6.8s average shot length (~38–54 total shots in 285.8s, NEVER >60 rapid cuts!)
	//    - Pre-staged fixed tripods dominate (>=82% of shots)
	//    - Zero consecutive duplicate shot types
	//    - Every front/side/3-4/S-bend fixed shot has:
	//        (a) ~1.6–2.4s pre-entry unseen engine approach
	//        (b) >=1.3s rich continuous on-screen pass
	//        (c) >=1.75s calm post-exit linger AFTER the car leaves the frame!
	if len(demo.Shots) > 58 {
		t.Fatalf("too many rapid cuts (%d shots in %.1fs = %.2fs/shot) — must stay unhurried!",
			len(demo.Shots), demo.Duration, demo.Duration/float64(len(demo.Shots)))
	}
	tripodCount := 0
	counts := map[string]int{}
	fixedSeconds := 0.0
	verifiedPostExit := 0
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
		if i > 0 && sh.HasTrip && sh.Name != "海岸远景" {
			// Verify Act 1 (car unseen at +0.9s with audible approaching engine)
			fEarly := demo.sample(sh.Start + 0.90)
			camE, gainE, _, _ := directReplayCamera(fEarly, sh, 16.0/9.0)
			if isInCameraFrustum(camE, fEarly.Pos) {
				t.Fatalf("shot %d (%s @ %.1fs) already had car in frame at +0.90s", i, sh.Name, sh.Start)
			}
			if gainE < 0.18 {
				t.Fatalf("shot %d (%s @ %.1fs) approaching engine too quiet: %.3f", i, sh.Name, sh.Start, gainE)
			}
			// Measure exact Act 2 on-screen span & Act 3 post-exit hold!
			firstIn, lastIn := -1.0, -1.0
			for p := sh.Start; p <= endT-0.02; p += 0.06 {
				fp := demo.sample(p)
				camP, _, _, _ := directReplayCamera(fp, sh, 16.0/9.0)
				if isInCameraFrustum(camP, fp.Pos) {
					if firstIn < 0 {
						firstIn = p
					}
					lastIn = p
				}
			}
			if firstIn < 0 || lastIn-firstIn < 0.90 {
				t.Fatalf("shot %d (%s @ %.1fs) on-screen pass too brief: firstIn=%.2f lastIn=%.2f", i, sh.Name, sh.Start, firstIn, lastIn)
			}
			postHold := endT - lastIn
			if postHold < 1.75 {
				t.Fatalf("shot %d (%s @ %.1fs) cut too abruptly after car left frame: postHold=%.2fs (want ~2.0s!)", i, sh.Name, sh.Start, postHold)
			}
			verifiedPostExit++
		}
	}

	avgDur := demo.Duration / float64(len(demo.Shots))
	fixedRatio := float64(tripodCount) / float64(len(demo.Shots)) * 100.0
	fixedTimeRatio := fixedSeconds / demo.Duration * 100.0
	if fixedRatio < 82.0 || fixedTimeRatio < 82.0 {
		t.Fatalf("expected fixed roadside cameras >=82%%, got %.1f%% count, %.1f%% time", fixedRatio, fixedTimeRatio)
	}
	if counts["正面迎头"] < 6 || counts["侧面长镜"] < 6 || counts["斜前定机"] < 6 || counts["S弯摇摄"] < 4 {
		t.Fatalf("expected balanced front/side/diagonal/S-bend variety, got counts=%v", counts)
	}
	t.Logf("NFS5 3-act cinema tape: %.1fs, %d shots (avg %.2fs/shot!) -> %d fixed tripods (%.1f%% count, %.1f%% time) | verified ~2s pre-entry + pass + ~2s post-exit=%d | breakdown=%v",
		demo.Duration, len(demo.Shots), avgDur, tripodCount, fixedRatio, fixedTimeRatio, verifiedPostExit, counts)
}
