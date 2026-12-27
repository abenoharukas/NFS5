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
	modeReplay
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

	mode    gameMode
	cam     scene3d.Camera
	prevCam scene3d.Camera
	camMode int
	alpha   float32

	// Replay playback state
	tape         *replayTape
	replayTime   float64
	replayPaused bool
	replayView   int

	// Scenic 7:30 coastal tour state
	tourTime     float64
	tourPaused   bool
	tourOverview bool

	// Reactive UI signals
	modeSig      *core.Signal[gameMode]
	paused       *core.Signal[bool]
	muteLabel    *core.Signal[string]
	camLabel     *core.Signal[string]
	autoLabel    *core.Signal[string]
	timerText    *core.Signal[string]
	districtText *core.Signal[string]
	distText     *core.Signal[string]
	gearText     *core.Signal[string]
	speedText    *core.Signal[string]
	rpmPct       *core.Signal[float32]
	progressPct  *core.Signal[float32]
	statusText   *core.Signal[string]
	shotText     *core.Signal[string]
	replayDirLbl *core.Signal[string]
	replayTimeLb *core.Signal[string]
	replayDurLb  *core.Signal[string]
	replayPct    *core.Signal[float32]
	playPauseLbl *core.Signal[string]
	errText      *core.Signal[string]
	frameTick    *core.Signal[uint64]
}

var raceCamNames = []string{"追尾", "广角全景", "车内"}

func Root(cx *core.Scope) core.Node {
	coast := buildCoast()
	carParts, err := loadR32Model()
	g := &nfs5Game{
		cx:           cx,
		actions:      input.NewActions(),
		controls:     vehicle3d.DefaultControls(),
		audio:        newEngineAudio(cx),
		modeSig:      core.NewSignal(cx, modeRace),
		paused:       core.NewSignal(cx, false),
		muteLabel:    core.NewSignal(cx, "M 静音"),
		camLabel:     core.NewSignal(cx, "V "+raceCamNames[0]),
		autoLabel:    core.NewSignal(cx, "B 自动观赛"),
		timerText:    core.NewSignal(cx, "0:00.00"),
		districtText: core.NewSignal(cx, "松林小径"),
		distText:     core.NewSignal(cx, "0.00 / 8.98 km"),
		gearText:     core.NewSignal(cx, "D1"),
		speedText:    core.NewSignal(cx, "0"),
		rpmPct:       core.NewSignal(cx, float32(0.12)),
		progressPct:  core.NewSignal(cx, float32(0)),
		statusText:   core.NewSignal(cx, "按 W / ↑ 起步 · B 自动观赛 · P 精彩回放"),
		shotText:     core.NewSignal(cx, "自动"),
		replayDirLbl: core.NewSignal(cx, "V 自动"),
		replayTimeLb: core.NewSignal(cx, "0:00"),
		replayDurLb:  core.NewSignal(cx, "0:00"),
		replayPct:    core.NewSignal(cx, float32(0)),
		playPauseLbl: core.NewSignal(cx, "暂停"),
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
	g.renderer = newRenderer(coast, carParts)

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
					core.Show{When: func() bool { return g.modeSig.Get() == modeReplay }, Then: func(*core.Scope) core.Node { return g.replayHUD() }},
					core.Show{When: func() bool { return g.modeSig.Get() == modeTour }, Then: func(*core.Scope) core.Node { return g.tourHUD() }},
				},
			}),
		},
	}
}

func (g *nfs5Game) setupGPU(dev *gpu.Device) {
	if err := g.renderer.setup(g.cx, dev); err != nil {
		g.errText.Set(fmt.Sprintf("GPU init error: %v", err))
	}
}

func (g *nfs5Game) toggleMute() {
	m := !g.audio.isMuted()
	g.audio.setMuted(m)
	if m {
		g.muteLabel.Set("M 取消静音")
	} else {
		g.muteLabel.Set("M 静音")
	}
}

func (g *nfs5Game) enterReplay() {
	tape := g.session.reviewReplay()
	if tape == nil || tape.Duration < 0.1 {
		g.statusText.Set("先开几秒再看精彩回放，或按 B 自动观赛")
		return
	}
	g.tape = tape
	g.replayTime = 0
	g.replayPaused = false
	g.replayView = 0
	g.mode = modeReplay
	g.modeSig.Set(modeReplay)
	g.playPauseLbl.Set("暂停")
	g.replayDirLbl.Set("V " + replayViewModes[0])
}

func (g *nfs5Game) exitReplay() {
	g.mode = modeRace
	g.modeSig.Set(modeRace)
	g.snapCamera()
}

