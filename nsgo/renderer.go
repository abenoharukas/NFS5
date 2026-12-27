package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

const skyHex = 0x88c2ec

type renderer struct {
	coast    *coastWorld
	carParts []modelPart

	cam       *render3d.CameraBuffer
	lights    *render3d.GPULightBuffer
	fog       *render3d.GPUFogBuffer
	layout    *gpu.BindGroupLayout
	worldPipe *gpu.Pipeline
	skyPipe   *gpu.Pipeline
	carPipe   *gpu.Pipeline

	worldMesh  *render3d.GPUColoredMesh
	seaMesh    *render3d.GPUColoredMesh
	skyMesh    *render3d.GPUColoredMesh
	shadowMesh *render3d.GPUColoredMesh

	worldDraw  *render3d.PBRDrawBuffer
	seaDraw    *render3d.PBRDrawBuffer
	skyDraw    *render3d.PBRDrawBuffer
	shadowDraw *render3d.PBRDrawBuffer

	carMeshes []*render3d.GPUMesh
	carDraws  []*render3d.PBRDrawBuffer
}

func newRenderer(coast *coastWorld, carParts []modelPart) *renderer {
	return &renderer{coast: coast, carParts: carParts}
}

func (r *renderer) ready() bool {
	return r.worldPipe != nil && r.worldPipe.Valid() &&
		r.carPipe != nil && r.carPipe.Valid() &&
		r.skyPipe != nil && r.skyPipe.Valid() &&
		r.cam != nil && r.cam.Buffer().Valid() &&
		r.lights.Valid() && r.fog.Valid()
}

func buildContactShadowMesh() render3d.ColoredMesh {
	var cb colorBuilder
	c := math3d.Vec4{X: 0.04, Y: 0.035, Z: 0.05, W: 1}
	cb.quad(
		math3d.Vec3{X: -1.12, Y: 0.03, Z: 2.38},
		math3d.Vec3{X: 1.12, Y: 0.03, Z: 2.38},
		math3d.Vec3{X: 1.12, Y: 0.03, Z: -2.38},
		math3d.Vec3{X: -1.12, Y: 0.03, Z: -2.38},
		c,
	)
	return cb.build()
}

