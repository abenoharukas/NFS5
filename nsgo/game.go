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

type nfs5Game struct {
	cx       *core.Scope
	session  *driveSession
	renderer *renderer
	actions  *input.Actions
	controls vehicle3d.Controls
	loop     *gameloop.Loop

	cam, prevCam scene3d.Camera
	camMode      int
	alpha        float32

	paused       *core.Signal[bool]
	autopilotSig *core.Signal[bool]
	camLabel     *core.Signal[string]
	autoLabel    *core.Signal[string]
	timerText    *core.Signal[string]
	districtText *core.Signal[string]
	distText     *core.Signal[string]
	gearText     *core.Signal[string]
	speedText    *core.Signal[string]
	statusText   *core.Signal[string]
	errText      *core.Signal[string]
	frameTick    *core.Signal[uint64]
}

var camModeNames = []string{"追尾", "广角全景", "车头视角"}

func Root(cx *core.Scope) core.Node {
	coast := buildCoast()
	carParts, err := loadR32Model()
	g := &nfs5Game{
		cx:           cx,
		actions:      input.NewActions(),
		controls:     vehicle3d.DefaultControls(),
		paused:       core.NewSignal(cx, false),
		autopilotSig: core.NewSignal(cx, false),
		camLabel:     core.NewSignal(cx, "V "+camModeNames[0]),
		autoLabel:    core.NewSignal(cx, "B 自动驾驶"),
		timerText:    core.NewSignal(cx, "0:00.00"),
		districtText: core.NewSignal(cx, "松林小径"),
		distText:     core.NewSignal(cx, "0.00 / 8.98 km"),
		gearText:     core.NewSignal(cx, "D1"),
		speedText:    core.NewSignal(cx, "0"),
		statusText:   core.NewSignal(cx, "按 W / ↑ 起步 · B 自动驾驶"),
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
				OnFrame: func(frame *gpu.Frame) {
					cam := g.prevCam.Lerp(&g.cam, g.alpha)
					g.renderer.draw(frame, g.session, cam, g.alpha)
				},
				Children: []core.Node{g.hudOverlay()},
			}),
		},
	}
}

func (g *nfs5Game) setupGPU(dev *gpu.Device) {
	if err := g.renderer.setup(g.cx, dev); err != nil {
		g.errText.Set(fmt.Sprintf("GPU init error: %v", err))
	}
}

func (g *nfs5Game) tick() {
	g.actions.Step()
	if g.actions.JustPressed("pause") {
		g.paused.Set(!g.paused.GetUntracked())
	}
	if g.actions.JustPressed("camera") {
		g.cycleCamera()
	}
	if g.actions.JustPressed("autopilot") {
		g.toggleAutopilot()
	}
	if g.actions.JustPressed("respawn") {
		g.session.restart()
		g.setAutopilot(false)
		g.snapCamera()
	}

	g.prevCam = g.cam
	if !g.paused.GetUntracked() {
		in := g.controls.Read(g.actions)
		g.session.step(in)
	}
	g.updateCamera()
	g.syncHUD()
}

func (g *nfs5Game) setAutopilot(on bool) {
	g.session.autopilot = on
	g.autopilotSig.Set(on)
	if on {
		g.autoLabel.Set("B 停止自动")
	} else {
		g.autoLabel.Set("B 自动驾驶")
	}
}

func (g *nfs5Game) toggleAutopilot() {
	g.setAutopilot(!g.session.autopilot)
}

func (g *nfs5Game) cycleCamera() {
	g.camMode = (g.camMode + 1) % len(camModeNames)
	g.camLabel.Set("V " + camModeNames[g.camMode])
}

func (g *nfs5Game) jumpStop(idx int) {
	if idx >= 0 && idx < len(quickJumpStops) {
		g.session.jumpTo(quickJumpStops[idx].Station)
		g.snapCamera()
		g.syncHUD()
	}
}