func (g *nfs5Game) enterTour() {
	g.mode = modeTour
	g.modeSig.Set(modeTour)
	g.tourPaused = false
	g.playPauseLbl.Set("暂停")
	g.audio.update(950, 0, 0, false, false, false, 0)
}

func (g *nfs5Game) exitTour() {
	g.mode = modeRace
	g.modeSig.Set(modeRace)
	g.snapCamera()
}

func (g *nfs5Game) tick() {
	g.actions.Step()
	if g.actions.JustPressed("mute") {
		g.toggleMute()
	}

	switch g.mode {
	case modeReplay:
		g.tickReplay()
	case modeTour:
		g.tickTour()
	default:
		g.tickRace()
	}
}

func (g *nfs5Game) tickRace() {
	if g.actions.JustPressed("pause") {
		g.paused.Set(!g.paused.GetUntracked())
	}
	if g.actions.JustPressed("camera") {
		g.cycleCamera()
	}
	if g.actions.JustPressed("autopilot") {
		g.toggleAutopilot()
	}
	if g.actions.JustPressed("replay") {
		g.enterReplay()
		return
	}
	if g.actions.JustPressed("tour") {
		g.enterTour()
		return
	}
	if g.actions.JustPressed("respawn") {
		g.session.restart()
		g.setAutopilot(false)
		g.snapCamera()
	}

	g.prevCam = g.cam
	paused := g.paused.GetUntracked()
	if !paused {
		in := g.controls.Read(g.actions)
		g.session.step(in)
	}
	g.updateCamera()
	g.syncRaceHUD()
	g.audio.update(g.session.rpm, g.session.load, float64(g.session.speedMS()), g.session.contact, g.camMode == 2, !paused, 1.0)
}

func (g *nfs5Game) tickReplay() {
	if g.actions.JustPressed("pause") {
		g.exitReplay()
		return
	}
	if g.actions.JustPressed("handbrake") {
		g.toggleReplayPause()
	}
	if g.actions.JustPressed("camera") {
		g.cycleReplayView()
	}
	if g.actions.JustPressed("steerLeft") {
		g.seekReplayDelta(-5)
	}
	if g.actions.JustPressed("steerRight") {
		g.seekReplayDelta(5)
	}
	if !g.replayPaused && g.tape != nil {
		g.replayTime += stepDur.Seconds()
		if g.replayTime >= g.tape.Duration {
			g.replayTime = 0
		}
	}
	if g.tape != nil {
		g.replayTimeLb.Set(formatClock(g.replayTime))
		g.replayDurLb.Set(formatClock(g.tape.Duration))
		if g.tape.Duration > 0 {
			g.replayPct.Set(float32(g.replayTime / g.tape.Duration))
		}
		fr := g.tape.sample(g.replayTime)
		g.districtText.Set(routeDistrict(fr.S))
	}
}

func (g *nfs5Game) tickTour() {
	if g.actions.JustPressed("pause") {
		g.exitTour()
		return
	}
	if g.actions.JustPressed("handbrake") {
		g.tourPaused = !g.tourPaused
		if g.tourPaused {
			g.playPauseLbl.Set("播放")
		} else {
			g.playPauseLbl.Set("暂停")
		}
	}
	if g.actions.JustPressed("camera") {
		g.tourOverview = !g.tourOverview
	}
	if g.actions.JustPressed("steerLeft") {
		g.tourTime = math.Max(0, g.tourTime-18)
	}
	if g.actions.JustPressed("steerRight") {
		g.tourTime = math.Min(routeDuration, g.tourTime+18)
	}
	if !g.tourPaused {
		g.tourTime += stepDur.Seconds()
		if g.tourTime >= routeDuration {
			g.tourTime = 0
		}
	}
	s := routeStart + (g.tourTime/routeDuration)*(routeEnd-routeStart)
	g.districtText.Set(routeDistrict(s))
	g.replayTimeLb.Set(formatClock(g.tourTime))
	g.replayDurLb.Set(formatClock(routeDuration))
	g.replayPct.Set(float32(g.tourTime / routeDuration))
}

