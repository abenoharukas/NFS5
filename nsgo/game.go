package main

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameloop"
	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo-game/pkg/vehicle3d"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

type gameMode int

const (
	modeRace gameMode = iota
	modeCinema
	modeTour
)

type nfs5Game struct {
	cx       *core.Scope
	session  *driveSession
	renderer *renderer
	audio    *engineAudio
	actions  *input.Actions
	controls vehicle3d.Controls
	loop     *gameloop.Loop

	mode      gameMode
	cam       scene3d.Camera
	prevCam   scene3d.Camera
	inside    bool
	alpha     float32
	clockTime float32
	raceState string // "ready", "running", "paused", "finished"

	// Cinema mode state (used by BOTH B 自动观赛 and P 精彩回放 — exact race.js parity!)
	film         *replayTape
	filmTitle    string
	filmTime     float64
	filmPlaying  bool
	filmDragging bool
	filmView     int
	demoCached   *replayTape

	// Scenic 7:30 coastal tour state (exact main.js ?tour parity!)
	tourTime    float64
	tourPlaying bool
	tourRoad    bool

	// Reactive UI signals
	modeSig      *core.Signal[gameMode]
	hasReview    *core.Signal[bool]
	muteLabel    *core.Signal[string]
	camLabel     *core.Signal[string]
	pauseBtnLbl  *core.Signal[string]
	timerText    *core.Signal[string]
	districtText *core.Signal[string]
	distText     *core.Signal[string]
	gearText     *core.Signal[string]
	speedText    *core.Signal[string]
	rpmPct       *core.Signal[float32]
	rpmRed       *core.Signal[bool]
	progressPct  *core.Signal[float32]
	statusText   *core.Signal[string]

	filmTitleSig *core.Signal[string]
	shotText     *core.Signal[string]
	filmLocText  *core.Signal[string]
	filmDirLbl   *core.Signal[string]
	filmTimeLb   *core.Signal[string]
	filmDurLb    *core.Signal[string]
	filmPct      *core.Signal[float32]
	transportLbl *core.Signal[string]

	tourPlaceLb  *core.Signal[string]
	tourTimerLb  *core.Signal[string]
	tourViewLbl  *core.Signal[string]
	tourPlayLbl  *core.Signal[string]
	tourMeterLb  *core.Signal[string]
	tourPct      *core.Signal[float32]

	errText   *core.Signal[string]
	frameTick *core.Signal[uint64]
}

func Root(cx *core.Scope) core.Node { return rootWithHook(cx, nil) }

