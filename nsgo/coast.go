package main

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/physics3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// coastWorld holds the batched vertex-colored scene geometry, sky dome, sea, and road collider.
type coastWorld struct {
	mesh     render3d.ColoredMesh
	seaMesh  render3d.ColoredMesh
	skyMesh  render3d.ColoredMesh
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
	lin := func(c float32) float32 {
		v := float32(math.Pow(float64(c), 2.2)) * mul
		if v > 1 {
			return 1
		}
		if v < 0 {
			return 0
		}
		return v
	}
	return math3d.Vec4{X: lin(r), Y: lin(g), Z: lin(b), W: 1}
}

func lerpCol(a, b math3d.Vec4, t float32) math3d.Vec4 {
	return math3d.Vec4{
		X: a.X + (b.X-a.X)*t,
		Y: a.Y + (b.Y-a.Y)*t,
		Z: a.Z + (b.Z-a.Z)*t,
		W: 1,
	}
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

func (cb *colorBuilder) triGrad(a, b, c math3d.Vec3, ca, cbCol, cc math3d.Vec4) {
	n := b.Sub(a).Cross(c.Sub(a)).Norm()
	if n.LenSq() < 1e-6 {
		n = math3d.Vec3Up()
	}
	base := uint32(len(cb.pos))
	cb.pos = append(cb.pos, a, b, c)
	cb.norm = append(cb.norm, n, n, n)
	cb.col = append(cb.col, ca, cbCol, cc)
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
	cb.quad(v[3], v[2], v[6], v[7], col)
	cb.quad(v[4], v[5], v[1], v[0], col)
	cb.quad(v[1], v[5], v[6], v[2], col)
	cb.quad(v[4], v[0], v[3], v[7], col)
	cb.quad(v[5], v[4], v[7], v[6], col)
	cb.quad(v[0], v[1], v[2], v[3], col)
}

func (cb *colorBuilder) boxRotY(center, size math3d.Vec3, yaw float32, col math3d.Vec4) {
	q := math3d.QuatFromAxisAngle(math3d.Vec3Up(), yaw)
	hx, hy, hz := size.X*0.5, size.Y*0.5, size.Z*0.5
	corners := [8]math3d.Vec3{
		{X: -hx, Y: -hy, Z: -hz}, {X: hx, Y: -hy, Z: -hz},
		{X: hx, Y: hy, Z: -hz}, {X: -hx, Y: hy, Z: -hz},
		{X: -hx, Y: -hy, Z: hz}, {X: hx, Y: -hy, Z: hz},
		{X: hx, Y: hy, Z: hz}, {X: -hx, Y: hy, Z: hz},
	}
	var v [8]math3d.Vec3
	for i, c := range corners {
		v[i] = center.Add(q.RotateVec3(c))
	}
	cb.quad(v[3], v[2], v[6], v[7], col)
	cb.quad(v[4], v[5], v[1], v[0], col)
	cb.quad(v[1], v[5], v[6], v[2], col)
	cb.quad(v[4], v[0], v[3], v[7], col)
	cb.quad(v[5], v[4], v[7], v[6], col)
	cb.quad(v[0], v[1], v[2], v[3], col)
}

// blob adds an organic faceted ellipsoid cluster for painterly watercolor tree canopies.
func (cb *colorBuilder) blob(center, rad math3d.Vec3, shadeBase, shadeTop math3d.Vec4, phase float64) {
	const rings = 3
	const segs = 6
	var ringPts [rings + 1][segs]math3d.Vec3
	for r := 0; r <= rings; r++ {
		phi := -math.Pi*0.42 + float64(r)/float64(rings)*math.Pi*0.84
		cp := math.Cos(phi)
		sp := math.Sin(phi)
		for s := 0; s < segs; s++ {
			th := float64(s) / float64(segs) * 2 * math.Pi
			ct, st := math.Cos(th), math.Sin(th)
			jitter := 1.0 + 0.16*math.Sin(3*th+phase+2*phi)*math.Cos(2*phi-phase)
			ringPts[r][s] = center.Add(math3d.Vec3{
				X: float32(cp*ct*jitter) * rad.X,
				Y: float32(sp*jitter) * rad.Y,
				Z: float32(cp*st*jitter) * rad.Z,
			})
		}
	}
	for r := 0; r < rings; r++ {
		t0 := float32(r) / float32(rings)
		t1 := float32(r+1) / float32(rings)
		c0 := lerpCol(shadeBase, shadeTop, t0)
		c1 := lerpCol(shadeBase, shadeTop, t1)
		for s := 0; s < segs; s++ {
			sn := (s + 1) % segs
			cb.triGrad(ringPts[r][s], ringPts[r][sn], ringPts[r+1][sn], c0, c0, c1)
			cb.triGrad(ringPts[r+1][sn], ringPts[r+1][s], ringPts[r][s], c1, c1, c0)
		}
	}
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

// buildSkyDome constructs a sunlit Mediterranean sky gradient with soft cumulus cloud puffs.
func buildSkyDome() render3d.ColoredMesh {
	var cb colorBuilder
	const r = float32(1380)
	const rings = 12
	const segs = 28
	horizon := hexCol(0xdceef8, 1.0)
	midSky := hexCol(0x88c2ec, 1.0)
	zenith := hexCol(0x3a82c9, 1.0)
	cloudCol := hexCol(0xffffff, 1.0)

	var pts [rings + 1][segs]math3d.Vec3
	var cols [rings + 1][segs]math3d.Vec4
	for i := 0; i <= rings; i++ {
		el := -0.15 + float64(i)/float64(rings)*(math.Pi*0.5+0.15)
		ce, se := math.Cos(el), math.Sin(el)
		t := float32(math.Max(0, math.Min(1, se)))
		base := lerpCol(horizon, midSky, float32(math.Min(1, float64(t)*2.4)))
		if t > 0.35 {
			base = lerpCol(midSky, zenith, float32(math.Min(1, float64(t-0.35)/0.65)))
		}
		for j := 0; j < segs; j++ {
			az := float64(j) / float64(segs) * 2 * math.Pi
			pts[i][j] = math3d.Vec3{
				X: r * float32(ce*math.Cos(az)),
				Y: r * float32(se),
				Z: r * float32(ce*math.Sin(az)),
			}
			// Soft billowing procedural cloud bands across the mid-sky.
			c := math.Sin(az*3+0.7)*math.Cos(el*6-0.5) + 0.5*math.Sin(az*7-el*4)
			cloudAmt := float32(0)
			if el > 0.08 && el < 0.72 && c > 0.25 {
				cloudAmt = float32(math.Min(0.85, (c-0.25)*0.95))
			}
			cols[i][j] = lerpCol(base, cloudCol, cloudAmt)
		}
	}
	for i := 0; i < rings; i++ {
		for j := 0; j < segs; j++ {
			jn := (j + 1) % segs
			// Inward winding so the inside of the dome is visible.
			cb.triGrad(pts[i][j], pts[i+1][jn], pts[i][jn], cols[i][j], cols[i+1][jn], cols[i][jn])
			cb.triGrad(pts[i][j], pts[i+1][j], pts[i+1][jn], cols[i][j], cols[i+1][j], cols[i+1][jn])
		}
	}
	return cb.build()
}

type lcg struct{ s uint32 }

func (r *lcg) next() float64 {
	r.s = r.s*1664525 + 1013904223
	return float64(r.s) / 4294967296.0
}

// buildCoast constructs the high-detail Côte d’Azur road, terrain cross-sections,
// guardrails, stone parapets, limestone gallery arches, painterly multi-cluster pines,
// cypresses, shrubs, wildflower meadows, fishing village, cargo ship, sailboats, sea, and sky.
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

	// Painterly pine/fir, cypress, broadleaf tree, and shrub helpers.
	addFir := func(x, y, z, h float32) {
		trunk := hexCol(0x5b4437, 1.0)
		deep := hexCol(0x234434, 1.0)
		mid := hexCol(0x3a6443, 1.0)
		top := hexCol(0x6e8c45, 1.0)
		cb.box(math3d.Vec3{X: x, Y: y + h*0.36, Z: z}, math3d.Vec3{X: 0.42 + h*0.015, Y: h * 0.72, Z: 0.42 + h*0.015}, trunk)
		for i := 0; i < 6; i++ {
			t := float32(i) / 5.0
			ang := float64(i)*2.4 + rng.next()*0.4
			r := (1.0 - t*0.66) * (h * 0.30)
			bx := x + float32(math.Sin(ang))*r*0.28
			bz := z + float32(math.Cos(ang))*r*0.28
			by := y + h*(0.30+0.60*t)
			c0 := lerpCol(deep, mid, t*0.75)
			c1 := lerpCol(mid, top, t)
			cb.blob(math3d.Vec3{X: bx, Y: by, Z: bz}, math3d.Vec3{X: r * 1.15, Y: h * (0.14 - 0.04*t), Z: r * 1.15}, c0, c1, ang)
		}
		cb.blob(math3d.Vec3{X: x, Y: y + h*0.95, Z: z}, math3d.Vec3{X: h * 0.09, Y: h * 0.14, Z: h * 0.09}, mid, top, 1.2)
	}

	addCypress := func(x, y, z, h float32) {
		deep := hexCol(0x1f3b32, 1.0)
		top := hexCol(0x476b48, 1.0)
		cb.box(math3d.Vec3{X: x, Y: y + h*0.18, Z: z}, math3d.Vec3{X: 0.28, Y: h * 0.36, Z: 0.28}, hexCol(0x523c30, 1))
		for i := 0; i < 5; i++ {
			t := float32(i) / 4.0
			r := (0.10 - 0.055*t*t) * h
			cb.blob(math3d.Vec3{X: x, Y: y + h*(0.24+0.68*t), Z: z}, math3d.Vec3{X: r, Y: h * 0.17, Z: r}, deep, top, float64(i)*1.7)
		}
	}

	addMeadowTuft := func(x, y, z float32, flower bool) {
		root := hexCol(0x4f7228, 1.0)
		tip := hexCol(0xb8d44b, 1.0)
		if rng.next() > 0.55 {
			tip = hexCol(0x88b542, 1.0)
		}
		for b := 0; b < 3; b++ {
			a := rng.next() * math.Pi * 2
			dx := float32(math.Cos(a)) * 0.14
			dz := float32(math.Sin(a)) * 0.14
			h := float32(0.32 + rng.next()*0.38)
			p0 := math3d.Vec3{X: x - dx, Y: y - 0.05, Z: z - dz}
			p1 := math3d.Vec3{X: x + dx, Y: y - 0.05, Z: z + dz}
			p2 := math3d.Vec3{X: x + (float32(rng.next())-0.5)*0.22, Y: y + h, Z: z + (float32(rng.next())-0.5)*0.22}
			cb.triGrad(p0, p1, p2, root, root, tip)
		}
		if flower {
			fh := float32(0.45 + rng.next()*0.25)
			cb.box(math3d.Vec3{X: x, Y: y + fh, Z: z}, math3d.Vec3{X: 0.24, Y: 0.12, Z: 0.24}, hexCol(0xffe142, 1.0))
		}
	}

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
			mul := float32(0.95 + 0.07*rng.next())
			strip(s, s+step, -roadHalf, roadHalf, 0, hexCol(0x60666e, mul))
			// Subtle shoulder edges + crisp warm-white road markings.
			lineCol := hexCol(0xfff0d4, 1.0)
			strip(s, s+step, -4.48, -4.34, 0.032, lineCol)
			strip(s, s+step, 4.34, 4.48, 0.032, lineCol)
			if int(math.Round(s))%12 == 0 {
				strip(s, s+step, -0.09, 0.09, 0.036, lineCol)
			}

			// Exact physics ribbon matching road + shoulders.
			p := func(ss, k float64) math3d.Vec3 {
				return math3d.Vec3{X: float32(routeX(ss) + k), Y: float32(routeY(ss)), Z: float32(-ss)}
			}
			a, b := p(s, -shoulderHalf), p(s, shoulderHalf)
			c, d := p(s+step, shoulderHalf), p(s+step, -shoulderHalf)
			addRoadTri(a, b, c)
			addRoadTri(c, d, a)

			// Coastal guardrails (3-rail cargo bay) & Mediterranean stone parapets.
			m := s + step*0.5
			if m > -310 && m < 244 {
				p0 := math3d.Vec3{X: float32(routeX(s) + 5.0), Y: float32(routeY(s)), Z: float32(-s)}
				p1 := math3d.Vec3{X: float32(routeX(s+step) + 5.0), Y: float32(routeY(s+step)), Z: float32(-(s + step))}
				mid := p0.Add(p1).Scale(0.5)
				for _, rail := range []struct {
					h   float32
					col uint32
				}{{0.38, 0x62606e}, {0.56, 0xc7c0b4}, {0.74, 0x878797}} {
					cb.box(mid.Add(math3d.Vec3{Y: rail.h}), math3d.Vec3{X: 0.14, Y: 0.12, Z: float32(step + 0.1)}, hexCol(rail.col, 1))
				}
				if int(math.Round(s))%8 == 0 {
					cb.box(p0.Add(math3d.Vec3{Y: 0.40}), math3d.Vec3{X: 0.18, Y: 0.80, Z: 0.16}, hexCol(0x454b56, 1))
				}
			} else if routeBay(m) < 0.98 && routeInland(m) < 0.6 {
				strip(s, s+step, 4.92, 5.45, 0.72, hexCol(0xecd4ad, 1))
				wall0 := math3d.Vec3{X: float32(routeX(s) + 4.92), Y: float32(routeY(s)), Z: float32(-s)}
				wall1 := math3d.Vec3{X: float32(routeX(s+step) + 4.92), Y: float32(routeY(s+step)), Z: float32(-(s + step))}
				cb.quad(wall0, wall1, wall1.Add(math3d.Vec3{Y: 0.72}), wall0.Add(math3d.Vec3{Y: 0.72}), hexCol(0xd4b38c, 1))
				if int(math.Round(s))%16 == 0 {
					cb.box(wall0.Add(math3d.Vec3{X: 0.12, Y: 0.96}), math3d.Vec3{X: 0.24, Y: 0.50, Z: 0.24}, hexCol(0xf4ebe0, 1))
				}
			} else if int(math.Round(s))%12 == 0 && routeInland(m) < 0.6 {
				cb.box(math3d.Vec3{X: float32(rx + 5.05), Y: float32(ry + 0.42), Z: float32(z)}, math3d.Vec3{X: 0.22, Y: 0.86, Z: 0.22}, hexCol(0x283846, 1))
			}

			// Limestone gallery arches near station -2330 (山腰拱廊).
			if s > -2460 && s < -2200 {
				if int(math.Round(s))%16 == 0 {
					cb.box(math3d.Vec3{X: float32(rx + 5.8), Y: float32(ry + 3.6), Z: float32(z)}, math3d.Vec3{X: 1.5, Y: 7.4, Z: 3.2}, hexCol(0xd8ccb8, 1))
					cb.box(math3d.Vec3{X: float32(rx - 6.0), Y: float32(ry + 3.8), Z: float32(z)}, math3d.Vec3{X: 1.8, Y: 7.8, Z: 16.4}, hexCol(0xafa494, 1))
				}
				cb.box(math3d.Vec3{X: float32(rx), Y: float32(ry + 7.4), Z: float32(z + step*0.5)}, math3d.Vec3{X: 13.6, Y: 0.9, Z: float32(step + 0.2)}, hexCol(0xcbc0ae, 1))
			}
		}

		crest := rng.next() * 4
		rowOffsets := [10][2]float64{
			{-140, 62 + 14*math.Sin(s/67) + crest},
			{-72, 36 + 10*math.Sin(s/42)},
			{-29, 14 + 3*math.Sin(s/14)},
			{-13, (6.5 - 3.6*hill + 1.4*math.Sin(s/8)) * r},
			{-shoulderHalf, -0.05},
			{-roadHalf, -0.04},
			{roadHalf, -0.04},
			{6 + 9*bay, -0.08},
			{24, (-ry-1)*(1-land) + hill*6.5},
			{74, (-ry-4)*(1-land) + land*(22+7*math.Sin(s/60))},
		}
		var cur [10]math3d.Vec3
		for i, off := range rowOffsets {
			cur[i] = math3d.Vec3{X: float32(rx + off[0]), Y: float32(ry + off[1]), Z: float32(z)}
		}
		if hasPrev {
			var palette [9]uint32
			if land > 0.5 {
				palette = [9]uint32{0x477646, 0x669441, 0x80ac3c, 0x98b746, 0x749442, 0x749442, 0xa3c13a, 0x87ae37, 0x477646}
			} else if s > 2180 && s < 3150 {
				palette = [9]uint32{0x7f3d2b, 0x9e4931, 0xb56845, 0xc49574, 0xc2aa86, 0xc2aa86, 0xc29e7e, 0x9e4931, 0x7c3926}
			} else {
				palette = [9]uint32{0x546c64, 0x70805a, 0x8d8858, 0xc3a87e, 0xb8a381, 0xb8a381, 0xe2c598, 0xb89272, 0x937e6a}
			}
			for i := 0; i < 9; i++ {
				if i == 5 {
					continue
				}
				c := hexCol(palette[i], float32(0.95+0.07*rng.next()))
				cb.quad(prevRow[i], prevRow[i+1], cur[i+1], cur[i], c)
			}
		}
		prevRow = cur
		hasPrev = true

		// Wildflower meadow tufts along sunlit inland verges.
		if hill > 0.55 && int(math.Round(s))%4 == 0 {
			for k := 0; k < 4; k++ {
				side := -1.0
				if k >= 2 {
					side = 1.0
				}
				off := 6.0 + rng.next()*6.5
				tx := float32(rx + side*off)
				tz := float32(z + (rng.next()-0.5)*3.5)
				ty := float32(ry + 0.1 + (off-6.0)*0.12)
				addMeadowTuft(tx, ty, tz, rng.next() < 0.42)
			}
		}

		// Multi-cluster fir/pine forests, slender cypresses & roadside shrubs.
		if int(math.Round(s))%12 == 0 {
			for _, side := range []float64{-1, 1} {
				if side > 0 && land < 0.42 {
					continue
				}
				if rng.next() > 0.78 {
					continue
				}
				dist := 8.5 + rng.next()*16
				tx := float32(rx + side*dist)
				tz := float32(z + (rng.next()-0.5)*5)
				ty := float32(ry + 0.35 + (dist-8.5)*0.22)
				if land < 0.42 && side < 0 {
					ty = float32(ry + 1.8 + rng.next()*2.0)
				}
				h := float32(7.5 + rng.next()*6.5)
				if land > 0.45 {
					addFir(tx, ty, tz, h)
				} else if rng.next() < 0.48 {
					addCypress(tx, ty, tz, h*1.08)
				} else {
					addFir(tx, ty, tz, h*0.85)
				}
				// Low shrub near tree roots.
				if rng.next() < 0.55 {
					sx := tx - float32(side)*2.0
					cb.blob(math3d.Vec3{X: sx, Y: float32(ry) + 0.75, Z: tz + 1.2}, math3d.Vec3{X: 1.5, Y: 0.95, Z: 1.5}, hexCol(0x284e34, 1), hexCol(0x528044, 1), rng.next()*6)
				}
			}
		}

		// Fishing village houses with green shutters & terracotta roofs near station 270–530.
		if s > 270 && s < 530 && int(math.Round(s))%16 == 0 {
			hx := float32(rx - 14 - rng.next()*6)
			hz := float32(z)
			hy := float32(ry)
			hw := float32(8.5 + rng.next()*3.5)
			hh := float32(10.0 + rng.next()*5.5)
			hd := float32(10.5 + rng.next()*2.5)
			wallColors := []uint32{0xead8b5, 0xe4b898, 0xf2e8ce, 0xdba988}
			wall := hexCol(wallColors[int(rng.next()*float64(len(wallColors)))], 1)
			cb.box(math3d.Vec3{X: hx, Y: hy + hh*0.5, Z: hz}, math3d.Vec3{X: hw, Y: hh, Z: hd}, wall)
			// Eaves + terracotta hipped roof.
			cb.box(math3d.Vec3{X: hx, Y: hy + hh + 0.25, Z: hz}, math3d.Vec3{X: hw + 0.8, Y: 0.45, Z: hd + 0.8}, hexCol(0x9e4b34, 1))
			cb.pyramid(math3d.Vec3{X: hx, Y: hy + hh + 0.4, Z: hz}, hw*0.78, 2.9, 4, hexCol(0xb8583c, 1))
			// Green shutters & dark window panes on 3 floors facing the harbor road.
			for floor := 0; floor < 3; floor++ {
				wy := hy + 2.4 + float32(floor)*3.1
				if wy > hy+hh-1.4 {
					break
				}
				for w := -1; w <= 1; w++ {
					wz := hz + float32(w)*2.8
					cb.box(math3d.Vec3{X: hx + hw*0.51, Y: wy, Z: wz}, math3d.Vec3{X: 0.14, Y: 1.5, Z: 1.15}, hexCol(0x284046, 1))
					cb.box(math3d.Vec3{X: hx + hw*0.52, Y: wy, Z: wz - 0.78}, math3d.Vec3{X: 0.14, Y: 1.5, Z: 0.40}, hexCol(0x2a6658, 1))
					cb.box(math3d.Vec3{X: hx + hw*0.52, Y: wy, Z: wz + 0.78}, math3d.Vec3{X: 0.14, Y: 1.5, Z: 0.40}, hexCol(0x2a6658, 1))
				}
			}
		}
	}

	// Detailed Mediterranean cargo ship off the bay (clearly framed around station -160).
	shipX, shipZ := float32(routeX(-40)+92), float32(16)
	// Hull + high bow + red waterline.
	cb.box(math3d.Vec3{X: shipX, Y: 1.2, Z: shipZ}, math3d.Vec3{X: 16.5, Y: 2.4, Z: 84}, hexCol(0x8e3a32, 1))
	cb.box(math3d.Vec3{X: shipX, Y: 6.0, Z: shipZ}, math3d.Vec3{X: 16.8, Y: 8.2, Z: 86}, hexCol(0x3a4854, 1))
	cb.box(math3d.Vec3{X: shipX, Y: 10.6, Z: shipZ}, math3d.Vec3{X: 17.2, Y: 1.1, Z: 86}, hexCol(0x6e473b, 1))
	// Raised forecastle bow at north end (-Z).
	cb.box(math3d.Vec3{X: shipX, Y: 11.8, Z: shipZ - 35}, math3d.Vec3{X: 16.0, Y: 3.4, Z: 16}, hexCol(0x3a4854, 1))
	// Aft white superstructure bridge + dark window strips + orange funnel.
	cb.box(math3d.Vec3{X: shipX, Y: 15.8, Z: shipZ + 28}, math3d.Vec3{X: 13.0, Y: 10.5, Z: 15}, hexCol(0xeae6de, 1))
	cb.box(math3d.Vec3{X: shipX, Y: 22.0, Z: shipZ + 28}, math3d.Vec3{X: 15.2, Y: 2.8, Z: 8}, hexCol(0xf2efe8, 1))
	for _, wy := range []float32{14.2, 16.8, 19.2, 22.0} {
		cb.box(math3d.Vec3{X: shipX - 6.6, Y: wy, Z: shipZ + 28}, math3d.Vec3{X: 0.16, Y: 0.9, Z: 11.5}, hexCol(0x22303c, 1))
	}
	cb.box(math3d.Vec3{X: shipX, Y: 26.2, Z: shipZ + 30}, math3d.Vec3{X: 3.6, Y: 6.4, Z: 4.8}, hexCol(0xd45a3a, 1))
	cb.box(math3d.Vec3{X: shipX, Y: 29.8, Z: shipZ + 30}, math3d.Vec3{X: 3.7, Y: 1.1, Z: 4.9}, hexCol(0x252d36, 1))
	// Twin yellow gantry cranes with horizontal booms.
	for _, cz := range []float32{-15, 6} {
		cb.box(math3d.Vec3{X: shipX - 4.2, Y: 16.2, Z: shipZ + cz}, math3d.Vec3{X: 1.5, Y: 12.4, Z: 1.5}, hexCol(0xd9be72, 1))
		cb.box(math3d.Vec3{X: shipX + 4.2, Y: 16.2, Z: shipZ + cz}, math3d.Vec3{X: 1.5, Y: 12.4, Z: 1.5}, hexCol(0xd9be72, 1))
		cb.box(math3d.Vec3{X: shipX, Y: 22.0, Z: shipZ + cz}, math3d.Vec3{X: 13.0, Y: 1.4, Z: 1.5}, hexCol(0xe3c97c, 1))
		cb.box(math3d.Vec3{X: shipX, Y: 19.0, Z: shipZ + cz + 5.5}, math3d.Vec3{X: 1.1, Y: 0.9, Z: 11.0}, hexCol(0xd9be72, 1))
	}
	// Small red-white tender boat alongside the ship.
	cb.box(math3d.Vec3{X: shipX - 11.5, Y: 1.1, Z: shipZ + 12}, math3d.Vec3{X: 4.0, Y: 1.8, Z: 12}, hexCol(0xf0ebe3, 1))
	cb.box(math3d.Vec3{X: shipX - 11.5, Y: 2.6, Z: shipZ + 14}, math3d.Vec3{X: 3.2, Y: 1.6, Z: 4.5}, hexCol(0xb84836, 1))

	// Sailboats dotted across the Mediterranean bay.
	for i := 0; i < 18; i++ {
		s := -1800 + float64(i)*340
		if routeInland(s) > 0.35 {
			continue
		}
		bx := float32(routeX(s) + 52 + rng.next()*210)
		bz := float32(-s + (rng.next()-0.5)*140)
		cb.box(math3d.Vec3{X: bx, Y: 0.9, Z: bz}, math3d.Vec3{X: 3.4, Y: 1.6, Z: 11}, hexCol(0xf4efe8, 1))
		cb.pyramid(math3d.Vec3{X: bx, Y: 1.8, Z: bz}, 2.4, 14.5, 3, hexCol(0xffffff, 1))
	}

	// Distant headland silhouette across the harbor bay.
	cb.blob(math3d.Vec3{X: float32(routeX(450) + 540), Y: -8, Z: -1450}, math3d.Vec3{X: 360, Y: 115, Z: 520}, hexCol(0x6d9dbd, 1), hexCol(0x88b4cf, 1), 0.8)

	// Subdivided sunlit Mediterranean sea plane with subtle shimmering wave tint.
	seaColA := hexCol(0x2f7ba1, 1)
	seaColB := hexCol(0x4594ba, 1)
	for z := float64(-4800); z < 4400; z += 400 {
		for x := float64(-400); x < 1600; x += 400 {
			c := lerpCol(seaColA, seaColB, float32(0.5+0.5*math.Sin(x*0.011+z*0.009)))
			sea.quad(
				math3d.Vec3{X: float32(x), Y: 0, Z: float32(z + 400)},
				math3d.Vec3{X: float32(x + 400), Y: 0, Z: float32(z + 400)},
				math3d.Vec3{X: float32(x + 400), Y: 0, Z: float32(z)},
				math3d.Vec3{X: float32(x), Y: 0, Z: float32(z)},
				c,
			)
		}
	}

	// Start and finish arches.
	for _, s := range []float64{routeStart + 4, routeEnd - 20} {
		p := routePos(s)
		t := routeTangent(s)
		right := t.Cross(math3d.Vec3Up()).Norm()
		cb.box(p.Sub(right.Scale(6)).Add(math3d.Vec3{Y: 2.5}), math3d.Vec3{X: 0.55, Y: 5, Z: 0.55}, hexCol(0xf4efe6, 1))
		cb.box(p.Add(right.Scale(6)).Add(math3d.Vec3{Y: 2.5}), math3d.Vec3{X: 0.55, Y: 5, Z: 0.55}, hexCol(0xf4efe6, 1))
		cb.box(p.Add(math3d.Vec3{Y: 5.0}), math3d.Vec3{X: 12.6, Y: 0.78, Z: 0.55}, hexCol(0xe66248, 1))
	}

	return &coastWorld{
		mesh:     cb.build(),
		seaMesh:  sea.build(),
		skyMesh:  buildSkyDome(),
		collider: physics3d.NewTriMeshCollider(colVerts, colIdx),
	}
}
