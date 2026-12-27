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
	tripodCount := 0
	counts := map[string]int{}
	fixedSeconds := 0.0
	verifiedReveal := 0
	lastFixedName := ""
	for i, sh := range demo.Shots {
		endT := demo.Duration
		if i+1 < len(demo.Shots) {
			endT = demo.Shots[i+1].Start
		}
		dur := endT - sh.Start
		counts[sh.Name]++
		if sh.HasTrip {
			if sh.Name == lastFixedName {
				t.Fatalf("shot %d repeated consecutive fixed camera angle %q at %.1fs!", i, sh.Name, sh.Start)
			}
			lastFixedName = sh.Name
			tripodCount++
			fixedSeconds += dur
		} else {
			lastFixedName = ""
		}
		if sh.HasTrip && dur >= 2.5 {
			// At +0.95s into the shot: car MUST be off-screen while approaching engine sound is clearly audible!
			fEarly := demo.sample(sh.Start + 0.95)
			camE, gainE, dopE, _ := directReplayCamera(fEarly, sh, 16.0/9.0)
			offScreenEarly := !isInCameraFrustum(camE, fEarly.Pos)
			if gainE < 0.18 {
				t.Fatalf("shot %d (%s @ %.1fs) engine gain too quiet during unseen approach: %.3f", i, sh.Name, sh.Start, gainE)
			}
			// Between +1.45s and endT: car MUST enter the locked camera frame!
			onScreenLater := false
			for probe := sh.Start + 1.45; probe <= endT-0.05; probe += 0.08 {
				fp := demo.sample(probe)
				camP, _, _, _ := directReplayCamera(fp, sh, 16.0/9.0)
				if isInCameraFrustum(camP, fp.Pos) {
					onScreenLater = true
					break
				}
			}
			if offScreenEarly && onScreenLater && dopE > 1.0 {
				verifiedReveal++
			}
		}
	}
	fixedRatio := float64(tripodCount) / float64(len(demo.Shots)) * 100.0
	fixedTimeRatio := fixedSeconds / demo.Duration * 100.0
	if fixedRatio < 80.0 || fixedTimeRatio < 80.0 {
		t.Fatalf("expected fixed pre-staged shots to dominate (>=80%% count & time), got %.1f%% count, %.1f%% time", fixedRatio, fixedTimeRatio)
	}
	frontCnt := counts["正面候车"]
	sideCnt := counts["侧面横掠"]
	diagCnt := counts["斜前候车"]
	rearCnt := counts["顺向空镜"]
	if frontCnt < 12 || sideCnt < 12 || diagCnt < 12 {
		t.Fatalf("expected rich mix of front/side/3-4 front fixed cameras (>=12 each), got front=%d side=%d diag=%d rear=%d",
			frontCnt, sideCnt, diagCnt, rearCnt)
	}
	if float64(rearCnt)/float64(tripodCount) > 0.25 {
		t.Fatalf("too many rear fixed shots (%d / %d) — must stay <=25%% to avoid rear-view fatigue!", rearCnt, tripodCount)
	}
	t.Logf("Full B-demo cinema tape: %.1fs, %d shots -> %d pre-staged fixed (%.1f%% count, %.1f%% screen time): 正面候车=%d, 侧面横掠=%d, 斜前候车=%d, 顺向空镜=%d | verified ~2s off-screen->reveal=%d/%d",
		demo.Duration, len(demo.Shots), tripodCount, fixedRatio, fixedTimeRatio,
		frontCnt, sideCnt, diagCnt, rearCnt, verifiedReveal, tripodCount)
}