func rootWithHook(cx *core.Scope, started func(*nfs5Game)) core.Node {
	coast := buildCoast()
	carModel, err := loadR32Model()
	g := &nfs5Game{
		cx:           cx,
		actions:      input.NewActions(),
		controls:     vehicle3d.DefaultControls(),
		audio:        newEngineAudio(cx),
		raceState:    "ready",
		tourRoad:     true,
		modeSig:      core.NewSignal(cx, modeRace),
		hasReview:    core.NewSignal(cx, false),
		muteLabel:    core.NewSignal(cx, "M　静音"),
		camLabel:     core.NewSignal(cx, "V　车内"),
		pauseBtnLbl:  core.NewSignal(cx, "开始"),
		timerText:    core.NewSignal(cx, "0:00.00"),
		districtText: core.NewSignal(cx, "松林小径"),
		distText:     core.NewSignal(cx, "0.00 / 8.98 km"),
		gearText:     core.NewSignal(cx, "D1"),
		speedText:    core.NewSignal(cx, "0"),
		rpmPct:       core.NewSignal(cx, float32(0.11)),
		rpmRed:       core.NewSignal(cx, false),
		progressPct:  core.NewSignal(cx, float32(0)),
		statusText:   core.NewSignal(cx, "按 W 或 ↑ 起步"),
		filmTitleSig: core.NewSignal(cx, "自动驾驶"),
		shotText:     core.NewSignal(cx, "自动"),
		filmLocText:  core.NewSignal(cx, "松林小径　0 km/h"),
		filmDirLbl:   core.NewSignal(cx, "V　自动"),
		filmTimeLb:   core.NewSignal(cx, "0:00.00"),
		filmDurLb:    core.NewSignal(cx, "0:00.00"),
		filmPct:      core.NewSignal(cx, float32(0)),
		transportLbl: core.NewSignal(cx, "暂停"),
		tourPlaceLb:  core.NewSignal(cx, "01　/　松林小径"),
		tourTimerLb:  core.NewSignal(cx, "0:00 / 7:30"),
		tourViewLbl:  core.NewSignal(cx, "切换到全景"),
		tourPlayLbl:  core.NewSignal(cx, "▶"),
		tourMeterLb:  core.NewSignal(cx, "0.00 km"),
		tourPct:      core.NewSignal(cx, float32(0)),
		errText:      core.NewSignal(cx, ""),
		frameTick:    core.NewSignal(cx, uint64(0)),
	}
	if err != nil {
		g.errText.Set(err.Error())
		return g.errorView()
	}
	ds, err := newDriveSession(coast)
	if err != nil {
		g.errText.Set(err.Error())
		return g.errorView()
	}
	g.session = ds
	g.renderer = newRenderer(coast, carModel)

	Project.BindInput(g.actions)
	g.actions.WatchKeys(cx)
	g.actions.WatchGamepads(cx)

	g.snapCamera()
	g.loop = &gameloop.Loop{
		Rate:      stepRate,
		Immersive: true,
		Update:    func(_ time.Duration) { g.tick() },
		Draw: func(alpha float64) {
			g.alpha = float32(alpha)
			g.frameTick.Update(func(n uint64) uint64 { return n + 1 })
		},
	}
	g.loop.Run(cx)
	if started != nil {
		started(g)
	}

	return core.View{
		Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Background: core.RGB(skyHex)},
		Children: []core.Node{
			gpu.View(cx, gpu.ViewProps{
				TestID:           "nfs5-view",
				Label:            "NFS5 Côte d'Azur",
				DepthFormat:      gpu.FormatDepth24Plus,
				RetainResources:  true,
				Style:            core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)},
				OnReady:          func(dev *gpu.Device) { g.setupGPU(dev) },
				OnDeviceRestored: func(dev *gpu.Device) { g.setupGPU(dev) },
				OnFrame:          g.onFrame,
				Children: []core.Node{
					core.Show{When: func() bool { return g.modeSig.Get() == modeRace }, Then: func(*core.Scope) core.Node { return g.raceHUD() }},
					core.Show{When: func() bool { return g.modeSig.Get() == modeCinema }, Then: func(*core.Scope) core.Node { return g.cinemaHUD() }},
					core.Show{When: func() bool { return g.modeSig.Get() == modeTour }, Then: func(*core.Scope) core.Node { return g.tourHUD() }},
				},
			}),
		},
	}
}

func (g *nfs5Game) setupGPU(dev *gpu.Device) {
	if err := g.renderer.setup(g.cx, dev); err != nil {
		fmt.Printf("nfs5 GPU setup error: %v\n", err)
		g.errText.Set(fmt.Sprintf("GPU init error: %v", err))
		g.statusText.Set(fmt.Sprintf("GPU error: %v", err))
	}
}

func (g *nfs5Game) setRaceState(next string) {
	g.raceState = next
	switch next {
	case "ready":
		g.statusText.Set("按 W 或 ↑ 起步")
		g.pauseBtnLbl.Set("开始")
	case "running":
		g.statusText.Set("")
		g.pauseBtnLbl.Set("暂停")
	case "paused":
		g.statusText.Set("已暂停 · 空格继续")
		g.pauseBtnLbl.Set("开始")
	case "finished":
		t := g.session.finishT
		if t == 0 {
			t = float64(g.session.steps) / stepRate
		}
		g.statusText.Set("完赛　" + formatTimeMS(t) + " · P 精彩回放 · R 重来")
		g.pauseBtnLbl.Set("开始")
	}
}

func (g *nfs5Game) startDriving() {
	if g.raceState == "finished" {
		g.session.restart()
		g.hasReview.Set(false)
		g.snapCamera()
	}
	g.setRaceState("running")
}

func (g *nfs5Game) toggleMute() {
	m := !g.audio.isMuted()
	g.audio.setMuted(m)
	if m {
		g.muteLabel.Set("M　开声音")
	} else {
		g.muteLabel.Set("M　静音")
	}
}

// screenFilm mirrors race.js screenFilm(run, title): used for BOTH B 自动观赛 and P 精彩回放!
func (g *nfs5Game) screenFilm(run *replayTape, title string) {
	if run == nil || run.Duration < 0.05 {
		return
	}
	if g.raceState == "running" {
		g.setRaceState("paused")
	}
	g.film = run
	g.filmTitle = title
	g.filmTime = 0
	g.filmView = 0
	g.filmPlaying = true
	g.filmTitleSig.Set(title)
	g.filmDurLb.Set(formatTimeMS(run.Duration))
	g.filmDirLbl.Set("V　" + replayViewModes[0])
	g.transportLbl.Set("暂停")
	g.mode = modeCinema
	g.modeSig.Set(modeCinema)
}