func (g *nfs5Game) onFrame(frame *gpu.Frame) {
	w, h := frame.Size()
	aspect := float32(16.0 / 9.0)
	if w > 0 && h > 0 {
		aspect = float32(w) / float32(h)
	}

	switch g.mode {
	case modeReplay:
		if g.tape == nil {
			return
		}
		fr := g.tape.sample(g.replayTime)
		shot := g.tape.shotAt(g.replayTime)
		if g.replayView > 0 {
			shot = replayShot{Name: replayViewModes[g.replayView]}
		}
		g.shotText.Set(shot.Name)
		cam, gain, inside := directReplayCamera(fr, shot, aspect)
		g.audio.update(fr.RPM, fr.Load, fr.Speed, fr.Contact, inside, !g.replayPaused, gain)
		g.renderer.draw(frame, renderCarState{
			pos:       fr.Pos,
			rot:       fr.Rot,
			wheelRoll: float32(fr.WheelRoll),
			steer:     float32(fr.Steer),
			braking:   fr.Brake,
			inside:    inside,
			showCar:   true,
		}, cam)

	case modeTour:
		s := routeStart + (g.tourTime/routeDuration)*(routeEnd-routeStart)
		p := routePos(s)
		t := routeTangent(s)
		var eye, look math3d.Vec3
		fov := float32(48)
		if g.tourOverview {
			right := t.Cross(math3d.Vec3Up()).Norm()
			eye = p.Sub(t.Scale(26)).Add(right.Scale(14)).Add(math3d.Vec3{Y: 18})
			look = p.Add(t.Scale(22)).Add(math3d.Vec3{Y: 2})
			fov = 52
		} else {
			eye = p.Sub(t.Scale(8)).Add(math3d.Vec3{Y: 2.6})
			look = p.Add(t.Scale(26)).Add(math3d.Vec3{Y: 1.8})
		}
		cam := scene3d.NewPerspectiveCamera(eye, math3d.DegToRad(fov), aspect, 0.2, 1600)
		cam.LookAt(look, math3d.Vec3Up())
		g.renderer.draw(frame, renderCarState{showCar: false}, *cam)

	default:
		pos, rot := g.session.pose(g.alpha)
		cam := g.prevCam.Lerp(&g.cam, g.alpha)
		g.renderer.draw(frame, renderCarState{
			pos:       pos,
			rot:       rot,
			wheelRoll: float32(g.session.wheelRoll),
			steer:     float32(g.session.steerAngle),
			braking:   g.session.braking,
			inside:    g.camMode == 2,
			showCar:   true,
		}, cam)
	}
}

func (g *nfs5Game) toggleReplayPause() {
	g.replayPaused = !g.replayPaused
	if g.replayPaused {
		g.playPauseLbl.Set("播放")
	} else {
		g.playPauseLbl.Set("暂停")
	}
}

func (g *nfs5Game) seekReplayDelta(sec float64) {
	if g.tape == nil {
		return
	}
	g.replayTime = math.Max(0, math.Min(g.tape.Duration, g.replayTime+sec))
}

func (g *nfs5Game) cycleReplayView() {
	g.replayView = (g.replayView + 1) % len(replayViewModes)
	g.replayDirLbl.Set("V " + replayViewModes[g.replayView])
}

func (g *nfs5Game) setAutopilot(on bool) {
	g.session.autopilot = on
	if on {
		g.autoLabel.Set("B 停止观赛")
	} else {
		g.autoLabel.Set("B 自动观赛")
	}
}

func (g *nfs5Game) toggleAutopilot() {
	g.setAutopilot(!g.session.autopilot)
}

func (g *nfs5Game) cycleCamera() {
	g.camMode = (g.camMode + 1) % len(raceCamNames)
	g.camLabel.Set("V " + raceCamNames[g.camMode])
}