func (r *renderer) setup(cx *core.Scope, dev *gpu.Device) error {
	if r.ready() {
		return nil
	}
	cam, err := render3d.NewCameraBuffer(cx, dev)
	if err != nil {
		return fmt.Errorf("camera buffer: %w", err)
	}
	rig := render3d.LightRig{
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: 0.50, Y: 0.65, Z: 0.84},
			Intensity: 0.92,
		},
		Directional: []render3d.DirectionalLight{{
			Direction: math3d.Vec3{X: -0.45, Y: -0.78, Z: 0.42},
			Color:     math3d.Vec3{X: 1.0, Y: 0.96, Z: 0.86},
			Intensity: 2.9,
		}},
	}
	lights, err := render3d.NewLightBuffer(cx, dev, rig, render3d.LightBufferOptions{
		Label:    "nfs5.lights",
		Retained: true,
	})
	if err != nil {
		return fmt.Errorf("light buffer: %w", err)
	}

	fogCfg := render3d.Fog{
		Mode:       render3d.FogLinear,
		Color:      math3d.Vec3{X: 0.48, Y: 0.70, Z: 0.90},
		Start:      190,
		End:        1280,
		MaxOpacity: 0.86,
	}
	fog, err := render3d.NewGPUFogBuffer(cx, dev, fogCfg, render3d.FogBufferOptions{
		Label:    "nfs5.fog",
		Retained: true,
	})
	if err != nil {
		return fmt.Errorf("fog buffer: %w", err)
	}

	worldMesh, err := render3d.UploadColoredMesh(cx, dev, r.coast.mesh, render3d.MeshUpload{Label: "nfs5.coast", Retained: true})
	if err != nil {
		return fmt.Errorf("upload coast: %w", err)
	}
	seaMesh, err := render3d.UploadColoredMesh(cx, dev, r.coast.seaMesh, render3d.MeshUpload{Label: "nfs5.sea", Retained: true})
	if err != nil {
		return fmt.Errorf("upload sea: %w", err)
	}
	skyMesh, err := render3d.UploadColoredMesh(cx, dev, r.coast.skyMesh, render3d.MeshUpload{Label: "nfs5.sky", Retained: true})
	if err != nil {
		return fmt.Errorf("upload sky: %w", err)
	}
	shadowMesh, err := render3d.UploadColoredMesh(cx, dev, buildContactShadowMesh(), render3d.MeshUpload{Label: "nfs5.shadow", Retained: true})
	if err != nil {
		return fmt.Errorf("upload shadow: %w", err)
	}

	var layout *gpu.BindGroupLayout
	mkDraw := func(model math3d.Mat4, mat render3d.PBRMaterial) (*render3d.PBRDrawBuffer, error) {
		b, e := render3d.NewPBRDrawBuffer(cx, dev, layout, render3d.NewPBRDrawUniform(model, mat), true)
		if e == nil && layout == nil {
			layout = b.Layout()
		}
		return b, e
	}
	worldDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{BaseColor: math3d.Vec3One(), Roughness: 0.88})
	if err != nil {
		return err
	}
	seaDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{BaseColor: math3d.Vec3One(), Roughness: 0.14, Metallic: 0.2})
	if err != nil {
		return err
	}
	skyDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{BaseColor: math3d.Vec3One(), Roughness: 1.0, Emissive: math3d.Vec3{X: 0.15, Y: 0.18, Z: 0.2}})
	if err != nil {
		return err
	}
	shadowDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{BaseColor: math3d.Vec3One(), Roughness: 1.0})
	if err != nil {
		return err
	}

	carMeshes := make([]*render3d.GPUMesh, len(r.carParts))
	carDraws := make([]*render3d.PBRDrawBuffer, len(r.carParts))
	for i, part := range r.carParts {
		gm, e := render3d.UploadMesh(cx, dev, part.mesh, render3d.MeshUpload{
			Label:    fmt.Sprintf("nfs5.r32.%d", i),
			Retained: true,
		})
		if e != nil {
			return fmt.Errorf("upload r32 mesh %d: %w", i, e)
		}
		carMeshes[i] = gm
		db, e := mkDraw(part.local, part.material)
		if e != nil {
			return e
		}
		carDraws[i] = db
	}

	worldPipe, err := render3d.NewLitPBRPipelineWithOptions(cx, dev, cam.Layout(), lights.Layout(), layout, render3d.LitPBRPipelineOptions{
		Label:        "nfs5.world",
		DepthFormat:  gpu.FormatDepth24Plus,
		FogLayout:    fog.Layout(),
		VertexColors: true,
	})
	if err != nil {
		return err
	}
	skyPipe, err := render3d.NewLitPBRPipelineWithOptions(cx, dev, cam.Layout(), lights.Layout(), layout, render3d.LitPBRPipelineOptions{
		Label:        "nfs5.sky",
		DepthFormat:  gpu.FormatDepth24Plus,
		VertexColors: true,
	})
	if err != nil {
		return err
	}
	carPipe, err := render3d.NewLitPBRPipelineWithOptions(cx, dev, cam.Layout(), lights.Layout(), layout, render3d.LitPBRPipelineOptions{
		Label:       "nfs5.r32",
		DepthFormat: gpu.FormatDepth24Plus,
		FogLayout:   fog.Layout(),
	})
	if err != nil {
		return err
	}

	r.cam, r.lights, r.fog, r.layout = cam, lights, fog, layout
	r.worldPipe, r.skyPipe, r.carPipe = worldPipe, skyPipe, carPipe
	r.worldMesh, r.seaMesh, r.skyMesh, r.shadowMesh = worldMesh, seaMesh, skyMesh, shadowMesh
	r.worldDraw, r.seaDraw, r.skyDraw, r.shadowDraw = worldDraw, seaDraw, skyDraw, shadowDraw
	r.carMeshes, r.carDraws = carMeshes, carDraws
	return nil
}

type renderCarState struct {
	pos       math3d.Vec3
	rot       math3d.Quat
	wheelRoll float32
	steer     float32
	braking   bool
	inside    bool
	showCar   bool
}