func (g *nfs5Game) openAutoDemo() {
	if g.demoCached == nil {
		g.demoCached = runDemonstration()
	}
	g.screenFilm(g.demoCached, "自动驾驶")
}

func (g *nfs5Game) openReplay() {
	if g.session.steps == 0 {
		return
	}
	g.screenFilm(g.session.reviewReplay(), "精彩回放")
}

func (g *nfs5Game) leaveCinema() {
	g.film = nil
	g.mode = modeRace
	g.modeSig.Set(modeRace)
	g.snapCamera()
}

func (g *nfs5Game) openTour() {
	if g.raceState == "running" {
		g.setRaceState("paused")
	}
	g.mode = modeTour
	g.modeSig.Set(modeTour)
	g.tourPlaying = true
	g.tourPlayLbl.Set("Ⅱ")
	g.audio.update(900, 0, 0, false, false, false, 0)
}

func (g *nfs5Game) leaveTour() {
	g.tourPlaying = false
	g.mode = modeRace
	g.modeSig.Set(modeRace)
	g.snapCamera()
}

func (g *nfs5Game) tick() {
	g.clockTime += float32(stepDur.Seconds())
	g.actions.Step()
	if g.actions.JustPressed("mute") {
		g.toggleMute()
	}
	switch g.mode {
	case modeCinema:
		g.tickCinema()
	case modeTour:
		g.tickTour()
	default:
		g.tickRace()
	}
}

func (g *nfs5Game) tickRace() {
	if g.actions.JustPressed("autopilot") {
		g.openAutoDemo()
		return
	}
	if g.actions.JustPressed("replay") {
		g.openReplay()
		return
	}
	if g.actions.JustPressed("tour") {
		g.openTour()
		return
	}
	if g.actions.JustPressed("camera") {
		g.toggleInside()
	}
	if g.actions.JustPressed("respawn") {
		g.session.restart()
		g.hasReview.Set(false)
		g.setRaceState("ready")
		g.snapCamera()
	}
	if g.actions.JustPressed("handbrake") || g.actions.JustPressed("pause") {
		if g.raceState == "running" {
			g.setRaceState("paused")
		} else {
			g.startDriving()
		}
	}

	in := g.controls.Read(g.actions)
	if g.raceState == "ready" && in.Throttle > 0.05 {
		g.startDriving()
	}

	g.prevCam = g.cam
	if g.raceState == "running" {
		g.session.step(in)
		if g.session.steps > 0 && !g.hasReview.GetUntracked() {
			g.hasReview.Set(true)
		}
		if g.session.finished {
			g.setRaceState("finished")
		}
	} else {
		// Allow pressing S / Space while stationary to visibly test the 4 round GT-R brake lights!
		g.session.braking = in.Brake > 0.03 || in.Handbrake
	}
	g.updateCamera()
	g.syncRaceHUD()
	g.audio.update(g.session.rpm, g.session.load, float64(g.session.speedMS()), g.session.contact, g.inside, g.raceState == "running", 1.0)
}

func (g *nfs5Game) tickCinema() {
	if g.actions.JustPressed("pause") || g.actions.JustPressed("replay") {
		g.leaveCinema()
		return
	}
	if g.actions.JustPressed("handbrake") {
		g.toggleFilmPlay()
	}
	if g.actions.JustPressed("camera") {
		g.cycleFilmView()
	}
	if g.actions.JustPressed("steerLeft") {
		g.seekFilm(g.filmTime - 5)
	}
	if g.actions.JustPressed("steerRight") {
		g.seekFilm(g.filmTime + 5)
	}
	if g.film != nil && g.filmPlaying && !g.filmDragging {
		g.filmTime = math.Min(g.film.Duration, g.filmTime+stepDur.Seconds())
		if g.filmTime >= g.film.Duration {
			g.filmPlaying = false
			g.transportLbl.Set("重播")
		}
	}
	if g.film != nil {
		fr := g.film.sample(g.filmTime)
		g.filmTimeLb.Set(formatTimeMS(g.filmTime))
		if g.film.Duration > 0 {
			g.filmPct.Set(float32(g.filmTime / g.film.Duration))
		}
		g.filmLocText.Set(fmt.Sprintf("%s　%d km/h", routeDistrict(fr.S), int(math.Round(fr.Speed*3.6))))
	}
}

