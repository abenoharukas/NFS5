package main

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/physics3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// coastWorld holds the batched vertex-colored scene geometry and its matching road collider.
type coastWorld struct {
	mesh     render3d.ColoredMesh
	seaMesh  render3d.ColoredMesh
	collider *physics3d.TriMeshCollider
}

type colorBuilder struct {
	pos  []math3d.Vec3
	norm []math3d.Vec3
	col  []math3d.Vec4
	idx  []uint32
}

func hexCol(hex uint32, mul float32) math3d.Vec4 {
	r := float32((hex>>16)&0xFF) / 255.0
	g := float32((hex>>8)&0xFF) / 255.0
	b := float32(hex&0xFF) / 255.0
	// Approximate sRGB -> linear for PBR shading.
	lin := func(c float32) float32 {
		v := float32(math.Pow(float64(c), 2.2)) * mul
		if v > 1 {
			return 1
		}
		return v
	}
	return math3d.Vec4{X: lin(r), Y: lin(g), Z: lin(b), W: 1}
}

func (cb *colorBuilder) tri(a, b, c math3d.Vec3, col math3d.Vec4) {
	n := b.Sub(a).Cross(c.Sub(a)).Norm()
	if n.LenSq() < 1e-6 {
		n = math3d.Vec3Up()
	}
	base := uint32(len(cb.pos))
	cb.pos = append(cb.pos, a, b, c)
	cb.norm = append(cb.norm, n, n, n)
	cb.col = append(cb.col, col, col, col)
	cb.idx = append(cb.idx, base, base+1, base+2)
}

func (cb *colorBuilder) quad(a, b, c, d math3d.Vec3, col math3d.Vec4) {
	cb.tri(a, b, c, col)
	cb.tri(c, d, a, col)
}

func (cb *colorBuilder) box(center, size math3d.Vec3, col math3d.Vec4) {
	hx, hy, hz := size.X*0.5, size.Y*0.5, size.Z*0.5
	x0, x1 := center.X-hx, center.X+hx
	y0, y1 := center.Y-hy, center.Y+hy
	z0, z1 := center.Z-hz, center.Z+hz
	v := [8]math3d.Vec3{
		{X: x0, Y: y0, Z: z0}, {X: x1, Y: y0, Z: z0},
		{X: x1, Y: y1, Z: z0}, {X: x0, Y: y1, Z: z0},
		{X: x0, Y: y0, Z: z1}, {X: x1, Y: y0, Z: z1},
		{X: x1, Y: y1, Z: z1}, {X: x0, Y: y1, Z: z1},
	}
	// +Y, -Y, +X, -X, +Z, -Z
	cb.quad(v[3], v[2], v[6], v[7], col)
	cb.quad(v[4], v[5], v[1], v[0], col)
	cb.quad(v[1], v[5], v[6], v[2], col)
	cb.quad(v[4], v[0], v[3], v[7], col)
	cb.quad(v[5], v[4], v[7], v[6], col)
	cb.quad(v[0], v[1], v[2], v[3], col)
}

func (cb *colorBuilder) pyramid(baseCenter math3d.Vec3, radius, height float32, sides int, col math3d.Vec4) {
	apex := baseCenter.Add(math3d.Vec3{Y: height})
	step := float64(2*math.Pi) / float64(sides)
	for i := 0; i < sides; i++ {
		a0 := float64(i) * step
		a1 := float64(i+1) * step
		p0 := baseCenter.Add(math3d.Vec3{X: radius * float32(math.Cos(a0)), Z: radius * float32(math.Sin(a0))})
		p1 := baseCenter.Add(math3d.Vec3{X: radius * float32(math.Cos(a1)), Z: radius * float32(math.Sin(a1))})
		cb.tri(p0, apex, p1, col)
	}
}

func (cb *colorBuilder) build() render3d.ColoredMesh {
	return render3d.ColoredMesh{
		Positions: cb.pos,
		Normals:   cb.norm,
		Colors:    cb.col,
		Indices:   cb.idx,
	}
}

// lcg matches the fixed seed 993 used in coast.js for deterministic scatter.
type lcg struct{ s uint32 }

func (r *lcg) next() float64 {
	r.s = r.s*1664525 + 1013904223
	return float64(r.s) / 4294967296.0
}

