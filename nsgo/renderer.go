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
	shadowMap *render3d.DirectionalShadowMap
	layout    *gpu.BindGroupLayout
	carPipe   *gpu.Pipeline

	skyMat   *render3d.CustomMaterial
	seaMat   *render3d.CustomMaterial
	worldMat *render3d.CustomMaterial

	worldMesh  *render3d.GPUColoredMesh
	shadowMesh *render3d.GPUMesh
	skyMesh    *render3d.GPUMesh
	seaMesh    *render3d.GPUMesh
	dummyDraw  *render3d.PBRDrawBuffer

	carMeshes []*render3d.GPUMesh
	carDraws  []*render3d.PBRDrawBuffer

	// Cockpit steering rim + orange marker + rear brake glow halos + contact shadow.
	dashMesh   *render3d.GPUMesh
	wheelRim   *render3d.GPUMesh
	stripeMesh *render3d.GPUMesh
	shadowQuad *render3d.GPUMesh
	haloQuad   *render3d.GPUMesh
	dashDraw   *render3d.PBRDrawBuffer
	rimDraw    *render3d.PBRDrawBuffer
	stripeDraw *render3d.PBRDrawBuffer
	shadQDraw  *render3d.PBRDrawBuffer
	haloDraws  [4]*render3d.PBRDrawBuffer
}

func newRenderer(coast *coastWorld, carParts []modelPart) *renderer {
	return &renderer{coast: coast, carParts: carParts}
}

func (r *renderer) ready() bool {
	return r.carPipe != nil && r.carPipe.Valid() &&
		r.skyMat != nil && r.seaMat != nil && r.worldMat != nil &&
		r.cam != nil && r.cam.Buffer().Valid() &&
		r.lights.Valid() && r.shadowMap != nil
}

func unitBoxMesh() render3d.Mesh {
	var cb colorBuilder
	cb.boxKind(math3d.Vec3{}, math3d.Vec3One(), math3d.Vec4{X: 1, Y: 1, Z: 1, W: 1}, 0, false)
	m, _ := cb.build()
	return m.Mesh()
}

func unitQuadMesh() render3d.Mesh {
	return render3d.Mesh{
		Positions: []math3d.Vec3{
			{X: -0.5, Y: -0.5, Z: 0},
			{X: 0.5, Y: -0.5, Z: 0},
			{X: 0.5, Y: 0.5, Z: 0},
			{X: -0.5, Y: 0.5, Z: 0},
		},
		Normals: []math3d.Vec3{
			{Z: 1}, {Z: 1}, {Z: 1}, {Z: 1},
		},
		Indices: []uint32{0, 1, 2, 2, 3, 0},
	}
}