func (g *nfs5Game) tickTour() {
	if g.actions.JustPressed("pause") {
		g.leaveTour()
		return
	}
	if g.actions.JustPressed("handbrake") {
		g.toggleTourPlay()
	}
	if g.actions.JustPressed("camera") {
		g.toggleTourView()
	}
	if g.actions.JustPressed("steerLeft") {
		g.tourStepStop(-1)
	}
	if g.actions.JustPressed("steerRight") {
		g.tourStepStop(1)
	}
	if g.tourPlaying {
		g.tourTime += stepDur.Seconds()
		if g.tourTime >= routeDuration {
			g.tourTime = routeDuration
			g.tourPlaying = false
			g.tourPlayLbl.Set("▶")
		}
	}
	s := routeStation(g.tourTime)
	idx := 0
	for i, st := range routeStops {
		if s >= st.Station {
			idx = i
		}
	}
	g.tourPlaceLb.Set(fmt.Sprintf("%02d　/　%s", idx+1, routeStops[idx].Name))
	g.tourTimerLb.Set(formatClock(g.tourTime) + " / " + formatClock(routeDuration))
	g.tourMeterLb.Set(fmt.Sprintf("%.2f km", routeDistance(s)/1000.0))
	g.tourPct.Set(float32(g.tourTime / routeDuration))
}

func (g *nfs5Game) onFrame(frame *gpu.Frame) {
	w, h := frame.Size()
	aspect := float32(16.0 / 9.0)
	if w > 0 && h > 0 {
		aspect = float32(w) / float32(h)
	}

	switch g.mode {
	case modeCinema:
		if g.film == nil {
			return
		}
		fr := g.film.sample(g.filmTime)
		shot := g.film.shotAt(g.filmTime)
		if g.filmView > 0 {
			shot = replayShot{Name: replayViewModes[g.filmView]}
		}
		g.shotText.Set(shot.Name)
		cam, gain, doppler, inside := directReplayCamera(fr, shot, aspect)
		fade := 1.0
		if fr.HasStopped {
			fade = math.Min(1.0, math.Max(0, (g.film.Duration-g.filmTime)/0.7))
		}
		g.audio.update(fr.RPM*doppler, fr.Load, fr.Speed, fr.Contact, inside, g.filmPlaying && !g.filmDragging, gain*fade)
		g.renderer.draw(frame, renderCarState{
			pos:       fr.Pos,
			rot:       fr.Rot,
			station:   fr.S,
			wheelRoll: float32(fr.WheelRoll),
			steer:     float32(fr.Steer),
			braking:   fr.Brake,
			inside:    inside,
			showCar:   true,
			clockTime: g.clockTime,
		}, cam)

	case modeTour:
		s := routeStation(g.tourTime)
		var eye, look math3d.Vec3
		if g.tourRoad {
			// Exact main.js:173-176 road camera with glance toward the freighter!
			eye = math3d.Vec3{X: float32(routeX(s) + 1.8), Y: float32(routeY(s) + 1.65), Z: float32(-s)}
			glance := smoothstep(-133, -54, s) - smoothstep(-10, 56, s)
			look = math3d.Vec3{X: float32(routeX(s+15) + 1.8 + glance*4.8), Y: float32(routeY(s+15) + 1.8), Z: float32(-s - 15)}
		} else {
			lift := routeInland(s - 30)
			eye = math3d.Vec3{X: float32(routeX(s-30) + 54), Y: float32(routeY(s-30) + 20 + lift*37), Z: float32(30 - s)}
			look = math3d.Vec3{X: float32(routeX(s+55) + 5), Y: float32(routeY(s+55) + 3), Z: float32(-s - 60)}
		}
		cam := scene3d.NewPerspectiveCamera(eye, math3d.DegToRad(40), aspect, 0.2, 3600)
		cam.LookAt(look, math3d.Vec3Up())
		g.renderer.draw(frame, renderCarState{
			station:   s,
			showCar:   false,
			clockTime: g.clockTime,
		}, *cam)

	default:
		pos, rot := g.session.pose(g.alpha)
		cam := g.prevCam.Lerp(&g.cam, g.alpha)
		g.renderer.draw(frame, renderCarState{
			pos:       pos,
			rot:       rot,
			station:   g.session.station,
			wheelRoll: float32(g.session.wheelRoll),
			steer:     float32(g.session.steerAngle),
			braking:   g.session.braking,
			inside:    g.inside,
			showCar:   true,
			clockTime: g.clockTime,
		}, cam)
	}
}

func (g *nfs5Game) toggleFilmPlay() {
	if g.film == nil {
		return
	}
	if !g.filmPlaying && g.filmTime >= g.film.Duration {
		g.filmTime = 0
	}
	g.filmPlaying = !g.filmPlaying
	if g.filmPlaying {
		g.transportLbl.Set("暂停")
	} else {
		g.transportLbl.Set("播放")
	}
}

