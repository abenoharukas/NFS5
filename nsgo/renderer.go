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
	carModel *r32ModelData

	cam       *render3d.CameraBuffer
	lights    *render3d.GPULightBuffer
	shadowMap *render3d.DirectionalShadowMap
	layout    *gpu.BindGroupLayout
	carPipe   *gpu.Pipeline

	skyMat    *render3d.CustomMaterial
	seaMat    *render3d.CustomMaterial
	worldMat  *render3d.CustomMaterial
	canopyMat *render3d.CustomMaterial
	barkMat   *render3d.CustomMaterial
	meadowMat *render3d.CustomMaterial
	shadowMat   *render3d.CustomMaterial
	haloMat     *render3d.CustomMaterial
	headlampMat *render3d.CustomMaterial
	plateMats   []*render3d.CustomMaterial

	worldMesh  *render3d.GPUColoredMesh
	shadowMesh *render3d.GPUMesh
	skyMesh    *render3d.GPUMesh
	seaMesh    *render3d.GPUMesh
	dummyDraw  *render3d.PBRDrawBuffer

	// Instanced vegetation (7 prototypes: 3 firs, 2 pines, 1 cypress, 1 shrub)
	crownMeshes  []*render3d.GPUMesh
	trunkMeshes  []*render3d.GPUMesh
	crownInstBuf []*render3d.InstancedAttributeBuffer
	trunkInstBuf []*render3d.InstancedAttributeBuffer

	// Instanced meadows (grass tufts & 5-petal golden wildflowers)
	grassMesh     *render3d.GPUColoredMesh
	flowerMesh    *render3d.GPUColoredMesh
	grassInstBuf  *render3d.InstancedAttributeBuffer
	flowerInstBuf *render3d.InstancedAttributeBuffer

	// R32 GLB sub-meshes + cockpit + contact shadow + 4 additive brake halos
	carMeshes  []*render3d.GPUMesh
	carDraws   []*render3d.PBRDrawBuffer
	hasPlate      bool
	dashMesh      *render3d.GPUMesh
	wheelRim      *render3d.GPUMesh
	stripeMesh    *render3d.GPUMesh
	uvQuadMesh    *render3d.GPUMesh
	haloQuadsMesh *render3d.GPUMesh
	dashDraw   *render3d.PBRDrawBuffer
	rimDraw    *render3d.PBRDrawBuffer
	stripeDraw *render3d.PBRDrawBuffer
}

func newRenderer(coast *coastWorld, carModel *r32ModelData) *renderer {
	return &renderer{coast: coast, carModel: carModel}
}

func (r *renderer) ready() bool {
	return r.carPipe != nil && r.carPipe.Valid() &&
		r.skyMat != nil && r.seaMat != nil && r.worldMat != nil &&
		r.canopyMat != nil && r.barkMat != nil && r.meadowMat != nil &&
		r.cam != nil && r.cam.Buffer().Valid() &&
		r.lights.Valid() && r.shadowMap != nil
}

func unitBoxMesh() render3d.Mesh {
	var cb colorBuilder
	cb.boxKind(math3d.Vec3{}, math3d.Vec3One(), math3d.Vec4{X: 1, Y: 1, Z: 1, W: 1}, 0, false)
	m, _ := cb.buildWithExtraShadows(nil, nil)
	return m.Mesh()
}

func unitUVQuadMesh() render3d.Mesh {
	return render3d.Mesh{
		Positions: []math3d.Vec3{
			{X: -0.5, Y: -0.5, Z: 0},
			{X: 0.5, Y: -0.5, Z: 0},
			{X: 0.5, Y: 0.5, Z: 0},
			{X: -0.5, Y: 0.5, Z: 0},
		},
		Normals: []math3d.Vec3{{Z: 1}, {Z: 1}, {Z: 1}, {Z: 1}},
		UVs: []math3d.Vec2{
			{X: 0, Y: 0},
			{X: 1, Y: 0},
			{X: 1, Y: 1},
			{X: 0, Y: 1},
		},
		Indices: []uint32{0, 1, 2, 2, 3, 0},
	}
}