func (r *renderer) draw(frame *gpu.Frame, cs renderCarState, cam scene3d.Camera) {
	if !r.ready() {
		return
	}
	dev := frame.Device()
	if w, h := frame.Size(); w > 0 && h > 0 {
		cam.SetViewport(float32(w), float32(h))
	}
	r.cam.WriteCamera(&cam)

	pass := frame.BeginRenderPass(gpu.RenderPassDesc{Label: "nfs5.forward"})
	pass.ClearColor(core.RGB(skyHex))
	pass.ClearDepth(1)

	// 1. Sunlit Mediterranean sky dome centered at camera position.
	pass.SetPipeline(r.skyPipe)
	pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
	r.lights.Bind(pass)
	if r.skyMesh.Valid() && r.skyDraw.Valid() {
		skyMat := math3d.Translate(cam.Pos)
		r.skyDraw.Write(dev, render3d.NewPBRDrawUniform(skyMat, render3d.PBRMaterial{
			BaseColor: math3d.Vec3One(),
			Roughness: 1.0,
			Emissive:  math3d.Vec3{X: 0.32, Y: 0.38, Z: 0.44},
		}))
		pass.SetBindGroup(render3d.PBRDrawGroup, r.skyDraw.BindGroup())
		r.skyMesh.Draw(pass)
	}

	// 2. Côte d’Azur terrain, road, painterly trees, meadows, village, ship & sea.
	pass.SetPipeline(r.worldPipe)
	pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
	r.lights.Bind(pass)
	r.fog.Bind(pass)
	if r.worldMesh.Valid() && r.worldDraw.Valid() {
		pass.SetBindGroup(render3d.PBRDrawGroup, r.worldDraw.BindGroup())
		r.worldMesh.Draw(pass)
	}
	if r.seaMesh.Valid() && r.seaDraw.Valid() {
		pass.SetBindGroup(render3d.PBRDrawGroup, r.seaDraw.BindGroup())
		r.seaMesh.Draw(pass)
	}

	// 3. Soft contact shadow quad + animated R32 GT-R (wheels, brake lights, cockpit glass).
	if cs.showCar {
		chassis := math3d.TRS(cs.pos.Add(math3d.Vec3{Y: -0.44}), cs.rot, math3d.Vec3One())
		if !cs.inside && r.shadowMesh.Valid() && r.shadowDraw.Valid() {
			r.shadowDraw.Write(dev, render3d.NewPBRDrawUniform(chassis, render3d.PBRMaterial{BaseColor: math3d.Vec3One(), Roughness: 1.0}))
			pass.SetBindGroup(render3d.PBRDrawGroup, r.shadowDraw.BindGroup())
			r.shadowMesh.Draw(pass)
		}

		pass.SetPipeline(r.carPipe)
		pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
		r.lights.Bind(pass)
		r.fog.Bind(pass)
		for i, part := range r.carParts {
			if !r.carMeshes[i].Valid() || !r.carDraws[i].Valid() {
				continue
			}
			if part.isGlass && cs.inside {
				continue
			}
			localMat := part.local
			if part.isWheel {
				spin := math3d.QuatFromAxisAngle(math3d.Vec3{X: 1}, -cs.wheelRoll)
				if part.isFront {
					steerQ := math3d.QuatFromAxisAngle(math3d.Vec3Up(), -cs.steer*0.42)
					spin = steerQ.Mul(spin)
				}
				toOrigin := math3d.Translate(part.wheelCtr.Scale(-1))
				back := math3d.Translate(part.wheelCtr)
				localMat = back.Mul(math3d.TRS(math3d.Vec3{}, spin, math3d.Vec3One())).Mul(toOrigin).Mul(part.local)
			}
			mat := part.baseMat
			if part.isBrake && cs.braking {
				mat = part.brakeMat
			}
			worldMat := chassis.Mul(localMat)
			r.carDraws[i].Write(dev, render3d.NewPBRDrawUniform(worldMat, mat))
			pass.SetBindGroup(render3d.PBRDrawGroup, r.carDraws[i].BindGroup())
			r.carMeshes[i].Draw(pass)
		}
	}

	pass.End()
	frame.Submit()
}