func (g *nfs5Game) seekFilm(sec float64) {
	if g.film == nil {
		return
	}
	g.filmTime = clamp64(sec, 0, g.film.Duration)
	if g.filmTime >= g.film.Duration {
		g.filmPlaying = false
		g.transportLbl.Set("重播")
	}
}

func (g *nfs5Game) cycleFilmView() {
	g.filmView = (g.filmView + 1) % len(replayViewModes)
	g.filmDirLbl.Set("V　" + replayViewModes[g.filmView])
}

func (g *nfs5Game) toggleTourPlay() {
	if !g.tourPlaying && g.tourTime >= routeDuration {
		g.tourTime = 0
	}
	g.tourPlaying = !g.tourPlaying
	if g.tourPlaying {
		g.tourPlayLbl.Set("Ⅱ")
	} else {
		g.tourPlayLbl.Set("▶")
	}
}

func (g *nfs5Game) toggleTourView() {
	g.tourRoad = !g.tourRoad
	if g.tourRoad {
		g.tourViewLbl.Set("切换到全景")
	} else {
		g.tourViewLbl.Set("切换到公路")
	}
}

func (g *nfs5Game) tourStepStop(delta int) {
	s := routeStation(g.tourTime)
	idx := 0
	for i, st := range routeStops {
		if s >= st.Station-1 {
			idx = i
		}
	}
	next := (idx + delta + len(routeStops)) % len(routeStops)
	g.tourTime = routeElapsed(routeStops[next].Station)
}

func (g *nfs5Game) toggleInside() {
	g.inside = !g.inside
	if g.inside {
		g.camLabel.Set("V　车尾")
	} else {
		g.camLabel.Set("V　车内")
	}
}

func (g *nfs5Game) jumpStop(idx int) {
	if idx >= 0 && idx < len(quickJumpStops) {
		g.session.jumpTo(quickJumpStops[idx].Station)
		g.hasReview.Set(false)
		g.setRaceState("ready")
		g.snapCamera()
		g.syncRaceHUD()
	}
}

func (g *nfs5Game) computeTargetCamera() scene3d.Camera {
	pos, rot := g.session.pose(1)
	fwd := rot.RotateVec3(math3d.Vec3{Z: -1})
	right := rot.RotateVec3(math3d.Vec3{X: 1})
	fwd.Y, right.Y = 0, 0
	if fwd.LenSq() < 1e-4 {
		fwd = math3d.Vec3{Z: -1}
	}
	fwd = fwd.Norm()
	right = right.Norm()

	var eye, look math3d.Vec3
	fov := float32(43 + float64(g.session.speedMS())*0.09)
	if g.inside {
		// Exact r32.js:167-168 RHD cockpit camera!
		chassis := math3d.TRS(pos.Add(math3d.Vec3{Y: -0.44}), rot, math3d.Vec3One())
		eye = chassis.TransformPoint(math3d.Vec3{X: 0.345, Y: 1.125, Z: 0.08})
		look = chassis.TransformPoint(math3d.Vec3{X: 0.345, Y: 0.25, Z: -10})
		fov = 64
	} else {
		back := float32(7.35 + float64(g.session.speedMS())*0.016)
		eye = pos.Sub(fwd.Scale(back)).Add(math3d.Vec3{Y: 2.25})
		look = pos.Add(fwd.Scale(5.0)).Add(math3d.Vec3{Y: 0.59})
	}
	cam := scene3d.NewPerspectiveCamera(eye, math3d.DegToRad(fov), 16.0/9.0, 0.15, 3600)
	cam.LookAt(look, math3d.Vec3Up())
	return *cam
}

func (g *nfs5Game) snapCamera() {
	g.cam = g.computeTargetCamera()
	g.prevCam = g.cam
}

func (g *nfs5Game) updateCamera() {
	target := g.computeTargetCamera()
	if g.inside {
		g.cam = target
	} else {
		g.cam = g.cam.Lerp(&target, 0.22)
	}
}

func (g *nfs5Game) syncRaceHUD() {
	secs := float64(g.session.steps) / stepRate
	if g.session.finished {
		secs = g.session.finishT
	}
	g.timerText.Set(formatTimeMS(secs))
	g.districtText.Set(routeDistrict(g.session.station))
	km := routeDistance(g.session.station) / 1000.0
	total := routeTotalDistance() / 1000.0
	g.distText.Set(fmt.Sprintf("%.2f / %.2f km", km, total))
	if total > 0 {
		g.progressPct.Set(float32(km / total))
	}
	g.gearText.Set(g.session.gearLabel())
	g.speedText.Set(fmt.Sprintf("%d", int(math.Round(float64(g.session.speedKMH())))))
	g.rpmPct.Set(float32(math.Min(1, g.session.rpm/8000.0)))
	g.rpmRed.Set(g.session.rpm > 6500)
}