func (g *nfs5Game) computeTargetCamera() scene3d.Camera {
	pos, rot := g.session.pose(1)
	fwd := rot.RotateVec3(math3d.Vec3{Z: -1})
	fwd.Y = 0
	if fwd.LenSq() < 1e-4 {
		fwd = math3d.Vec3{Z: -1}
	}
	fwd = fwd.Norm()

	var eye, look math3d.Vec3
	var fov float32 = 52
	switch g.camMode {
	case 1: // Wide scenic chase
		eye = pos.Sub(fwd.Scale(11.5)).Add(math3d.Vec3{Y: 5.2})
		look = pos.Add(fwd.Scale(12.0)).Add(math3d.Vec3{Y: 1.5})
		fov = 58
	case 2: // Hood / cockpit view
		eye = pos.Add(fwd.Scale(0.35)).Add(math3d.Vec3{Y: 1.25})
		look = pos.Add(fwd.Scale(28.0)).Add(math3d.Vec3{Y: 1.0})
		fov = 60
	default: // Standard chase
		eye = pos.Sub(fwd.Scale(7.4)).Add(math3d.Vec3{Y: 2.85})
		look = pos.Add(fwd.Scale(9.0)).Add(math3d.Vec3{Y: 1.1})
		fov = 50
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

func (g *nfs5Game) syncHUD() {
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
	g.gearText.Set(g.session.gearLabel())
	g.speedText.Set(fmt.Sprintf("%d", int(math.Round(float64(g.session.speedKMH())))))

	switch {
	case g.paused.GetUntracked():
		g.statusText.Set("已暂停 · 按 P / Esc 继续")
	case g.session.finished:
		g.statusText.Set(fmt.Sprintf("完赛！用时 %d:%05.2f · 按 R 重来", m, s))
	case g.session.autopilot:
		g.statusText.Set("自动驾驶中 · 按 B 接管")
	case g.session.speedKMH() < 3 && g.session.steps < 240:
		g.statusText.Set("按 W / ↑ 起步 · B 自动驾驶")
	default:
		g.statusText.Set("")
	}
}

func (g *nfs5Game) hudOverlay() core.Node {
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
				Style: core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
				},
				Children: []core.Node{
					core.View{
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 16},
						Children: []core.Node{
							core.Text{Content: "NFS5 · Côte d’Azur", Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 20, FontWeight: core.FontWeightBold}},
							core.Text{ContentFunc: g.timerText.Get, Style: core.Style{Color: core.RGB(0xffcf85), FontSize: 18, FontWeight: core.FontWeightBold}},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{Direction: core.Row, Gap: 8},
						Children: []core.Node{
							hudSigButton(g.autoLabel, g.toggleAutopilot),
							hudSigButton(g.camLabel, g.cycleCamera),
							hudButton("R 重来", func() {
								g.session.restart()
								g.setAutopilot(false)
								g.snapCamera()
							}),
							hudButton("P 暂停", func() { g.paused.Set(!g.paused.GetUntracked()) }),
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
								Style: core.Style{
									Background:   core.RGBA(0x0e1e2b, 0.78),
									Padding:      core.Symmetric(10, 22),
									CornerRadius: 24,
								},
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
				Style: core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignEnd,
				},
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
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{Direction: core.Column, AlignItems: core.AlignEnd},
						Children: []core.Node{
							core.Text{Content: "SKYLINE GT-R / R32 · vehicle3d", Style: core.Style{Color: core.RGB(0xfff0d4), FontSize: 11}},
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

func hudButton(label string, onPress func()) core.Node {
	return base.Button{
		Label:   label,
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Background:   core.RGBA(0x132737, 0.65),
			Padding:      core.Symmetric(7, 12),
			CornerRadius: 16,
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 12}},
		},
	}
}

func hudSigButton(label *core.Signal[string], onPress func()) core.Node {
	return base.Button{
		Label:   label.GetUntracked(),
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Background:   core.RGBA(0x132737, 0.65),
			Padding:      core.Symmetric(7, 12),
			CornerRadius: 16,
		},
		Children: []core.Node{
			core.Text{ContentFunc: label.Get, Style: core.Style{Color: core.RGB(0xfff9e9), FontSize: 12}},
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