func (g *nfs5Game) jumpStop(idx int) {
	if idx >= 0 && idx < len(quickJumpStops) {
		g.session.jumpTo(quickJumpStops[idx].Station)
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
	fov := float32(50)
	switch g.camMode {
	case 1: // Wide scenic chase
		eye = pos.Sub(fwd.Scale(11.5)).Add(math3d.Vec3{Y: 5.2})
		look = pos.Add(fwd.Scale(14.0)).Add(math3d.Vec3{Y: 1.5})
		fov = 58
	case 2: // Right-hand-drive cockpit view
		eye = pos.Add(fwd.Scale(0.28)).Add(right.Scale(0.32)).Add(math3d.Vec3{Y: 0.72})
		look = eye.Add(fwd.Scale(28.0)).Sub(math3d.Vec3{Y: 0.6})
		fov = 62
	default: // Standard chase
		eye = pos.Sub(fwd.Scale(7.4)).Add(math3d.Vec3{Y: 2.85})
		look = pos.Add(fwd.Scale(9.0)).Add(math3d.Vec3{Y: 1.1})
	}
	cam := scene3d.NewPerspectiveCamera(eye, math3d.DegToRad(fov), 16.0/9.0, 0.2, 1600)
	cam.LookAt(look, math3d.Vec3Up())
	return *cam
}

func (g *nfs5Game) snapCamera() {
	g.cam = g.computeTargetCamera()
	g.prevCam = g.cam
}

func (g *nfs5Game) updateCamera() {
	target := g.computeTargetCamera()
	g.cam = g.cam.Lerp(&target, 0.14)
}

func (g *nfs5Game) syncRaceHUD() {
	secs := float64(g.session.steps) / stepRate
	if g.session.finished {
		secs = g.session.finishT
	}
	m := int(secs) / 60
	s := secs - float64(m*60)
	g.timerText.Set(fmt.Sprintf("%d:%05.2f", m, s))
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

	switch {
	case g.paused.GetUntracked():
		g.statusText.Set("已暂停 · 按 P / Esc 继续")
	case g.session.finished:
		g.statusText.Set(fmt.Sprintf("完赛！%d:%05.2f · 按 P 精彩回放 · 按 R 重来", m, s))
	case g.session.autopilot:
		g.statusText.Set("自动观赛中 · 按 P 精彩回放 · 按 B 接管")
	case g.session.speedKMH() < 3 && g.session.steps < 240:
		g.statusText.Set("按 W / ↑ 起步 · B 自动观赛 · P 精彩回放")
	default:
		g.statusText.Set("")
	}
}

func formatClock(secs float64) string {
	m := int(secs) / 60
	s := int(secs) % 60
	return fmt.Sprintf("%d:%02d", m, s)
}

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
			Padding:        core.All(24),
		},
		Children: []core.Node{
			// Top bar
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
						Children: []core.Node{
							core.Text{Content: "NFS5 · Côte d’Azur", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 20, FontWeight: core.FontWeightBold}},
							core.Text{ContentFunc: g.timerText.Get, Style: core.Style{Color: core.RGB(0xffcf85), FontSize: 18, FontWeight: core.FontWeightBold}},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, Gap: 7},
						Children: []core.Node{
							hudSigButton(g.autoLabel, g.toggleAutopilot, 0xffe4ae, 0x182b3a),
							hudButton("P 精彩回放", g.enterReplay),
							hudButton("T 自动游览", g.enterTour),
							hudSigButton(g.muteLabel, g.toggleMute, 0x132737, 0xfff9e9),
							hudSigButton(g.camLabel, g.cycleCamera, 0x132737, 0xfff9e9),
							hudButton("R 重来", func() {
								g.session.restart()
								g.setAutopilot(false)
								g.snapCamera()
							}),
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
								Style: core.Style{Background: core.RGBA(0x0e1e2b, 0.78), Padding: core.Symmetric(10, 22), CornerRadius: 24},
								Children: []core.Node{
									core.Text{ContentFunc: g.statusText.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 15, FontWeight: core.FontWeightBold}},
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
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignEnd, Gap: 12},
								Children: []core.Node{
									core.Text{ContentFunc: g.districtText.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 20, FontWeight: core.FontWeightBold}},
									core.Text{ContentFunc: g.distText.Get, Style: core.Style{Color: core.RGB(0xffdfad), FontSize: 14}},
								},
							},
							progressBar(g.progressPct, 280),
							core.View{
								PointerEvents: core.PointerEventsBoxNone,
								Style:         core.Style{Direction: core.Row, Gap: 6},
								Children: []core.Node{
									hudButton("松林", func() { g.jumpStop(0) }),
									hudButton("拱廊", func() { g.jumpStop(1) }),
									hudButton("货轮", func() { g.jumpStop(2) }),
									hudButton("渔村", func() { g.jumpStop(3) }),
									hudButton("红岩", func() { g.jumpStop(4) }),
								},
							},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Column, AlignItems: core.AlignEnd, Gap: 4},
						Children: []core.Node{
							core.Text{Content: "SKYLINE GT-R / R32", Style: core.Style{Color: core.RGB(0xfff0d4), FontSize: 11}},
							progressBar(g.rpmPct, 190),
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignEnd, Gap: 10},
								Children: []core.Node{
									core.Text{ContentFunc: g.gearText.Get, Style: core.Style{Color: core.RGB(0xffc179), FontSize: 22, FontWeight: core.FontWeightBold}},
									core.Text{ContentFunc: g.speedText.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 54, FontWeight: core.FontWeightBold}},
									core.Text{Content: "KM/H", Style: core.Style{Color: core.RGB(0xfff0d4), FontSize: 13}},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (g *nfs5Game) replayHUD() core.Node {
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
			Padding:        core.All(24),
		},
		Children: []core.Node{
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
						Children: []core.Node{
							core.Text{Content: "精彩回放", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 20, FontWeight: core.FontWeightBold}},
							core.Text{ContentFunc: g.shotText.Get, Style: core.Style{Color: core.RGB(0xffcf85), FontSize: 16, FontWeight: core.FontWeightBold}},
						},
					},
					hudButton("退出回放 Esc", g.exitReplay),
				},
			},
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Column, Gap: 10},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{ContentFunc: g.districtText.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 18, FontWeight: core.FontWeightBold}},
							core.View{
								PointerEvents: core.PointerEventsBoxNone,
								Style:         core.Style{Direction: core.Row, Gap: 8},
								Children: []core.Node{
									hudSigButton(g.muteLabel, g.toggleMute, 0x0d2139, 0xfff9e9),
									hudSigButton(g.replayDirLbl, g.cycleReplayView, 0x0d2139, 0xfff9e9),
									hudButton("↶ 5 秒", func() { g.seekReplayDelta(-5) }),
									hudSigButton(g.playPauseLbl, g.toggleReplayPause, 0xffe4ae, 0x182b3a),
									hudButton("5 秒 ↷", func() { g.seekReplayDelta(5) }),
								},
							},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
						Children: []core.Node{
							core.Text{ContentFunc: g.replayTimeLb.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 13}},
							progressBar(g.replayPct, 420),
							core.Text{ContentFunc: g.replayDurLb.Get, Style: core.Style{Color: core.RGB(0xfff0d4), FontSize: 13}},
						},
					},
				},
			},
		},
	}
}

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
			Padding:        core.All(24),
		},
		Children: []core.Node{
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{Content: "FRANCE / 06 · 自动游览", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 16, FontWeight: core.FontWeightBold}},
					hudButton("返回计时赛 Esc", g.exitTour),
				},
			},
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Column, Gap: 10},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignEnd},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Column, Gap: 2},
								Children: []core.Node{
									core.Text{ContentFunc: g.districtText.Get, Style: core.Style{Color: core.RGB(0xffcf85), FontSize: 14, FontWeight: core.FontWeightBold}},
									core.Text{Content: "Côte d’Azur", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 44, FontWeight: core.FontWeightBold}},
								},
							},
							core.View{
								PointerEvents: core.PointerEventsBoxNone,
								Style:         core.Style{Direction: core.Row, Gap: 8},
								Children: []core.Node{
									hudButton("V 切换全景", func() { g.tourOverview = !g.tourOverview }),
									hudButton("❮ 上一段", func() { g.tourTime = math.Max(0, g.tourTime-36) }),
									hudSigButton(g.playPauseLbl, func() {
										g.tourPaused = !g.tourPaused
										if g.tourPaused {
											g.playPauseLbl.Set("播放")
										} else {
											g.playPauseLbl.Set("暂停")
										}
									}, 0xffe4ae, 0x182b3a),
									hudButton("下一段 ❯", func() { g.tourTime = math.Min(routeDuration, g.tourTime+36) }),
								},
							},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
						Children: []core.Node{
							core.Text{ContentFunc: g.replayTimeLb.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 13}},
							progressBar(g.replayPct, 420),
							core.Text{ContentFunc: g.replayDurLb.Get, Style: core.Style{Color: core.RGB(0xfff0d4), FontSize: 13}},
						},
					},
				},
			},
		},
	}
}

