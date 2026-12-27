package main

import (
	_ "embed"
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

//go:embed assets/nissan_r32_gtr_clean.glb
var r32GLB []byte

// modelPart holds one sub-mesh of the loaded Nissan Skyline R32 GT-R GLB.
type modelPart struct {
	mesh     render3d.Mesh
	local    math3d.Mat4
	material render3d.PBRMaterial
}

// loadR32Model parses the embedded nissan_r32_gtr_clean.glb directly with pkg/gltf
// and converts each triangle primitive into a render3d.Mesh + PBRMaterial.
func loadR32Model() ([]modelPart, error) {
	doc, err := gltf.Load(r32GLB, nil)
	if err != nil {
		return nil, fmt.Errorf("load R32 GLB: %w", err)
	}

	// Turn the model 180° around Y so its nose points along local -Z (vehicle3d forward).
	turn := math3d.TRS(
		math3d.Vec3{X: 0, Y: 0, Z: 0},
		math3d.QuatFromAxisAngle(math3d.Vec3Up(), math.Pi),
		math3d.Vec3One(),
	)

	var parts []modelPart
	minY := float32(math.Inf(1))
	for _, n := range doc.Nodes {
		if n.Mesh < 0 || n.Mesh >= len(doc.Meshes) {
			continue
		}
		m := turn.Mul(n.WorldMatrix)
		for _, prim := range doc.Meshes[n.Mesh].Primitives {
			if prim.Mode != gltf.ModeTriangles || len(prim.Positions) == 0 {
				continue
			}
			for _, p := range prim.Positions {
				wp := m.TransformPoint(p)
				if wp.Y < minY {
					minY = wp.Y
				}
			}
			mat := render3d.PBRMaterial{
				BaseColor: math3d.Vec3{X: 0.9, Y: 0.91, Z: 0.92},
				Roughness: 0.35,
			}
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				gm := doc.Materials[prim.Material]
				mat.BaseColor = math3d.Vec3{
					X: gm.BaseColorFactor.X,
					Y: gm.BaseColorFactor.Y,
					Z: gm.BaseColorFactor.Z,
				}
				mat.Metallic = gm.MetallicFactor
				mat.Roughness = gm.RoughnessFactor
				if gm.EmissiveFactor.X > 0 || gm.EmissiveFactor.Y > 0 || gm.EmissiveFactor.Z > 0 {
					mat.Emissive = gm.EmissiveFactor
				}
				if gm.AlphaMode == gltf.AlphaBlend || gm.BaseColorFactor.W < 0.99 {
					// Keep cabin glass dark & glossy while opaque in the main forward pass.
					mat.BaseColor = math3d.Vec3{X: 0.06, Y: 0.1, Z: 0.14}
					mat.Roughness = 0.08
					mat.Metallic = 0.25
				}
			}
			norms := prim.Normals
			if len(norms) != len(prim.Positions) {
				norms = make([]math3d.Vec3, len(prim.Positions))
				for i := range norms {
					norms[i] = math3d.Vec3Up()
				}
			}
			var uvs []math3d.Vec2
			if len(prim.TexCoords) > 0 {
				uvs = prim.TexCoords[0]
			}
			parts = append(parts, modelPart{
				mesh: render3d.Mesh{
					Positions: prim.Positions,
					Normals:   norms,
					UVs:       uvs,
					Indices:   prim.Indices,
				},
				local:    m,
				material: mat,
			})
		}
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("load R32 GLB: no triangle primitives found")
	}

	// Ground tires at local y = 0 relative to the chassis origin offset.
	groundShift := math3d.Mat4Identity()
	if !math.IsInf(float64(minY), 0) && !math.IsNaN(float64(minY)) {
		groundShift = math3d.Translate(math3d.Vec3{Y: -minY})
	}
	for i := range parts {
		parts[i].local = groundShift.Mul(parts[i].local)
	}
	return parts, nil
}
