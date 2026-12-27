package main

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// Exact 1:1 port of meadow.js:
// - grass prototype: 70 tapered grass blades (#54742c root -> #cbe053 / #88b542 tips)
// - flower prototype: 70 grass blades + 9 five-petal golden wildflowers (#ffac19 -> #ffea50)
// - instanced across sunlit inland verge triangles via InstancedAttributeBuffer!

type meadowData struct {
	grassProto  render3d.ColoredMesh
	flowerProto render3d.ColoredMesh
	grassInsts  []math3d.Mat4
	flowerInsts []math3d.Mat4
}

func newMeadowData() *meadowData {
	rng := lcg{s: 731}
	var pos, norm []math3d.Vec3
	var col []math3d.Vec4
	var idx []uint32

	addTri := func(a, b, c math3d.Vec3, baseC, tipC math3d.Vec4) {
		i0 := uint32(len(pos))
		pos = append(pos, a, b, c)
		norm = append(norm, math3d.Vec3Up(), math3d.Vec3Up(), math3d.Vec3Up())
		col = append(col, baseC, baseC, tipC)
		idx = append(idx, i0, i0+1, i0+2)
	}

	root := hexCol(0x54742c, 1)
	tipBright := hexCol(0xcbe053, 1)
	tipMid := hexCol(0x88b542, 1)
	for i := 0; i < 70; i++ {
		x := float32(rng.next() - 0.5)
		z := float32(rng.next() - 0.5)
		h := float32(0.15 + 0.32*rng.next())
		a := rng.next() * 6.28
		dx := float32(0.028 * math.Cos(a))
		dz := float32(0.028 * math.Sin(a))
		tip := tipMid
		if rng.next() < 0.6 {
			tip = tipBright
		}
		addTri(
			math3d.Vec3{X: x - dx, Y: -0.08, Z: z - dz},
			math3d.Vec3{X: x + dx, Y: -0.08, Z: z + dz},
			math3d.Vec3{X: x + float32(0.19*rng.next()), Y: h, Z: z + float32(0.17*rng.next())},
			root, tip,
		)
	}
	grass := render3d.ColoredMesh{
		Positions: append([]math3d.Vec3(nil), pos...),
		Normals:   append([]math3d.Vec3(nil), norm...),
		Colors:    append([]math3d.Vec4(nil), col...),
		Indices:   append([]uint32(nil), idx...),
	}

	gold := hexCol(0xffac19, 1)
	yellow := hexCol(0xffea50, 1)
	for i := 0; i < 9; i++ {
		x := float32(rng.next() - 0.5)
		z := float32(rng.next() - 0.5)
		h := float32(0.33 + 0.24*rng.next())
		p := math3d.Vec3{X: x, Y: h, Z: z}
		addTri(math3d.Vec3{X: x - 0.014, Y: 0, Z: z}, math3d.Vec3{X: x + 0.014, Y: 0, Z: z}, p, root, root)
		for k := 0; k < 5; k++ {
			a := 1.257 * float64(k)
			tipAt := func(t float64) math3d.Vec3 {
				return math3d.Vec3{
					X: x + float32(0.073*math.Cos(t)),
					Y: h + float32(0.044+0.036*math.Sin(t)),
					Z: z + float32(0.073*math.Sin(t)),
				}
			}
			addTri(p, tipAt(a-0.58), tipAt(a+0.58), gold, yellow)
		}
	}
	flowers := render3d.ColoredMesh{
		Positions: pos,
		Normals:   norm,
		Colors:    col,
		Indices:   idx,
	}
	return &meadowData{grassProto: grass, flowerProto: flowers}
}

func (m *meadowData) bank(rng *lcg, a, b, c, d math3d.Vec3, count, strip int) {
	minU, maxU := 0.04, 0.96
	if strip == 7 {
		minU = 0.54
	}
	if strip == 5 {
		maxU = 0.73
	}
	for i := 0; i < count; i++ {
		u := float32(minU + (maxU-minU)*rng.next())
		v := float32(rng.next())
		var pt math3d.Vec3
		if u >= v {
			pt = a.Scale(1 - u).Add(b.Scale(u - v)).Add(c.Scale(v))
		} else {
			pt = a.Scale(1 - v).Add(c.Scale(u)).Add(d.Scale(v - u))
		}
		patch := math.Sin(float64(pt.Z)*0.51+float64(pt.X)*0.71) + math.Sin(float64(pt.X)*1.7-float64(pt.Z)*0.8)
		yaw := float32(rng.next() * 6.28)
		sy := float32(0.68 + 0.54*rng.next() + 0.12*patch)
		mat := math3d.TRS(pt, math3d.QuatFromAxisAngle(math3d.Vec3Up(), yaw), math3d.Vec3{X: 1, Y: sy, Z: 1})
		if patch > 0.64 && rng.next() < 0.6 {
			m.flowerInsts = append(m.flowerInsts, mat)
		} else {
			m.grassInsts = append(m.grassInsts, mat)
		}
	}
}
