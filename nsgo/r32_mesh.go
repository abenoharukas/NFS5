package main

import (
	_ "embed"
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

//go:embed assets/nissan_r32_gtr_clean.glb
var r32GLB []byte

// modelPart holds one sub-mesh of the loaded Nissan Skyline R32 GT-R GLB,
// accurately tagged by material & node name so brake lights, turn signals,
// headlamps, license plate texture, cabin glass, and all 4 wheels work 1:1 with r32.js!
type modelPart struct {
	mesh       render3d.Mesh
	local      math3d.Mat4
	material   render3d.PBRMaterial
	baseMat    render3d.PBRMaterial
	brakeMat   render3d.PBRMaterial
	isWheel    bool
	isFront    bool
	wheelCtr   math3d.Vec3
	isBrake    bool
	isGlass    bool
	isHeadlamp bool
	isPlate    bool
}

type r32ModelData struct {
	parts    []modelPart
	plateImg image.Image
}

func loadR32Model() (*r32ModelData, error) {
	doc, err := gltf.Load(r32GLB, nil)
	if err != nil {
		return nil, fmt.Errorf("load R32 GLB: %w", err)
	}

	// Decode the embedded Japanese license plate texture ("品川 33 / ぬ 32-90").
	var plateImg image.Image
	if len(doc.Images) > 0 {
		if img, err := doc.DecodeImage(0); err == nil {
			plateImg = img
		}
	}

	// Turn the model 180° around Y so its nose points along local -Z (vehicle3d forward).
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
			var isBrake, isGlass, isHeadlamp, isPlate bool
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

				switch matName {
				case "car paint":
					// Balanced Nissan 326 Crystal White so sunlit hood & bumper curves never clip to flat #FFFFFF.
					mat.BaseColor = math3d.Vec3{X: 0.76, Y: 0.775, Z: 0.79}
					mat.Roughness = 0.28
					mat.Metallic = 0.04
				case "cabin_glass":
					isGlass = true
					mat.BaseColor = math3d.Vec3{X: 0.05, Y: 0.08, Z: 0.11}
					mat.Roughness = 0.06
					mat.Metallic = 0.22
				case "red glass":
					isBrake = true
					mat.BaseColor = math3d.Vec3{X: 0.68, Y: 0.014, Z: 0.014}
					mat.Emissive = math3d.Vec3{X: 0.18, Y: 0.004, Z: 0.004}
					mat.Roughness = 0.14
				case "dark red glass":
					isBrake = true
					mat.BaseColor = math3d.Vec3{X: 0.42, Y: 0.009, Z: 0.009}
					mat.Emissive = math3d.Vec3{X: 0.11, Y: 0.002, Z: 0.002}
					mat.Roughness = 0.16
				case "orange glass":
					mat.BaseColor = math3d.Vec3{X: 0.85, Y: 0.24, Z: 0.01}
					mat.Emissive = math3d.Vec3{X: 0.06, Y: 0.015, Z: 0.0}
					mat.Roughness = 0.18
				case "headlamp_lens":
					isHeadlamp = true
				case "numberplate.001":
					isPlate = true
					mat.BaseColor = math3d.Vec3{X: 0.90, Y: 0.90, Z: 0.88}
					mat.Roughness = 0.45
				}
			}

			// Exact r32.js:51-53 glowing brake light materials!
			brakeMat := mat
			if matName == "red glass" {
				brakeMat.BaseColor = math3d.Vec3{X: 1.0, Y: 0.16, Z: 0.08}
				brakeMat.Emissive = math3d.Vec3{X: 3.6, Y: 0.24, Z: 0.08}
			} else if matName == "dark red glass" {
				brakeMat.BaseColor = math3d.Vec3{X: 1.0, Y: 0.05, Z: 0.02}
				brakeMat.Emissive = math3d.Vec3{X: 4.0, Y: 0.08, Z: 0.03}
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
				local:      m,
				material:   mat,
				baseMat:    mat,
				brakeMat:   brakeMat,
				isWheel:    isWheel,
				isFront:    isFront,
				wheelCtr:   ctr,
				isBrake:    isBrake,
				isGlass:    isGlass,
				isHeadlamp: isHeadlamp,
				isPlate:    isPlate,
			})
		}
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("load R32 GLB: no triangle primitives found")
	}

	// Keep original unshifted mesh positions in part.mesh for headlamp_lens (so in.pos.xy * 32767 matches r32.js!),
	// while folding groundShift + turn + WorldMatrix into part.local!
	groundShift := math3d.Mat4Identity()
	if !math.IsInf(float64(minY), 0) && !math.IsNaN(float64(minY)) {
		groundShift = math3d.Translate(math3d.Vec3{Y: -minY})
	}
	for i := range parts {
		parts[i].local = groundShift.Mul(parts[i].local)
		parts[i].wheelCtr = groundShift.TransformPoint(parts[i].wheelCtr)
	}
	return &r32ModelData{parts: parts, plateImg: plateImg}, nil
}