func (r *renderer) setup(cx *core.Scope, dev *gpu.Device) error {
	if r.ready() {
		return nil
	}
	cam, err := render3d.NewCameraBuffer(cx, dev)
	if err != nil {
		return fmt.Errorf("camera buffer: %w", err)
	}
	sunDir := math3d.Vec3{X: -0.55, Y: -0.83, Z: 0.5}.Norm()
	rig := render3d.LightRig{
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: 0.58, Y: 0.74, Z: 0.88},
			Intensity: 1.05,
		},
		Directional: []render3d.DirectionalLight{{
			Direction: sunDir,
			Color:     math3d.Vec3{X: 1.0, Y: 0.94, Z: 0.76},
			Intensity: 2.75,
		}},
	}
	lights, err := render3d.NewLightBuffer(cx, dev, rig, render3d.LightBufferOptions{
		Label:    "nfs5.lights",
		Retained: true,
	})
	if err != nil {
		return fmt.Errorf("light buffer: %w", err)
	}

	smOpts := render3d.DefaultShadowMapOptions()
	smOpts.Label = "nfs5.sunshadow"
	smOpts.Resolution = 2048
	smOpts.MaxCasters = 128
	smOpts.CullMode = gpu.CullNone
	smOpts.Retained = true
	shadowMap, err := render3d.NewDirectionalShadowMap(cx, dev, smOpts)
	if err != nil {
		return fmt.Errorf("shadow map: %w", err)
	}

	worldMesh, err := render3d.UploadColoredMesh(cx, dev, r.coast.mesh, render3d.MeshUpload{Label: "nfs5.coast", Retained: true})
	if err != nil {
		return fmt.Errorf("upload coast: %w", err)
	}
	shadowMesh, err := render3d.UploadMesh(cx, dev, r.coast.shadowMesh, render3d.MeshUpload{Label: "nfs5.coastshadow", Retained: true})
	if err != nil {
		return fmt.Errorf("upload coast shadow: %w", err)
	}
	skyMesh, err := render3d.UploadMesh(cx, dev, r.coast.skyMesh, render3d.MeshUpload{Label: "nfs5.sky", Retained: true})
	if err != nil {
		return fmt.Errorf("upload sky: %w", err)
	}
	seaMesh, err := render3d.UploadMesh(cx, dev, r.coast.seaMesh, render3d.MeshUpload{Label: "nfs5.sea", Retained: true})
	if err != nil {
		return fmt.Errorf("upload sea: %w", err)
	}

	var layout *gpu.BindGroupLayout
	mkDraw := func(model math3d.Mat4, mat render3d.PBRMaterial) (*render3d.PBRDrawBuffer, error) {
		b, e := render3d.NewPBRDrawBuffer(cx, dev, layout, render3d.NewPBRDrawUniform(model, mat), true)
		if e == nil && layout == nil {
			layout = b.Layout()
		}
		return b, e
	}
	dummyDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{BaseColor: math3d.Vec3One(), Roughness: 1})
	if err != nil {
		return err
	}

	// Custom WGSL sky, sea, and world materials (exact main.js + surfaces.js + canopy.js + ShadowWGSL!).
	depthWriteOff := false
	skyMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:        "nfs5.sky.mat",
		Language:     render3d.ShaderWGSL,
		Source:       skyShaderWGSL,
		CameraLayout: cam.Layout(),
		Params: []render3d.ShaderParamDesc{
			{Name: "center_time", Kind: render3d.ParamVec4, Default: math3d.Vec4{}},
		},
		Cull:         gpu.CullNone,
		DepthFormat:  gpu.FormatDepth24Plus,
		DepthWrite:   &depthWriteOff,
		DepthCompare: gpu.CompareLessEqual,
		Retained:     true,
	})
	if err != nil {
		return fmt.Errorf("sky material: %w", err)
	}

	seaMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:        "nfs5.sea.mat",
		Language:     render3d.ShaderWGSL,
		Source:       seaShaderWGSL,
		CameraLayout: cam.Layout(),
		Params: []render3d.ShaderParamDesc{
			{Name: "center_time", Kind: render3d.ParamVec4, Default: math3d.Vec4{}},
		},
		Cull:        gpu.CullNone,
		DepthFormat: gpu.FormatDepth24Plus,
		Retained:    true,
	})
	if err != nil {
		return fmt.Errorf("sea material: %w", err)
	}

	cvl := render3d.ColoredVertexLayout()
	worldMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:        "nfs5.world.mat",
		Language:     render3d.ShaderWGSL,
		Prelude:      render3d.ShadowWGSL,
		Source:       worldShaderWGSL,
		CameraLayout: cam.Layout(),
		DrawLayout:   layout,
		ExtraLayout:  shadowMap.Layout(),
		VertexLayout: &cvl,
		Params: []render3d.ShaderParamDesc{
			{Name: "params", Kind: render3d.ParamVec4, Default: math3d.Vec4{}},
		},
		Cull:        gpu.CullNone,
		DepthFormat: gpu.FormatDepth24Plus,
		Retained:    true,
	})
	if err != nil {
		return fmt.Errorf("world material: %w", err)
	}

	// Upload R32 GLB sub-meshes + cockpit/shadow/brake-halo helpers.
	carMeshes := make([]*render3d.GPUMesh, len(r.carParts))
	carDraws := make([]*render3d.PBRDrawBuffer, len(r.carParts))
	for i, part := range r.carParts {
		gm, e := render3d.UploadMesh(cx, dev, part.mesh, render3d.MeshUpload{
			Label:    fmt.Sprintf("nfs5.r32.%d", i),
			Retained: true,
		})
		if e != nil {
			return fmt.Errorf("upload r32 %d: %w", i, e)
		}
		carMeshes[i] = gm
		db, e := mkDraw(part.local, part.material)
		if e != nil {
			return e
		}
		carDraws[i] = db
	}

	boxM := unitBoxMesh()
	quadM := unitQuadMesh()
	dashMesh, err := render3d.UploadMesh(cx, dev, boxM, render3d.MeshUpload{Label: "nfs5.dash", Retained: true})
	if err != nil {
		return err
	}
	wheelRim, err := render3d.UploadMesh(cx, dev, boxM, render3d.MeshUpload{Label: "nfs5.rim", Retained: true})
	if err != nil {
		return err
	}
	stripeMesh, err := render3d.UploadMesh(cx, dev, boxM, render3d.MeshUpload{Label: "nfs5.stripe", Retained: true})
	if err != nil {
		return err
	}
	shadowQuad, err := render3d.UploadMesh(cx, dev, quadM, render3d.MeshUpload{Label: "nfs5.cshadow", Retained: true})
	if err != nil {
		return err
	}
	haloQuad, err := render3d.UploadMesh(cx, dev, quadM, render3d.MeshUpload{Label: "nfs5.halo", Retained: true})
	if err != nil {
		return err
	}

	dashDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{BaseColor: math3d.Vec3{X: 0.08, Y: 0.09, Z: 0.11}, Roughness: 0.7})
	if err != nil {
		return err
	}
	rimDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{BaseColor: math3d.Vec3{X: 0.1, Y: 0.11, Z: 0.13}, Roughness: 0.6})
	if err != nil {
		return err
	}
	stripeDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{BaseColor: math3d.Vec3{X: 0.96, Y: 0.65, Z: 0.25}, Emissive: math3d.Vec3{X: 0.6, Y: 0.35, Z: 0.1}, Roughness: 0.5})
	if err != nil {
		return err
	}
	shadQDraw, err := mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{BaseColor: math3d.Vec3{X: 0.03, Y: 0.025, Z: 0.04}, Roughness: 1.0})
	if err != nil {
		return err
	}
	var haloDraws [4]*render3d.PBRDrawBuffer
	for i := range haloDraws {
		haloDraws[i], err = mkDraw(math3d.Mat4Identity(), render3d.PBRMaterial{
			BaseColor: math3d.Vec3{X: 1, Y: 0.12, Z: 0.05},
			Emissive:  math3d.Vec3{X: 3.6, Y: 0.15, Z: 0.04},
			Roughness: 0.2,
		})
		if err != nil {
			return err
		}
	}

	carPipe, err := render3d.NewLitPBRPipelineWithOptions(cx, dev, cam.Layout(), lights.Layout(), layout, render3d.LitPBRPipelineOptions{
		Label:        "nfs5.r32",
		DepthFormat:  gpu.FormatDepth24Plus,
		ShadowLayout: shadowMap.Layout(),
	})
	if err != nil {
		return fmt.Errorf("car pipeline: %w", err)
	}

	r.cam, r.lights, r.shadowMap, r.layout = cam, lights, shadowMap, layout
	r.carPipe = carPipe
	r.skyMat, r.seaMat, r.worldMat = skyMat, seaMat, worldMat
	r.worldMesh, r.shadowMesh, r.skyMesh, r.seaMesh = worldMesh, shadowMesh, skyMesh, seaMesh
	r.dummyDraw = dummyDraw
	r.carMeshes, r.carDraws = carMeshes, carDraws
	r.dashMesh, r.wheelRim, r.stripeMesh, r.shadowQuad, r.haloQuad = dashMesh, wheelRim, stripeMesh, shadowQuad, haloQuad
	r.dashDraw, r.rimDraw, r.stripeDraw, r.shadQDraw, r.haloDraws = dashDraw, rimDraw, stripeDraw, shadQDraw, haloDraws
	return nil
}

