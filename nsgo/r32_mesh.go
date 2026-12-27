package main

import (
	_ "embed"
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

//go:embed assets/nissan_r32_gtr_clean.glb
var r32GLB []byte

// modelPart holds one sub-mesh of the loaded Nissan Skyline R32 GT-R GLB,
// tagged so wheels spin/steer, brake lights brighten, and cabin glass hides in cockpit view.
type modelPart struct {
	mesh     render3d.Mesh
	local    math3d.Mat4
	material render3d.PBRMaterial
	isWheel  bool
	isFront  bool
	wheelCtr math3d.Vec3
	isBrake  bool
	isGlass  bool
	isLamp   bool
	baseMat  render3d.PBRMaterial
	brakeMat render3d.PBRMaterial
}

func loadR32Model() ([]modelPart, error) {
	doc, err := gltf.Load(r32GLB, nil)
	if err != nil {
		return nil, fmt.Errorf("load R32 GLB: %w", err)
	}

	turn := math3d.TRS(
		math3d.Vec3{},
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
		name := n.Name
		isWheel := strings.HasPrefix(name, "wheel_")
		isFront := strings.HasPrefix(name, "wheel_F")

		for _, prim := range doc.Meshes[n.Mesh].Primitives {
			if prim.Mode != gltf.ModeTriangles || len(prim.Positions) == 0 {
				continue
			}
			var sum math3d.Vec3
			for _, p := range prim.Positions {
				wp := m.TransformPoint(p)
				sum = sum.Add(wp)
				if wp.Y < minY {
					minY = wp.Y
				}
			}
			ctr := sum.Scale(1.0 / float32(len(prim.Positions)))

			matName := ""
			mat := render3d.PBRMaterial{
				BaseColor: math3d.Vec3{X: 0.9, Y: 0.91, Z: 0.92},
				Roughness: 0.32,
			}
			var isBrake, isGlass, isLamp bool
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				gm := doc.Materials[prim.Material]
				matName = gm.Name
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
				if matName == "red glass" || matName == "dark red glass" {
					isBrake = true
				}
				if matName == "headlamp_lens" {
					isLamp = true
					// Soft round daytime running light warmth.
					mat.Emissive = math3d.Vec3{X: 0.85, Y: 0.82, Z: 0.72}
				}
				if matName == "cabin_glass" || gm.AlphaMode == gltf.AlphaBlend || gm.BaseColorFactor.W < 0.99 {
					isGlass = true
					mat.BaseColor = math3d.Vec3{X: 0.06, Y: 0.1, Z: 0.14}
					mat.Roughness = 0.08
					mat.Metallic = 0.25
				}
			}
			brakeMat := mat
			if isBrake {
				brakeMat.Emissive = math3d.Vec3{X: 2.8, Y: 0.08, Z: 0.02}
				brakeMat.BaseColor = math3d.Vec3{X: 1.0, Y: 0.18, Z: 0.12}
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
				baseMat:  mat,
				brakeMat: brakeMat,
				isWheel:  isWheel,
				isFront:  isFront,
				wheelCtr: ctr,
				isBrake:  isBrake,
				isGlass:  isGlass,
				isLamp:   isLamp,
			})
		}
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("load R32 GLB: no triangle primitives found")
	}

	groundShift := math3d.Mat4Identity()
	if !math.IsInf(float64(minY), 0) && !math.IsNaN(float64(minY)) {
		groundShift = math3d.Translate(math3d.Vec3{Y: -minY})
	}
	for i := range parts {
		parts[i].local = groundShift.Mul(parts[i].local)
		parts[i].wheelCtr = groundShift.TransformPoint(parts[i].wheelCtr)
	}
	return parts, nil
}