func progressBar(pct *core.Signal[float32], width float32) core.Node {
	return core.View{
		PointerEvents: core.PointerEventsNone,
		Style: core.Style{
			Width:        core.Pt(core.Points(width)),
			Height:       core.Pt(4),
			Background:   core.RGBA(0xffffff, 0.34),
			CornerRadius: 2,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:        core.Pt(core.Points(width * pct.Get())),
					Height:       core.Pt(4),
					Background:   core.RGB(0xffbd74),
					CornerRadius: 2,
				},
			},
		},
	}
}

func hudButton(label string, onPress func()) core.Node {
	return base.Button{
		Label:   label,
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Background:   core.RGBA(0x132737, 0.68),
			Padding:      core.Symmetric(7, 12),
			CornerRadius: 16,
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 12}},
		},
	}
}

func hudSigButton(label *core.Signal[string], onPress func(), bgHex, fgHex uint32) core.Node {
	return base.Button{
		Label:   label.GetUntracked(),
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Background:   core.RGBA(bgHex, 0.88),
			Padding:      core.Symmetric(7, 12),
			CornerRadius: 16,
		},
		Children: []core.Node{
			core.Text{ContentFunc: label.Get, Style: core.Style{Color: core.RGB(fgHex), FontSize: 12, FontWeight: core.FontWeightBold}},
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
