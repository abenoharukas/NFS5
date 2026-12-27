package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

const skyHex = 0x8fc2e8

type renderer struct {
	coast    *coastWorld
	carParts []modelPart

	cam       *render3d.CameraBuffer
	lights    *render3d.GPULightBuffer
	fog       *render3d.GPUFogBuffer
	layout    *gpu.BindGroupLayout
	worldPipe *gpu.Pipeline
	carPipe   *gpu.Pipeline

	worldMesh *render3d.GPUColoredMesh
	seaMesh   *render3d.GPUColoredMesh
	worldDraw *render3d.PBRDrawBuffer
	seaDraw   *render3d.PBRDrawBuffer

	carMeshes []*render3d.GPUMesh
	carDraws  []*render3d.PBRDrawBuffer
}

func newRenderer(coast *coastWorld, carParts []modelPart) *renderer {
	return &renderer{coast: coast, carParts: carParts}
}

func (r *renderer) ready() bool {
	return r.worldPipe != nil && r.worldPipe.Valid() &&
		r.carPipe != nil && r.carPipe.Valid() &&
		r.cam != nil && r.cam.Buffer().Valid() &&
		r.lights.Valid() && r.fog.Valid()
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
			Color:     math3d.Vec3{X: 0.48, Y: 0.62, Z: 0.80},
			Intensity: 0.85,
		},
		Directional: []render3d.DirectionalLight{{
			Direction: math3d.Vec3{X: -0.45, Y: -0.78, Z: 0.42},
			Color:     math3d.Vec3{X: 1.0, Y: 0.96, Z: 0.86},
			Intensity: 2.8,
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
		Color:      math3d.Vec3{X: 0.42, Y: 0.63, Z: 0.85},
		Start:      160,
		End:        1200,
		MaxOpacity: 0.88,
	}
	fog, err := render3d.NewGPUFogBuffer(cx, dev, fogCfg, render3d.FogBufferOptions{
		Label:    "nfs5.fog",
		Retained: true,
	})
	if err != nil {
		return fmt.Errorf("fog buffer: %w", err)
	}

	worldMesh, err := render3d.UploadColoredMesh(cx, dev, r.coast.mesh, render3d.MeshUpload{
		Label:    "nfs5.coast",
		Retained: true,
	})
	if err != nil {
		return fmt.Errorf("upload coast mesh: %w", err)
	}
	seaMesh, err := render3d.UploadColoredMesh(cx, dev, r.coast.seaMesh, render3d.MeshUpload{
		Label:    "nfs5.sea",
		Retained: true,
	})
	if err != nil {
		return fmt.Errorf("upload sea mesh: %w", err)
	}

	var layout *gpu.BindGroupLayout
	mkDraw := func(model math3d.Mat4, mat render3d.PBRMaterial) (*render3d.PBRDrawBuffer, error) {
		b, e := render3d.NewPBRDrawBuffer(cx, dev, layout, render3d.NewPBRDrawUniform(model, mat), true)
		if e == nil && layout == nil {
			layout = b.Layout()
		}
		return b, e
	}
	worldDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{
		BaseColor: math3d.Vec3One(),
		Roughness: 0.88,
	})
	if err != nil {
		return fmt.Errorf("world draw buffer: %w", err)
	}
	seaDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{
		BaseColor: math3d.Vec3One(),
		Roughness: 0.14,
		Metallic:  0.18,
	})
	if err != nil {
		return fmt.Errorf("sea draw buffer: %w", err)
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
			return fmt.Errorf("r32 draw buffer %d: %w", i, e)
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
		return fmt.Errorf("world pipeline: %w", err)
	}
	carPipe, err := render3d.NewLitPBRPipelineWithOptions(cx, dev, cam.Layout(), lights.Layout(), layout, render3d.LitPBRPipelineOptions{
		Label:       "nfs5.r32",
		DepthFormat: gpu.FormatDepth24Plus,
		FogLayout:   fog.Layout(),
	})
	if err != nil {
		return fmt.Errorf("car pipeline: %w", err)
	}

	r.cam, r.lights, r.fog, r.layout = cam, lights, fog, layout
	r.worldPipe, r.carPipe = worldPipe, carPipe
	r.worldMesh, r.seaMesh = worldMesh, seaMesh
	r.worldDraw, r.seaDraw = worldDraw, seaDraw
	r.carMeshes, r.carDraws = carMeshes, carDraws
	return nil
}

func (r *renderer) draw(frame *gpu.Frame, ds *driveSession, cam scene3d.Camera, alpha float32) {
	if !r.ready() {
		return
	}
	dev := frame.Device()
	if w, h := frame.Size(); w > 0 && h > 0 {
		cam.SetViewport(float32(w), float32(h))
	}
	r.cam.WriteCamera(&cam)

	pos, rot := ds.pose(alpha)
	// Align GLB base to sit cleanly on the ground contact below the chassis center.
	chassis := math3d.TRS(pos.Add(math3d.Vec3{Y: -0.44}), rot, math3d.Vec3One())

	pass := frame.BeginRenderPass(gpu.RenderPassDesc{Label: "nfs5.forward"})
	pass.ClearColor(core.RGB(skyHex))
	pass.ClearDepth(1)

	// 1. Batched vertex-colored Côte d’Azur terrain, road, trees, village, ship & sea.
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

	// 2. Real Nissan Skyline R32 GT-R (GLB) sub-meshes.
	pass.SetPipeline(r.carPipe)
	pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
	r.lights.Bind(pass)
	r.fog.Bind(pass)
	for i, part := range r.carParts {
		if !r.carMeshes[i].Valid() || !r.carDraws[i].Valid() {
			continue
		}
		worldMat := chassis.Mul(part.local)
		r.carDraws[i].Write(dev, render3d.NewPBRDrawUniform(worldMat, part.material))
		pass.SetBindGroup(render3d.PBRDrawGroup, r.carDraws[i].BindGroup())
		r.carMeshes[i].Draw(pass)
	}

	pass.End()
	frame.Submit()
}