func fourBrakeHalosMesh() render3d.Mesh {
	lamps := [4][2]float32{{-0.417, 2.215}, {-0.65, 2.195}, {0.417, 2.215}, {0.65, 2.195}}
	const hs = float32(0.24)
	var pos, norm []math3d.Vec3
	var uvs []math3d.Vec2
	var idx []uint32
	for _, lp := range lamps {
		cx, cy, cz := lp[0], float32(0.727), lp[1]
		base := uint32(len(pos))
		pos = append(pos,
			math3d.Vec3{X: cx - hs, Y: cy - hs, Z: cz},
			math3d.Vec3{X: cx + hs, Y: cy - hs, Z: cz},
			math3d.Vec3{X: cx + hs, Y: cy + hs, Z: cz},
			math3d.Vec3{X: cx - hs, Y: cy + hs, Z: cz},
		)
		norm = append(norm, math3d.Vec3{Z: 1}, math3d.Vec3{Z: 1}, math3d.Vec3{Z: 1}, math3d.Vec3{Z: 1})
		uvs = append(uvs,
			math3d.Vec2{X: 0, Y: 0},
			math3d.Vec2{X: 1, Y: 0},
			math3d.Vec2{X: 1, Y: 1},
			math3d.Vec2{X: 0, Y: 1},
		)
		idx = append(idx, base, base+1, base+2, base+2, base+3, base)
	}
	return render3d.Mesh{Positions: pos, Normals: norm, UVs: uvs, Indices: idx}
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
	// Physically calibrated LightRig for LitPBRWGSL (which does not divide Ambient by pi, unlike Three.js HemisphereLight!):
	// Ambient ~ 0.34 + Directional 1.65 keeps white R32 paint in [0.28..0.88] with rich 3D creases and zero #FFFFFF blow-out!
	rig := render3d.LightRig{
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: 0.56, Y: 0.68, Z: 0.82},
			Intensity: 0.38,
		},
		Directional: []render3d.DirectionalLight{{
			Direction: sunDir,
			Color:     math3d.Vec3{X: 1.0, Y: 0.94, Z: 0.80},
			Intensity: 1.65,
		}},
	}
	lights, err := render3d.NewLightBuffer(cx, dev, rig, render3d.LightBufferOptions{Label: "nfs5.lights", Retained: true})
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

	// Upload procedural textures: 512x512 surface grain, 64^3 3D leaf noise, 256x256 bark, and R32 plate!
	grainTex, err := render3d.UploadTexture(cx, dev, r.coast.grainImg, render3d.TextureUpload{Label: "nfs5.grain", Retained: true})
	if err != nil {
		return fmt.Errorf("upload grain tex: %w", err)
	}
	barkTex, err := render3d.UploadTexture(cx, dev, r.coast.veg.barkImg, render3d.TextureUpload{Label: "nfs5.bark", Retained: true})
	if err != nil {
		return fmt.Errorf("upload bark tex: %w", err)
	}
	repeatSamp, err := render3d.NewGPUSampler(cx, dev, render3d.SamplerLinearRepeat())
	if err != nil {
		return fmt.Errorf("repeat sampler: %w", err)
	}
	leafNoise3D, err := render3d.UploadTexture3D(cx, dev, render3d.Texture3DDesc{
		Label:    "nfs5.leafnoise3d",
		Width:    64,
		Height:   64,
		Depth:    64,
		Format:   gpu.FormatRGBA8Unorm,
		Data:     r.coast.veg.noise3D,
		Retained: true,
	})
	if err != nil {
		return fmt.Errorf("upload leafNoise3D: %w", err)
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

	depthWriteOff := false

	// 1. Sky material (main.js)
	skyMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:        "nfs5.sky.mat",
		Language:     render3d.ShaderWGSL,
		Source:       skyShaderWGSL,
		CameraLayout: cam.Layout(),
		Params:       []render3d.ShaderParamDesc{{Name: "center_time", Kind: render3d.ParamVec4, Default: math3d.Vec4{}}},
		Cull:         gpu.CullNone,
		DepthFormat:  gpu.FormatDepth24Plus,
		DepthWrite:   &depthWriteOff,
		DepthCompare: gpu.CompareLessEqual,
		Retained:     true,
	})
	if err != nil {
		return fmt.Errorf("sky mat: %w", err)
	}

	// 2. Sea material (main.js)
	seaMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:        "nfs5.sea.mat",
		Language:     render3d.ShaderWGSL,
		Source:       seaShaderWGSL,
		CameraLayout: cam.Layout(),
		Params:       []render3d.ShaderParamDesc{{Name: "center_time", Kind: render3d.ParamVec4, Default: math3d.Vec4{}}},
		Cull:         gpu.CullNone,
		DepthFormat:  gpu.FormatDepth24Plus,
		Retained:     true,
	})
	if err != nil {
		return fmt.Errorf("sea mat: %w", err)
	}

	// 3. World terrain/road/cliffs/village/freighter material (surfaces.js + ShadowWGSL + FogExp2)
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
		Params:       []render3d.ShaderParamDesc{{Name: "grain", Kind: render3d.ParamTexture}},
		Cull:         gpu.CullNone,
		DepthFormat:  gpu.FormatDepth24Plus,
		Retained:     true,
	})
	if err != nil {
		return fmt.Errorf("world mat: %w", err)
	}
	if err := worldMat.SetTexture("grain", grainTex, repeatSamp); err != nil {
		return fmt.Errorf("world grain tex: %w", err)
	}

	// 4. Instanced watercolor tree canopy material (canopy.js + 64^3 3D noise + ShadowWGSL)
	treeAttrs := append(render3d.Mat4InstanceAttributes(3, 0), render3d.InstanceAttributeDesc{Name: "tint", Location: 7, Format: gpu.VertexFloat32x4})
	treeInstLayout, err := render3d.PackInstanceStreamLayout(treeAttrs...)
	if err != nil {
		return fmt.Errorf("tree inst layout: %w", err)
	}
	canopyMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:           "nfs5.canopy.mat",
		Language:        render3d.ShaderWGSL,
		Prelude:         render3d.ShadowWGSL,
		Source:          canopyShaderWGSL,
		CameraLayout:    cam.Layout(),
		DrawLayout:      layout,
		ExtraLayout:     shadowMap.Layout(),
		InstanceLayouts: []render3d.InstanceStreamLayout{treeInstLayout},
		Params:          []render3d.ShaderParamDesc{{Name: "leafNoise", Kind: render3d.ParamTexture3D}},
		Cull:            gpu.CullNone,
		DepthFormat:     gpu.FormatDepth24Plus,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("canopy mat: %w", err)
	}
	if err := canopyMat.SetTexture3DWithSampler("leafNoise", leafNoise3D, repeatSamp); err != nil {
		return fmt.Errorf("canopy noise3d: %w", err)
	}

	// 5. Instanced bark material (vegetation.js + bark texture + ShadowWGSL)
	barkMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:           "nfs5.bark.mat",
		Language:        render3d.ShaderWGSL,
		Prelude:         render3d.ShadowWGSL,
		Source:          barkShaderWGSL,
		CameraLayout:    cam.Layout(),
		DrawLayout:      layout,
		ExtraLayout:     shadowMap.Layout(),
		InstanceLayouts: []render3d.InstanceStreamLayout{treeInstLayout},
		Params:          []render3d.ShaderParamDesc{{Name: "bark", Kind: render3d.ParamTexture}},
		Cull:            gpu.CullBack,
		DepthFormat:     gpu.FormatDepth24Plus,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("bark mat: %w", err)
	}
	if err := barkMat.SetTexture("bark", barkTex, repeatSamp); err != nil {
		return fmt.Errorf("bark tex: %w", err)
	}

	// 6. Instanced meadow grass & wildflowers material (meadow.js + ShadowWGSL)
	meadowInstLayout, err := render3d.PackInstanceStreamLayout(render3d.Mat4InstanceAttributes(4, 0)...)
	if err != nil {
		return fmt.Errorf("meadow inst layout: %w", err)
	}
	meadowMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:           "nfs5.meadow.mat",
		Language:        render3d.ShaderWGSL,
		Prelude:         render3d.ShadowWGSL,
		Source:          meadowShaderWGSL,
		CameraLayout:    cam.Layout(),
		DrawLayout:      layout,
		ExtraLayout:     shadowMap.Layout(),
		VertexLayout:    &cvl,
		InstanceLayouts: []render3d.InstanceStreamLayout{meadowInstLayout},
		Cull:            gpu.CullNone,
		DepthFormat:     gpu.FormatDepth24Plus,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("meadow mat: %w", err)
	}

	// 7. Soft contact shadow material (alpha blend, depth write off)
	shadowMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:        "nfs5.cshadow.mat",
		Language:     render3d.ShaderWGSL,
		Source:       contactShadowWGSL,
		CameraLayout: cam.Layout(),
		Params:       []render3d.ShaderParamDesc{{Name: "model", Kind: render3d.ParamMat4, Default: math3d.Mat4Identity()}},
		Blend:        gpu.BlendAlpha(),
		Cull:         gpu.CullNone,
		DepthFormat:  gpu.FormatDepth24Plus,
		DepthWrite:   &depthWriteOff,
		Retained:     true,
	})
	if err != nil {
		return fmt.Errorf("contact shadow mat: %w", err)
	}

	// 8. Additive radial red brake-light halo material (r32.js)
	haloMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:        "nfs5.halo.mat",
		Language:     render3d.ShaderWGSL,
		Source:       haloShaderWGSL,
		CameraLayout: cam.Layout(),
		Params:       []render3d.ShaderParamDesc{{Name: "model", Kind: render3d.ParamMat4, Default: math3d.Mat4Identity()}},
		Blend:        gpu.BlendAdditive(),
		Cull:         gpu.CullNone,
		DepthFormat:  gpu.FormatDepth24Plus,
		DepthWrite:   &depthWriteOff,
		Retained:     true,
	})
	if err != nil {
		return fmt.Errorf("halo mat: %w", err)
	}

	// 8b. Transparent clear headlamp glass + 4 round glowing daytime running lights (exact r32.js!)
	headlampMat, err := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
		Label:        "nfs5.headlamp.mat",
		Language:     render3d.ShaderWGSL,
		Source:       headlampShaderWGSL,
		CameraLayout: cam.Layout(),
		Params:       []render3d.ShaderParamDesc{{Name: "model", Kind: render3d.ParamMat4, Default: math3d.Mat4Identity()}},
		Blend:        gpu.BlendAlpha(),
		Cull:         gpu.CullNone,
		DepthFormat:  gpu.FormatDepth24Plus,
		DepthWrite:   &depthWriteOff,
		Retained:     true,
	})
	if err != nil {
		return fmt.Errorf("headlamp mat: %w", err)
	}

	// 9. Separate textured Japanese license plate materials per plate (front & rear) so uniform writes never collide!
	var plateMats []*render3d.CustomMaterial
	hasPlate := false
	if r.carModel.plateImg != nil {
		plateTex, e := render3d.UploadTexture(cx, dev, r.carModel.plateImg, render3d.TextureUpload{Label: "nfs5.plate", Retained: true})
		if e == nil {
			clampSamp, _ := render3d.NewGPUSampler(cx, dev, render3d.SamplerLinearClamp())
			for pIdx := 0; pIdx < 2; pIdx++ {
				pm, e2 := render3d.NewCustomMaterial(cx, dev, render3d.CustomShaderDesc{
					Label:        fmt.Sprintf("nfs5.plate.mat.%d", pIdx),
					Language:     render3d.ShaderWGSL,
					Source:       plateShaderWGSL,
					CameraLayout: cam.Layout(),
					Params: []render3d.ShaderParamDesc{
						{Name: "model", Kind: render3d.ParamMat4, Default: math3d.Mat4Identity()},
						{Name: "plate", Kind: render3d.ParamTexture},
					},
					Cull:        gpu.CullNone,
					DepthFormat: gpu.FormatDepth24Plus,
					Retained:    true,
				})
				if e2 == nil {
					_ = pm.SetTexture("plate", plateTex, clampSamp)
					plateMats = append(plateMats, pm)
				}
			}
			hasPlate = len(plateMats) == 2
		}
	}

	// Upload instanced tree prototype meshes + instance attribute buffers!
	nProtos := len(r.coast.veg.protos)
	crownMeshes := make([]*render3d.GPUMesh, nProtos)
	trunkMeshes := make([]*render3d.GPUMesh, nProtos)
	crownInstBuf := make([]*render3d.InstancedAttributeBuffer, nProtos)
	trunkInstBuf := make([]*render3d.InstancedAttributeBuffer, nProtos)

	uploadTreeInsts := func(label string, list []treeInstance) (*render3d.InstancedAttributeBuffer, error) {
		if len(list) == 0 {
			return nil, nil
		}
		buf, e := render3d.NewInstancedAttributeBufferWithOptions(cx, dev, treeInstLayout, render3d.InstancedAttributeBufferOptions{
			Label:    label,
			Capacity: len(list),
			Retained: true,
		})
		if e != nil {
			return nil, e
		}
		mats := make([]math3d.Mat4, len(list))
		cols := make([]math3d.Vec4, len(list))
		for i, it := range list {
			mats[i] = it.mat
			cols[i] = it.color
		}
		if e := buf.SetMat4Slice(3, mats); e != nil {
			return nil, e
		}
		if e := buf.SetVec4Slice(7, cols); e != nil {
			return nil, e
		}
		if e := buf.Upload(dev); e != nil {
			return nil, e
		}
		return buf, nil
	}

	for i, pr := range r.coast.veg.protos {
		if len(pr.crown.Positions) > 0 && len(r.coast.veg.crownInsts[i]) > 0 {
			gm, e := render3d.UploadMesh(cx, dev, pr.crown, render3d.MeshUpload{Label: fmt.Sprintf("nfs5.crown.%d", i), Retained: true})
			if e != nil {
				return e
			}
			crownMeshes[i] = gm
			cb, e := uploadTreeInsts(fmt.Sprintf("nfs5.crown.inst.%d", i), r.coast.veg.crownInsts[i])
			if e != nil {
				return e
			}
			crownInstBuf[i] = cb
		}
		if len(pr.trunk.Positions) > 0 && len(r.coast.veg.trunkInsts[i]) > 0 {
			gm, e := render3d.UploadMesh(cx, dev, pr.trunk, render3d.MeshUpload{Label: fmt.Sprintf("nfs5.trunk.%d", i), Retained: true})
			if e != nil {
				return e
			}
			trunkMeshes[i] = gm
			tb, e := uploadTreeInsts(fmt.Sprintf("nfs5.trunk.inst.%d", i), r.coast.veg.trunkInsts[i])
			if e != nil {
				return e
			}
			trunkInstBuf[i] = tb
		}
	}

	// Upload instanced meadow grass & wildflower prototypes + buffers!
	var grassMesh, flowerMesh *render3d.GPUColoredMesh
	var grassInstBuf, flowerInstBuf *render3d.InstancedAttributeBuffer
	uploadMat4Insts := func(label string, mats []math3d.Mat4) (*render3d.InstancedAttributeBuffer, error) {
		if len(mats) == 0 {
			return nil, nil
		}
		buf, e := render3d.NewInstancedAttributeBufferWithOptions(cx, dev, meadowInstLayout, render3d.InstancedAttributeBufferOptions{
			Label:    label,
			Capacity: len(mats),
			Retained: true,
		})
		if e != nil {
			return nil, e
		}
		if e := buf.SetMat4Slice(4, mats); e != nil {
			return nil, e
		}
		if e := buf.Upload(dev); e != nil {
			return nil, e
		}
		return buf, nil
	}
	if len(r.coast.meadow.grassInsts) > 0 {
		grassMesh, err = render3d.UploadColoredMesh(cx, dev, r.coast.meadow.grassProto, render3d.MeshUpload{Label: "nfs5.grass", Retained: true})
		if err != nil {
			return err
		}
		grassInstBuf, err = uploadMat4Insts("nfs5.grass.inst", r.coast.meadow.grassInsts)
		if err != nil {
			return err
		}
	}
	if len(r.coast.meadow.flowerInsts) > 0 {
		flowerMesh, err = render3d.UploadColoredMesh(cx, dev, r.coast.meadow.flowerProto, render3d.MeshUpload{Label: "nfs5.flowers", Retained: true})
		if err != nil {
			return err
		}
		flowerInstBuf, err = uploadMat4Insts("nfs5.flowers.inst", r.coast.meadow.flowerInsts)
		if err != nil {
			return err
		}
	}

	// Upload R32 GLB sub-meshes + cockpit/quad meshes.
	carMeshes := make([]*render3d.GPUMesh, len(r.carModel.parts))
	carDraws := make([]*render3d.PBRDrawBuffer, len(r.carModel.parts))
	for i, part := range r.carModel.parts {
		gm, e := render3d.UploadMesh(cx, dev, part.mesh, render3d.MeshUpload{Label: fmt.Sprintf("nfs5.r32.%d", i), Retained: true})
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
	quadM := unitUVQuadMesh()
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
	uvQuadMesh, err := render3d.UploadMesh(cx, dev, quadM, render3d.MeshUpload{Label: "nfs5.uvquad", Retained: true})
	if err != nil {
		return err
	}
	haloQuadsMesh, err := render3d.UploadMesh(cx, dev, fourBrakeHalosMesh(), render3d.MeshUpload{Label: "nfs5.halos4", Retained: true})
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
	r.canopyMat, r.barkMat, r.meadowMat = canopyMat, barkMat, meadowMat
	r.shadowMat, r.haloMat, r.headlampMat, r.plateMats, r.hasPlate = shadowMat, haloMat, headlampMat, plateMats, hasPlate
	r.worldMesh, r.shadowMesh, r.skyMesh, r.seaMesh, r.dummyDraw = worldMesh, shadowMesh, skyMesh, seaMesh, dummyDraw
	r.crownMeshes, r.trunkMeshes, r.crownInstBuf, r.trunkInstBuf = crownMeshes, trunkMeshes, crownInstBuf, trunkInstBuf
	r.grassMesh, r.flowerMesh, r.grassInstBuf, r.flowerInstBuf = grassMesh, flowerMesh, grassInstBuf, flowerInstBuf
	r.carMeshes, r.carDraws = carMeshes, carDraws
	r.dashMesh, r.wheelRim, r.stripeMesh, r.uvQuadMesh, r.haloQuadsMesh = dashMesh, wheelRim, stripeMesh, uvQuadMesh, haloQuadsMesh
	r.dashDraw, r.rimDraw, r.stripeDraw = dashDraw, rimDraw, stripeDraw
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

	// 2048x2048 directional sun shadow map following the car (main.js:184-185).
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

	// 1. Offscreen sun shadow pass (trees/gallery/buildings + R32 car!).
	if sPass := r.shadowMap.BeginShadowPass(dev, frame); sPass != nil {
		if r.shadowMesh.Valid() {
			r.shadowMap.DrawCaster(sPass, r.shadowMesh, math3d.Mat4Identity())
		}
		if cs.showCar {
			for i, part := range r.carModel.parts {
				if part.isGlass || !r.carMeshes[i].Valid() {
					continue
				}
				r.shadowMap.DrawCaster(sPass, r.carMeshes[i], chassis.Mul(part.local))
			}
		}
		sPass.End()
	}

	_ = r.skyMat.SetVec4("center_time", math3d.Vec4{X: cam.Pos.X, Y: cam.Pos.Y, Z: cam.Pos.Z, W: cs.clockTime})
	_ = r.skyMat.Sync(dev)
	_ = r.seaMat.SetVec4("center_time", math3d.Vec4{X: 0, Y: 0, Z: float32(-cs.station), W: cs.clockTime})
	_ = r.seaMat.Sync(dev)
	_ = r.worldMat.Sync(dev)
	_ = r.canopyMat.Sync(dev)
	_ = r.barkMat.Sync(dev)
	_ = r.meadowMat.Sync(dev)

	pass := frame.BeginRenderPass(gpu.RenderPassDesc{Label: "nfs5.forward"})
	pass.ClearColor(core.RGB(skyHex))
	pass.ClearDepth(1)

	// 2. Sky dome with animated cumulus clouds & sun glow.
	if r.skyMesh.Valid() {
		pass.SetPipeline(r.skyMat.Pipeline())
		pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
		r.skyMat.Bind(pass)
		r.skyMesh.Draw(pass)
	}

	// 3. Animated Mediterranean sea with waves, glints & freighter reflection.
	if r.seaMesh.Valid() {
		pass.SetPipeline(r.seaMat.Pipeline())
		pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
		r.seaMat.Bind(pass)
		r.seaMesh.Draw(pass)
	}

	// 4. Côte d’Azur terrain, road with tire tracks, cliffs, village, freighter, gallery, lighthouse.
	if r.worldMesh.Valid() {
		pass.SetPipeline(r.worldMat.Pipeline())
		pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
		r.worldMat.Bind(pass)
		pass.SetBindGroup(render3d.PBRDrawGroup, r.dummyDraw.BindGroup())
		pass.SetBindGroup(render3d.ShadowGroup, r.shadowMap.BindGroup())
		r.worldMesh.Draw(pass)
	}

	// 5. Instanced procedural bark tree trunks & limbs (vegetation.js).
	pass.SetPipeline(r.barkMat.Pipeline())
	pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
	pass.SetBindGroup(render3d.PBRDrawGroup, r.dummyDraw.BindGroup())
	pass.SetBindGroup(render3d.ShadowGroup, r.shadowMap.BindGroup())
	for i := range r.trunkMeshes {
		if r.trunkMeshes[i] != nil && r.trunkMeshes[i].Valid() && r.trunkInstBuf[i] != nil {
			_ = r.barkMat.DrawInstanced(pass, r.trunkMeshes[i], r.trunkInstBuf[i])
		}
	}

	// 6. Instanced watercolor tree canopies & shrubs (exact canopy.js 64^3 3D noise + broken edge discard!).
	pass.SetPipeline(r.canopyMat.Pipeline())
	pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
	pass.SetBindGroup(render3d.PBRDrawGroup, r.dummyDraw.BindGroup())
	pass.SetBindGroup(render3d.ShadowGroup, r.shadowMap.BindGroup())
	for i := range r.crownMeshes {
		if r.crownMeshes[i] != nil && r.crownMeshes[i].Valid() && r.crownInstBuf[i] != nil {
			_ = r.canopyMat.DrawInstanced(pass, r.crownMeshes[i], r.crownInstBuf[i])
		}
	}

	// 7. Instanced sunlit meadows & 5-petal yellow wildflowers (exact meadow.js!).
	pass.SetPipeline(r.meadowMat.Pipeline())
	pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
	pass.SetBindGroup(render3d.PBRDrawGroup, r.dummyDraw.BindGroup())
	pass.SetBindGroup(render3d.ShadowGroup, r.shadowMap.BindGroup())
	if r.grassMesh != nil && r.grassMesh.Valid() && r.grassInstBuf != nil {
		_ = r.meadowMat.DrawColoredInstanced(pass, r.grassMesh, r.grassInstBuf)
	}
	if r.flowerMesh != nil && r.flowerMesh.Valid() && r.flowerInstBuf != nil {
		_ = r.meadowMat.DrawColoredInstanced(pass, r.flowerMesh, r.flowerInstBuf)
	}

	// 8. Nissan Skyline R32 GT-R (soft contact shadow + body + wheels + license plate + glowing brake lights + additive halos!).
	if cs.showCar {
		// Soft alpha-blended rounded contact shadow under tyres (r32.js:84-95).
		if !cs.inside && r.uvQuadMesh.Valid() {
			sqMat := chassis.Mul(math3d.TRS(
				math3d.Vec3{Y: 0.028},
				math3d.QuatFromAxisAngle(math3d.Vec3{X: 1}, -1.5707963),
				math3d.Vec3{X: 2.65, Y: 5.36, Z: 1},
			))
			_ = r.shadowMat.SetMat4("model", sqMat)
			_ = r.shadowMat.Sync(dev)
			pass.SetPipeline(r.shadowMat.Pipeline())
			pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
			r.shadowMat.Bind(pass)
			r.uvQuadMesh.Draw(pass)
		}

		pass.SetPipeline(r.carPipe)
		pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
		r.lights.Bind(pass)
		pass.SetBindGroup(render3d.ShadowGroup, r.shadowMap.BindGroup())

		var plateIndices, headlampIndices []int
		for i, part := range r.carModel.parts {
			if !r.carMeshes[i].Valid() || !r.carDraws[i].Valid() {
				continue
			}
			if part.isGlass && cs.inside {
				continue
			}
			if part.isHeadlamp {
				headlampIndices = append(headlampIndices, i)
				continue
			}
			if part.isPlate && r.hasPlate {
				plateIndices = append(plateIndices, i)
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

		// Right-hand-drive cockpit console & animated steering wheel rim.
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

		// Both front AND rear textured Japanese license plates ("品川 33 / ぬ 32-90"), each with its own uniform buffer!
		if r.hasPlate && len(plateIndices) > 0 {
			pass.SetPipeline(r.plateMats[0].Pipeline())
			pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
			for slot, idx := range plateIndices {
				if slot >= len(r.plateMats) {
					break
				}
				pm := r.plateMats[slot]
				_ = pm.SetMat4("model", chassis.Mul(r.carModel.parts[idx].local))
				_ = pm.Sync(dev)
				pm.Bind(pass)
				r.carMeshes[idx].Draw(pass)
			}
		}

		// Transparent clear glass headlamps + 4 round warm-white running lights (exact r32.js)!
		if !cs.inside && len(headlampIndices) > 0 {
			idx := headlampIndices[0]
			_ = r.headlampMat.SetMat4("model", chassis.Mul(r.carModel.parts[idx].local))
			_ = r.headlampMat.Sync(dev)
			pass.SetPipeline(r.headlampMat.Pipeline())
			pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
			r.headlampMat.Bind(pass)
			for _, hIdx := range headlampIndices {
				r.carMeshes[hIdx].Draw(pass)
			}
		}

		// Four iconic R32 additive radial red brake halos in a single batched mesh draw!
		if cs.braking && !cs.inside && r.haloQuadsMesh.Valid() {
			_ = r.haloMat.SetMat4("model", chassis)
			_ = r.haloMat.Sync(dev)
			pass.SetPipeline(r.haloMat.Pipeline())
			pass.SetBindGroup(render3d.CameraGroup, r.cam.BindGroup())
			r.haloMat.Bind(pass)
			r.haloQuadsMesh.Draw(pass)
		}
	}

	pass.End()
	frame.Submit()
}