func formatTimeMS(secs float64) string {
	m := int(secs) / 60
	s := secs - float64(m*60)
	return fmt.Sprintf("%d:%05.2f", m, s)
}

func formatClock(secs float64) string {
	m := int(secs) / 60
	s := int(secs) % 60
	return fmt.Sprintf("%d:%02d", m, s)
}

// raceHUD faithfully mirrors index.html #race!
func (g *nfs5Game) raceHUD() core.Node {
	return core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Left:           core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Direction:      core.Column,
			JustifyContent: core.JustifySpaceBetween,
			Padding:        core.Symmetric(26, 36),
		},
		Children: []core.Node{
			// Top bar
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
						Children: []core.Node{
							tricoloreFlag(),
							core.Text{Content: "Côte d’Azur", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 24, FontWeight: core.FontWeightBold}},
							core.Text{ContentFunc: g.timerText.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 19, FontWeight: core.FontWeightBold}},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, Gap: 8},
						Children: []core.Node{
							hudPill("B　自动观赛", g.openAutoDemo, 0xffe4ae, 0x182b3a),
							core.Show{
								When: g.hasReview.Get,
								Then: func(*core.Scope) core.Node {
									return hudPill("P　精彩回放", g.openReplay, 0x132737, 0xfff9e9)
								},
							},
							hudPill("自动游览", g.openTour, 0x132737, 0xfff9e9),
							hudSigPill(g.muteLabel, g.toggleMute, 0x132737, 0xfff9e9),
							hudSigPill(g.camLabel, g.toggleInside, 0x132737, 0xfff9e9),
							hudSigPill(g.pauseBtnLbl, func() {
								if g.raceState == "running" {
									g.setRaceState("paused")
								} else {
									g.startDriving()
								}
							}, 0x132737, 0xfff9e9),
						},
					},
				},
			},
			// Center status pill
			core.Show{
				When: func() bool { return g.statusText.Get() != "" },
				Then: func(*core.Scope) core.Node {
					return core.View{
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								Style: core.Style{Background: core.RGBA(0x0e1e2b, 0.80), Padding: core.Symmetric(11, 24), CornerRadius: 32},
								Children: []core.Node{
									core.Text{ContentFunc: g.statusText.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 17, FontWeight: core.FontWeightBold}},
								},
							},
						},
					}
				},
			},
			// Bottom dashboard
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignEnd},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Column, Gap: 8},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignEnd, Gap: 14},
								Children: []core.Node{
									core.Text{ContentFunc: g.districtText.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 21, FontWeight: core.FontWeightBold}},
									core.Text{ContentFunc: g.distText.Get, Style: core.Style{Color: core.RGB(0xfff0d4), FontSize: 14}},
								},
							},
							progressBar(g.progressPct, 320, 0xffbd74),
							core.Text{Content: "W 加速　S 刹车　A / D 转向　·　空格 暂停　R 重来", Style: core.Style{Color: core.RGB(0xfff0d4), FontSize: 12}},
							core.View{
								PointerEvents: core.PointerEventsBoxNone,
								Style:         core.Style{Direction: core.Row, Gap: 6},
								Children: []core.Node{
									hudPill("松林", func() { g.jumpStop(0) }, 0x132737, 0xffe1ac),
									hudPill("拱廊", func() { g.jumpStop(1) }, 0x132737, 0xffe1ac),
									hudPill("货轮", func() { g.jumpStop(2) }, 0x132737, 0xffe1ac),
									hudPill("渔村", func() { g.jumpStop(3) }, 0x132737, 0xffe1ac),
									hudPill("红岩", func() { g.jumpStop(4) }, 0x132737, 0xffe1ac),
								},
							},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{Direction: core.Column, AlignItems: core.AlignEnd, Gap: 6},
						Children: []core.Node{
							core.Text{Content: "SKYLINE　GT-R　/　R32", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 11, FontWeight: core.FontWeightBold}},
							rpmBar(g.rpmPct, g.rpmRed, 196),
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignEnd, Gap: 10},
								Children: []core.Node{
									core.Text{ContentFunc: g.gearText.Get, Style: core.Style{Color: core.RGB(0xffc179), FontSize: 24, FontWeight: core.FontWeightBold}},
									core.Text{ContentFunc: g.speedText.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 64, FontWeight: core.FontWeightBold}},
									core.Text{Content: "KM/H", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 12, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
				},
			},
		},
	}
}