// buildCoast constructs the Côte d’Azur road, terrain cross-sections, guardrails,
// pine/cypress forests, fishing village houses, cargo ship, sailboats, sea plane,
// and matching TriMeshCollider for physics3d.
func buildCoast() *coastWorld {
	var cb, sea colorBuilder
	var colVerts []physics3d.Vec3
	var colIdx []uint32
	rng := lcg{s: 993}

	const step = 4.0
	const roadHalf = 5.0
	const shoulderHalf = 11.0

	addRoadTri := func(a, b, c math3d.Vec3) {
		base := uint32(len(colVerts))
		colVerts = append(colVerts,
			physics3d.Vec3{X: a.X, Y: a.Y, Z: a.Z},
			physics3d.Vec3{X: b.X, Y: b.Y, Z: b.Z},
			physics3d.Vec3{X: c.X, Y: c.Y, Z: c.Z},
		)
		colIdx = append(colIdx, base, base+1, base+2)
	}

	strip := func(s0, s1 float64, left, right, h float64, col math3d.Vec4) {
		p := func(s, k float64) math3d.Vec3 {
			return math3d.Vec3{X: float32(routeX(s) + k), Y: float32(routeY(s) + h), Z: float32(-s)}
		}
		cb.quad(p(s0, left), p(s0, right), p(s1, right), p(s1, left), col)
	}

	// Road surface, lane markings, guardrails, and exact physics collider.
	var prevRow [10]math3d.Vec3
	hasPrev := false
	for s := routeStart - 160; s <= routeEnd+320; s += step {
		rx, ry, z := routeX(s), routeY(s), -s
		bay := routeBay(s)
		land := routeInland(s)
		field := smoothstep(1160, 1260, s) - smoothstep(1860, 1960, s)
		hill := land * (1 - field)
		r := 1 - bay

		if s < routeEnd+320 {
			mul := float32(0.96 + 0.06*rng.next())
			strip(s, s+step, -roadHalf, roadHalf, 0, hexCol(0x5c626a, mul))
			lineCol := hexCol(0xfff0d4, 1.0)
			strip(s, s+step, -4.48, -4.34, 0.03, lineCol)
			strip(s, s+step, 4.34, 4.48, 0.03, lineCol)
			if int(math.Round(s))%12 == 0 {
				strip(s, s+step, -0.09, 0.09, 0.035, lineCol)
			}

			// Exact physics ribbon covering asphalt + flat shoulders so wheels stay smooth.
			p := func(ss, k float64) math3d.Vec3 {
				return math3d.Vec3{X: float32(routeX(ss) + k), Y: float32(routeY(ss)), Z: float32(-ss)}
			}
			a, b := p(s, -shoulderHalf), p(s, shoulderHalf)
			c, d := p(s+step, shoulderHalf), p(s+step, -shoulderHalf)
			addRoadTri(a, b, c)
			addRoadTri(c, d, a)

			// Coastal guardrails & stone parapets.
			m := s + step*0.5
			if m > -310 && m < 244 {
				// Steel sea-side guardrail along cargo-ship bay.
				p0 := math3d.Vec3{X: float32(routeX(s) + 5.0), Y: float32(routeY(s) + 0.55), Z: float32(-s)}
				p1 := math3d.Vec3{X: float32(routeX(s+step) + 5.0), Y: float32(routeY(s+step) + 0.55), Z: float32(-(s + step))}
				cb.box(p0.Add(p1).Scale(0.5), math3d.Vec3{X: 0.16, Y: 0.34, Z: float32(step + 0.1)}, hexCol(0xc7c0b4, 1))
				if int(math.Round(s))%8 == 0 {
					cb.box(p0.Sub(math3d.Vec3{Y: 0.2}), math3d.Vec3{X: 0.18, Y: 0.72, Z: 0.18}, hexCol(0x4b505b, 1))
				}
			} else if routeBay(m) < 0.98 && routeInland(m) < 0.6 {
				// Low Mediterranean stone parapet wall.
				strip(s, s+step, 4.92, 5.45, 0.72, hexCol(0xe8cfa9, 1))
				wall0 := math3d.Vec3{X: float32(routeX(s) + 4.92), Y: float32(routeY(s)), Z: float32(-s)}
				wall1 := math3d.Vec3{X: float32(routeX(s+step) + 4.92), Y: float32(routeY(s+step)), Z: float32(-(s + step))}
				cb.quad(wall0, wall1, wall1.Add(math3d.Vec3{Y: 0.72}), wall0.Add(math3d.Vec3{Y: 0.72}), hexCol(0xd4b38c, 1))
				if int(math.Round(s))%16 == 0 {
					cb.box(wall0.Add(math3d.Vec3{X: 0.1, Y: 0.96}), math3d.Vec3{X: 0.22, Y: 0.5, Z: 0.24}, hexCol(0xf2e8db, 1))
				}
			}
		}

		// Terrain cross-sections from left ridge to right slope / sea drop.
		crest := rng.next() * 4
		rowOffsets := [10][2]float64{
			{-135, 58 + 12*math.Sin(s/67) + crest},
			{-70, 34 + 10*math.Sin(s/42)},
			{-28, 13 + 3*math.Sin(s/14)},
			{-13, (6.5 - 3.5*hill + 1.4*math.Sin(s/8)) * r},
			{-shoulderHalf, -0.05},
			{-roadHalf, -0.04},
			{roadHalf, -0.04},
			{6 + 9*bay, -0.08},
			{24, (-ry-1)*(1-land) + hill*6.5},
			{72, (-ry-4)*(1-land) + land*(20+7*math.Sin(s/60))},
		}
		var cur [10]math3d.Vec3
		for i, off := range rowOffsets {
			cur[i] = math3d.Vec3{X: float32(rx + off[0]), Y: float32(ry + off[1]), Z: float32(z)}
		}
		if hasPrev {
			var palette [9]uint32
			if land > 0.5 {
				palette = [9]uint32{0x477646, 0x628c42, 0x7da63d, 0x8fb53a, 0x6c8a47, 0x6c8a47, 0x99b842, 0x81ab39, 0x527d42}
			} else if s > 2180 && s < 3150 {
				// Red cliffs coastal section.
				palette = [9]uint32{0x7f3d2b, 0x9e4931, 0xb56845, 0xc49574, 0xc2aa86, 0xc2aa86, 0xc29e7e, 0x9e4931, 0x7c3926}
			} else {
				palette = [9]uint32{0x546c64, 0x70805a, 0x8d8858, 0xc3a87e, 0xb8a381, 0xb8a381, 0xe2c598, 0xb89272, 0x937e6a}
			}
			for i := 0; i < 9; i++ {
				if i == 5 {
					continue // Covered by asphalt road strip.
				}
				c := hexCol(palette[i], float32(0.95+0.08*rng.next()))
				cb.quad(prevRow[i], prevRow[i+1], cur[i+1], cur[i], c)
			}
		}
		prevRow = cur
		hasPrev = true

		// Scatter pine & cypress trees along inland forests and hillsides.
		if int(math.Round(s))%16 == 0 {
			for _, side := range []float64{-1, 1} {
				if side > 0 && land < 0.45 {
					continue
				}
				if rng.next() > 0.72 {
					continue
				}
				dist := 10.5 + rng.next()*16
				if side < 0 {
					dist = 9.0 + rng.next()*20
				}
				tx := float32(rx + side*dist)
				tz := float32(z + (rng.next()-0.5)*6)
				ty := float32(ry + 1.5*r + rng.next()*2.2)
				if side > 0 && land > 0.5 {
					ty = float32(ry + 0.5 + (dist-10)*0.22)
				}
				h := float32(6.5 + rng.next()*5.5)
				trunkCol := hexCol(0x4a3525, 1)
				leafHex := uint32(0x2f5a38)
				if rng.next() > 0.5 {
					leafHex = 0x3b6e3f
				}
				leafCol := hexCol(leafHex, float32(0.9+0.18*rng.next()))
				// Trunk + layered tapered pine crown.
				cb.box(math3d.Vec3{X: tx, Y: ty + h*0.26, Z: tz}, math3d.Vec3{X: 0.45, Y: h * 0.52, Z: 0.45}, trunkCol)
				cb.pyramid(math3d.Vec3{X: tx, Y: ty + h*0.35, Z: tz}, 2.7, h*0.52, 6, leafCol)
				cb.pyramid(math3d.Vec3{X: tx, Y: ty + h*0.62, Z: tz}, 2.0, h*0.46, 6, hexCol(0x4a8248, 1))
			}
		}

		// Coastal fishing village houses near station 300–520.
		if s > 270 && s < 530 && int(math.Round(s))%20 == 0 {
			hx := float32(rx - 15 - rng.next()*8)
			hz := float32(z)
			hy := float32(ry)
			hw := float32(8.5 + rng.next()*4)
			hh := float32(9.5 + rng.next()*5.5)
			hd := float32(10 + rng.next()*3)
			wallColors := []uint32{0xead8b5, 0xe4b898, 0xf0e5c8, 0xdba988}
			wall := hexCol(wallColors[int(rng.next()*float64(len(wallColors)))], 1)
			cb.box(math3d.Vec3{X: hx, Y: hy + hh*0.5, Z: hz}, math3d.Vec3{X: hw, Y: hh, Z: hd}, wall)
			// Terracotta roof.
			cb.pyramid(math3d.Vec3{X: hx, Y: hy + hh, Z: hz}, hw*0.76, 2.8, 4, hexCol(0xb8583c, 1))
			// Dark shuttered window accents facing the road.
			for floor := 0; floor < 2; floor++ {
				wy := hy + 3.2 + float32(floor)*3.4
				for w := -1; w <= 1; w++ {
					cb.box(math3d.Vec3{X: hx + hw*0.51, Y: wy, Z: hz + float32(w)*2.6}, math3d.Vec3{X: 0.12, Y: 1.4, Z: 1.1}, hexCol(0x2d5852, 1))
				}
			}
		}
	}

	// Mediterranean cargo ship anchored off the bay (visible around station -160).
	shipX, shipY, shipZ := float32(routeX(-40)+95), float32(0.0), float32(18)
	cb.box(math3d.Vec3{X: shipX, Y: shipY + 5, Z: shipZ}, math3d.Vec3{X: 16, Y: 10, Z: 82}, hexCol(0x3a4854, 1))
	cb.box(math3d.Vec3{X: shipX, Y: shipY + 10.6, Z: shipZ}, math3d.Vec3{X: 16.4, Y: 1.2, Z: 83}, hexCol(0x8c4034, 1))
	// Aft bridge superstructure + funnel.
	cb.box(math3d.Vec3{X: shipX, Y: shipY + 16, Z: shipZ + 28}, math3d.Vec3{X: 12, Y: 11, Z: 14}, hexCol(0xe8e4dc, 1))
	cb.box(math3d.Vec3{X: shipX, Y: shipY + 24, Z: shipZ + 30}, math3d.Vec3{X: 3.4, Y: 6, Z: 4.5}, hexCol(0xc7523a, 1))
	// Two deck cranes.
	for _, cz := range []float32{-14, 6} {
		cb.box(math3d.Vec3{X: shipX, Y: shipY + 16, Z: shipZ + cz}, math3d.Vec3{X: 1.6, Y: 12, Z: 1.6}, hexCol(0xd4b96a, 1))
		cb.box(math3d.Vec3{X: shipX + 4, Y: shipY + 21.5, Z: shipZ + cz}, math3d.Vec3{X: 11, Y: 1.2, Z: 1.2}, hexCol(0xd4b96a, 1))
	}

	// Sailboats dotted along the sea.
	for i := 0; i < 14; i++ {
		s := -1800 + float64(i)*420
		if routeInland(s) > 0.35 {
			continue
		}
		bx := float32(routeX(s) + 55 + rng.next()*190)
		bz := float32(-s + (rng.next()-0.5)*140)
		cb.box(math3d.Vec3{X: bx, Y: 0.9, Z: bz}, math3d.Vec3{X: 3.2, Y: 1.6, Z: 10}, hexCol(0xf3eee6, 1))
		cb.pyramid(math3d.Vec3{X: bx, Y: 1.8, Z: bz}, 2.2, 13.5, 3, hexCol(0xffffff, 1))
	}

	// Flat Mediterranean sea plane at y = 0.
	seaCol := hexCol(0x3a84a8, 1)
	sea.quad(
		math3d.Vec3{X: -600, Y: 0, Z: 4600},
		math3d.Vec3{X: 1600, Y: 0, Z: 4600},
		math3d.Vec3{X: 1600, Y: 0, Z: -5000},
		math3d.Vec3{X: -600, Y: 0, Z: -5000},
		seaCol,
	)

	// Start and finish arches.
	for _, s := range []float64{routeStart + 4, routeEnd - 20} {
		p := routePos(s)
		t := routeTangent(s)
		right := t.Cross(math3d.Vec3Up()).Norm()
		cb.box(p.Sub(right.Scale(6)).Add(math3d.Vec3{Y: 2.5}), math3d.Vec3{X: 0.55, Y: 5, Z: 0.55}, hexCol(0xf4efe6, 1))
		cb.box(p.Add(right.Scale(6)).Add(math3d.Vec3{Y: 2.5}), math3d.Vec3{X: 0.55, Y: 5, Z: 0.55}, hexCol(0xf4efe6, 1))
		cb.box(p.Add(math3d.Vec3{Y: 5.0}), math3d.Vec3{X: 12.6, Y: 0.75, Z: 0.55}, hexCol(0xe66248, 1))
	}

	return &coastWorld{
		mesh:     cb.build(),
		seaMesh:  sea.build(),
		collider: physics3d.NewTriMeshCollider(colVerts, colIdx),
	}
}