type renderCarState struct {
	pos       math3d.Vec3
	rot       math3d.Quat
	station   float64
	wheelRoll float32
	steer     float32
	braking   bool
	inside    bool
	showCar   bool
	clockTime float32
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

	// Update 2048x2048 directional sun shadow map centered ahead of the car (main.js:184-185).
	sunTarget := math3d.Vec3{
		X: float32(routeX(cs.station)),
		Y: float32(routeY(cs.station)),
		Z: float32(-cs.station - 35),
	}
	_, _ = r.shadowMap.Update(dev, render3d.DirectionalShadowConfig{
		Direction:  math3d.Vec3{X: -0.55, Y: -0.83, Z: 0.5}.Norm(),
		Target:     sunTarget,
		OrthoSize:  180,
		DepthRange: 500,
		Resolution: 2048,
		DepthBias:  0.0004,
		NormalBias: 0.08,
		PCFKernel:  render3d.ShadowFilterPCF3x3,
		Strength:   0.82,
		TexelSnap:  true,
	})

	chassis := math3d.TRS(cs.pos.Add(math3d.Vec3{Y: -0.44}), cs.rot, math3d.Vec3One())

	// 1. Offscreen sun shadow depth pass (trees/buildings/gallery + R32 car!).
	if sPass := r.shadowMap.BeginShadowPass(dev, frame); sPass != nil {
		if r.shadowMesh.Valid() {
			r.shadowMap.DrawCaster(sPass, r.shadowMesh, math3d.Mat4Identity())
		}
		if cs.showCar {
			for i, part := range r.carParts {
				if part.isGlass || !r.carMeshes[i].Valid() {
					continue
				}
				r.shadowMap.DrawCaster(sPass, r.carMeshes[i], chassis.Mul(part.local))
			}
		}
		sPass.End()
	}

	// Update custom material uniforms.
	_ = r.skyMat.SetVec4("center_time", math3d.Vec4{X: cam.Pos.X, Y: cam.Pos.Y, Z: cam.Pos.Z, W: cs.clockTime})
	_ = r.skyMat.Sync(dev)
	_ = r.seaMat.SetVec4("center_time", math3d.Vec4{X: 0, Y: 0, Z: float32(-cs.station), W: cs.clockTime})
	_ = r.seaMat.Sync(dev)
	_ = r.worldMat.Sync(dev)

	pass := frame.BeginRenderPass(gpu.RenderPassDesc{Label: "nfs5.forward"})
	pass.ClearColor(core.RGB(skyHex))
	pass.ClearDepth(1)

	// 2. Procedural WGSL sky dome with animated cumulus clouds & sun halo.
	if r.skyMesh.Valid() {
		pass.SetPipeline(r.skyMat.Pipeline())
		pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
		r.skyMat.Bind(pass)
		r.skyMesh.Draw(pass)
	}

	// 3. Procedural WGSL animated Mediterranean sea (waves, ripples, sun glints, freighter reflection).
	if r.seaMesh.Valid() {
		pass.SetPipeline(r.seaMat.Pipeline())
		pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
		r.seaMat.Bind(pass)
		r.seaMesh.Draw(pass)
	}

	// 4. Côte d’Azur world with Hemisphere + Sun + 2048x2048 shadows + surfaces.js + canopy.js + FogExp2!
	if r.worldMesh.Valid() {
		pass.SetPipeline(r.worldMat.Pipeline())
		pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
		r.worldMat.Bind(pass)
		pass.SetBindGroup(render3d.PBRDrawGroup, r.dummyDraw.BindGroup())
		pass.SetBindGroup(render3d.ShadowGroup, r.shadowMap.BindGroup())
		r.worldMesh.Draw(pass)
	}

	// 5. Nissan Skyline R32 GT-R (GLB sub-meshes + spinning/steering wheels + brake lights + cockpit wheel).
	if cs.showCar {
		pass.SetPipeline(r.carPipe)
		pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
		r.lights.Bind(pass)
		pass.SetBindGroup(render3d.ShadowGroup, r.shadowMap.BindGroup())

		// Soft contact shadow directly under the tyres.
		if !cs.inside && r.shadowQuad.Valid() {
			sqMat := chassis.Mul(math3d.TRS(
				math3d.Vec3{Y: 0.035},
				math3d.QuatFromAxisAngle(math3d.Vec3{X: 1}, -1.5707963),
				math3d.Vec3{X: 2.0, Y: 4.5, Z: 1},
			))
			r.shadQDraw.Write(dev, render3d.NewPBRDrawUniform(sqMat, render3d.PBRMaterial{BaseColor: math3d.Vec3{X: 0.02, Y: 0.02, Z: 0.03}, Roughness: 1}))
			pass.SetBindGroup(render3d.PBRDrawGroup, r.shadQDraw.BindGroup())
			r.shadowQuad.Draw(pass)
		}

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
					steerQ := math3d.QuatFromAxisAngle(math3d.Vec3Up(), -cs.steer*0.32)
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

		// Four iconic R32 round brake-light glow halos when braking outside cockpit (r32.js:76-80).
		if cs.braking && !cs.inside && r.haloQuad.Valid() {
			lamps := [4][2]float32{{-0.417, 2.21}, {-0.65, 2.19}, {0.417, 2.21}, {0.65, 2.19}}
			haloMat := render3d.PBRMaterial{
				BaseColor: math3d.Vec3{X: 1, Y: 0.14, Z: 0.05},
				Emissive:  math3d.Vec3{X: 4.0, Y: 0.16, Z: 0.04},
				Roughness: 0.2,
			}
			for i, lp := range lamps {
				m := chassis.Mul(math3d.TRS(math3d.Vec3{X: lp[0], Y: 0.727, Z: lp[1]}, math3d.QuatIdentity(), math3d.Vec3{X: 0.22, Y: 0.22, Z: 1}))
				r.haloDraws[i].Write(dev, render3d.NewPBRDrawUniform(m, haloMat))
				pass.SetBindGroup(render3d.PBRDrawGroup, r.haloDraws[i].BindGroup())
				r.haloQuad.Draw(pass)
			}
		}

		// Right-hand-drive cockpit console & animated steering wheel rim (r32.js:97-112).
		if cs.inside && r.dashMesh.Valid() {
			dashM := chassis.Mul(math3d.TRS(math3d.Vec3{X: 0, Y: 0.74, Z: -0.62}, math3d.QuatIdentity(), math3d.Vec3{X: 1.46, Y: 0.24, Z: 0.27}))
			r.dashDraw.Write(dev, render3d.NewPBRDrawUniform(dashM, render3d.PBRMaterial{BaseColor: math3d.Vec3{X: 0.08, Y: 0.09, Z: 0.11}, Roughness: 0.7}))
			pass.SetBindGroup(render3d.PBRDrawGroup, r.dashDraw.BindGroup())
			r.dashMesh.Draw(pass)

			wheelRot := math3d.QuatFromAxisAngle(math3d.Vec3{X: 1}, -0.36).Mul(math3d.QuatFromAxisAngle(math3d.Vec3{Z: 1}, -cs.steer*1.55))
			rimM := chassis.Mul(math3d.TRS(math3d.Vec3{X: 0.345, Y: 0.795, Z: -0.39}, wheelRot, math3d.Vec3{X: 0.36, Y: 0.36, Z: 0.036}))
			r.rimDraw.Write(dev, render3d.NewPBRDrawUniform(rimM, render3d.PBRMaterial{BaseColor: math3d.Vec3{X: 0.1, Y: 0.11, Z: 0.13}, Roughness: 0.6}))
			pass.SetBindGroup(render3d.PBRDrawGroup, r.rimDraw.BindGroup())
			r.wheelRim.Draw(pass)

			stripeOff := wheelRot.RotateVec3(math3d.Vec3{Y: 0.18})
			stripeM := chassis.Mul(math3d.TRS(math3d.Vec3{X: 0.345, Y: 0.795, Z: -0.39}.Add(stripeOff), wheelRot, math3d.Vec3{X: 0.024, Y: 0.044, Z: 0.044}))
			r.stripeDraw.Write(dev, render3d.NewPBRDrawUniform(stripeM, render3d.PBRMaterial{BaseColor: math3d.Vec3{X: 0.96, Y: 0.65, Z: 0.25}, Emissive: math3d.Vec3{X: 0.6, Y: 0.35, Z: 0.1}, Roughness: 0.4}))
			pass.SetBindGroup(render3d.PBRDrawGroup, r.stripeDraw.BindGroup())
			r.stripeMesh.Draw(pass)
		}
	}

	pass.End()
	frame.Submit()
}