// cinemaHUD faithfully mirrors index.html #cinema (for BOTH B 自动观赛 and P 精彩回放)!
func (g *nfs5Game) cinemaHUD() core.Node {
	return core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Left:           core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Direction:      core.Column,
			JustifyContent: core.JustifySpaceBetween,
			Padding:        core.Symmetric(26, 36),
		},
		Children: []core.Node{
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 16},
						Children: []core.Node{
							core.Text{ContentFunc: g.filmTitleSig.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 16, FontWeight: core.FontWeightBold}},
							core.Text{ContentFunc: g.shotText.Get, Style: core.Style{Color: core.RGB(0xffcf85), FontSize: 15, FontWeight: core.FontWeightBold}},
						},
					},
					hudPill("退出回放　Esc", g.leaveCinema, 0x0d2139, 0xfff9e9),
				},
			},
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Column, Gap: 12},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{ContentFunc: g.filmLocText.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 22, FontWeight: core.FontWeightBold}},
							core.View{
								PointerEvents: core.PointerEventsBoxNone,
								Style:         core.Style{Direction: core.Row, Gap: 8},
								Children: []core.Node{
									hudSigPill(g.muteLabel, g.toggleMute, 0x0d2139, 0xfff9e9),
									hudSigPill(g.filmDirLbl, g.cycleFilmView, 0x0d2139, 0xfff9e9),
									hudPill("↶ 5 秒", func() { g.seekFilm(g.filmTime - 5) }, 0x0d2139, 0xfff9e9),
									hudSigPill(g.transportLbl, g.toggleFilmPlay, 0xffe4ae, 0x182b3a),
									hudPill("5 秒 ↷", func() { g.seekFilm(g.filmTime + 5) }, 0x0d2139, 0xfff9e9),
								},
							},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
						Children: []core.Node{
							core.Text{ContentFunc: g.filmTimeLb.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 13}},
							timelineSlider("回放时间", g.filmPct, func(frac float64, dragging bool) {
								if g.film == nil {
									return
								}
								g.filmDragging = dragging
								g.filmTime = clamp64(frac*g.film.Duration, 0, g.film.Duration)
								g.filmPct.Set(float32(frac))
								g.filmTimeLb.Set(formatTimeMS(g.filmTime))
								fr := g.film.sample(g.filmTime)
								g.filmLocText.Set(fmt.Sprintf("%s　%d km/h", routeDistrict(fr.S), int(math.Round(fr.Speed*3.6))))
								if !dragging && g.filmTime >= g.film.Duration {
									g.filmPlaying = false
									g.transportLbl.Set("重播")
								}
							}),
							core.Text{ContentFunc: g.filmDurLb.Get, Style: core.Style{Color: core.RGB(0xfff0d4), FontSize: 13}},
						},
					},
				},
			},
		},
	}
}

// tourHUD faithfully mirrors index.html #tour!
func (g *nfs5Game) tourHUD() core.Node {
	return core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Left:           core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Direction:      core.Column,
			JustifyContent: core.JustifySpaceBetween,
			Padding:        core.Symmetric(30, 44),
		},
		Children: []core.Node{
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
						Children: []core.Node{
							tricoloreFlag(),
							core.Text{Content: "FRANCE  /  06", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 13, FontWeight: core.FontWeightBold}},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
						Children: []core.Node{
							core.Text{ContentFunc: g.tourTimerLb.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 14}},
							hudPill("返回计时赛", g.leaveTour, 0x132737, 0xfff9e9),
						},
					},
				},
			},
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Column, Gap: 14},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignEnd},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Column, Gap: 4},
								Children: []core.Node{
									core.Text{ContentFunc: g.tourPlaceLb.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 13, FontWeight: core.FontWeightBold}},
									core.Text{Content: "Côte d’Azur", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 56, FontWeight: core.FontWeightBold}},
									core.Text{Content: "蔚蓝海岸　/　法国南部", Style: core.Style{Color: core.RGB(0xfff0d4), FontSize: 14}},
								},
							},
							core.View{
								PointerEvents: core.PointerEventsBoxNone,
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9},
								Children: []core.Node{
									hudSigPill(g.tourViewLbl, g.toggleTourView, 0x132737, 0xfff9e9),
									hudPill("❮", func() { g.tourStepStop(-1) }, 0x132737, 0xfff9e9),
									hudSigPill(g.tourPlayLbl, g.toggleTourPlay, 0xfff7e4, 0x163041),
									hudPill("❯", func() { g.tourStepStop(1) }, 0x132737, 0xfff9e9),
								},
							},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
						Children: []core.Node{
							core.Text{ContentFunc: g.tourMeterLb.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 12}},
							timelineSlider("路线位置", g.tourPct, func(frac float64, _ bool) {
								g.tourTime = clamp64(frac*routeDuration, 0, routeDuration)
								g.tourPct.Set(float32(frac))
							}),
							core.Text{Content: "8.98 km", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 12}},
						},
					},
				},
			},
		},
	}
}

func tricoloreFlag() core.Node {
	return core.View{
		Style: core.Style{Direction: core.Row},
		Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(9), Height: core.Pt(15), Background: core.RGB(0x205292)}},
			core.View{Style: core.Style{Width: core.Pt(9), Height: core.Pt(15), Background: core.RGB(0xfffff0)}},
			core.View{Style: core.Style{Width: core.Pt(9), Height: core.Pt(15), Background: core.RGB(0xef634a)}},
		},
	}
}

func progressBar(pct *core.Signal[float32], width float32, colorHex uint32) core.Node {
	return core.View{
		PointerEvents: core.PointerEventsNone,
		Style:         core.Style{Width: core.Pt(core.Points(width)), Height: core.Pt(4), Background: core.RGBA(0xffffff, 0.34), CornerRadius: 2},
		Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(core.Points(width * pct.Get())), Height: core.Pt(4), Background: core.RGB(colorHex), CornerRadius: 2}},
		},
	}
}

func rpmBar(pct *core.Signal[float32], red *core.Signal[bool], width float32) core.Node {
	col := uint32(0xffbc66)
	if red.Get() {
		col = 0xff6044
	}
	return progressBar(pct, width, col)
}

// timelineSlider uses NSGo's native base.Slider with a visible 16x16 ivory round thumb handle,
// warm gold range fill, full-width flex stretching, and continuous click/drag scrubbing!
func timelineSlider(label string, pct *core.Signal[float32], onScrub func(frac float64, dragging bool)) core.Node {
	return base.Slider{
		Label: label,
		Min:   func() float64 { return 0 },
		Max:   func() float64 { return 1 },
		Step:  func() float64 { return 0 },
		Value: func() base.SliderValue { return base.SingleValue(float64(pct.Get())) },
		OnChange: func(v base.SliderValue) {
			onScrub(clamp64(v.End, 0, 1), true)
		},
		OnChangeEnd: func(v base.SliderValue) {
			onScrub(clamp64(v.End, 0, 1), false)
		},
		Style: core.Style{
			FlexGrow:   1,
			FlexShrink: core.Shrink(1),
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Height:     core.Pt(36),
		},
		TrackStyle: core.Style{
			FlexGrow:   1,
			FlexShrink: core.Shrink(1),
			Height:     core.Pt(36),
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
		},
		IndicatorStyle: core.Style{
			FlexGrow:     1,
			FlexShrink:   core.Shrink(1),
			Height:       core.Pt(4),
			Background:   core.RGBA(0xffffff, 0.50),
			CornerRadius: 2,
		},
		RangeStyle: core.Style{
			Background:   core.RGB(0xffcf85),
			CornerRadius: 2,
		},
		ThumbStyle: core.Style{
			Width:        core.Pt(16),
			Height:       core.Pt(16),
			CornerRadius: 8,
			Background:   core.RGB(0xfffff0),
		},
	}
}

func hudPill(label string, onPress func(), bgHex, fgHex uint32) core.Node {
	return base.Button{
		Label:   label,
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Background:   core.RGBA(bgHex, 0.78),
			Padding:      core.Symmetric(8, 15),
			CornerRadius: 20,
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{Color: core.RGB(fgHex), FontSize: 13, FontWeight: core.FontWeightBold}},
		},
	}
}

func hudSigPill(label *core.Signal[string], onPress func(), bgHex, fgHex uint32) core.Node {
	return base.Button{
		Label:   label.GetUntracked(),
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Background:   core.RGBA(bgHex, 0.78),
			Padding:      core.Symmetric(8, 15),
			CornerRadius: 20,
		},
		Children: []core.Node{
			core.Text{ContentFunc: label.Get, Style: core.Style{Color: core.RGB(fgHex), FontSize: 13, FontWeight: core.FontWeightBold}},
		},
	}
}

func (g *nfs5Game) errorView() core.Node {
	return core.View{
		Style: core.Style{
			FlexGrow:       1,
			JustifyContent: core.JustifyCenter,
			AlignItems:     core.AlignCenter,
			Background:     core.RGB(0x132737),
			Padding:        core.All(24),
		},
		Children: []core.Node{
			core.Text{ContentFunc: g.errText.Get, Style: core.Style{Color: core.RGB(0xffcf85), FontSize: 15}},
		},
	}
}
