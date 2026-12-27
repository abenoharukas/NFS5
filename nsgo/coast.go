package main

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/physics3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// coastWorld holds the batched Côte d’Azur geometry, sky sphere, sea plane,
// shadow-caster geometry (trees/gallery/buildings), and exact physics road collider.
type coastWorld struct {
	mesh       render3d.ColoredMesh
	shadowMesh render3d.Mesh
	skyMesh    render3d.Mesh
	seaMesh    render3d.Mesh
	collider   *physics3d.TriMeshCollider
}

type colorBuilder struct {
	pos  []math3d.Vec3
	norm []math3d.Vec3
	uv   []math3d.Vec2
	col  []math3d.Vec4
	idx  []uint32

	sPos []math3d.Vec3
	sIdx []uint32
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

func (cb *colorBuilder) triKind(a, b, c math3d.Vec3, col math3d.Vec4, kind float32, castShadow bool) {
	n := b.Sub(a).Cross(c.Sub(a)).Norm()
	if n.LenSq() < 1e-6 {
		n = math3d.Vec3Up()
	}
	uvA := math3d.Vec2{X: 0, Y: kind}
	uvB := math3d.Vec2{X: 0, Y: kind}
	uvC := math3d.Vec2{X: 0, Y: kind}
	if kind == 1 {
		uvA.X = a.X - float32(routeX(float64(-a.Z)))
		uvB.X = b.X - float32(routeX(float64(-b.Z)))
		uvC.X = c.X - float32(routeX(float64(-c.Z)))
	}
	base := uint32(len(cb.pos))
	cb.pos = append(cb.pos, a, b, c)
	cb.norm = append(cb.norm, n, n, n)
	cb.uv = append(cb.uv, uvA, uvB, uvC)
	cb.col = append(cb.col, col, col, col)
	cb.idx = append(cb.idx, base, base+1, base+2)
	if castShadow {
		sb := uint32(len(cb.sPos))
		cb.sPos = append(cb.sPos, a, b, c)
		cb.sIdx = append(cb.sIdx, sb, sb+1, sb+2)
	}
}

func (cb *colorBuilder) triGrad(a, b, c math3d.Vec3, ca, cbCol, cc math3d.Vec4, kind float32, castShadow bool) {
	n := b.Sub(a).Cross(c.Sub(a)).Norm()
	if n.LenSq() < 1e-6 {
		n = math3d.Vec3Up()
	}
	u := math3d.Vec2{Y: kind}
	base := uint32(len(cb.pos))
	cb.pos = append(cb.pos, a, b, c)
	cb.norm = append(cb.norm, n, n, n)
	cb.uv = append(cb.uv, u, u, u)
	cb.col = append(cb.col, ca, cbCol, cc)
	cb.idx = append(cb.idx, base, base+1, base+2)
	if castShadow {
		sb := uint32(len(cb.sPos))
		cb.sPos = append(cb.sPos, a, b, c)
		cb.sIdx = append(cb.sIdx, sb, sb+1, sb+2)
	}
}

func (cb *colorBuilder) quadKind(a, b, c, d math3d.Vec3, col math3d.Vec4, kind float32, castShadow bool) {
	cb.triKind(a, b, c, col, kind, castShadow)
	cb.triKind(c, d, a, col, kind, castShadow)
}

func (cb *colorBuilder) boxKind(center, size math3d.Vec3, col math3d.Vec4, kind float32, castShadow bool) {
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
	cb.quadKind(v[3], v[2], v[6], v[7], col, kind, castShadow)
	cb.quadKind(v[4], v[5], v[1], v[0], col, kind, castShadow)
	cb.quadKind(v[1], v[5], v[6], v[2], col, kind, castShadow)
	cb.quadKind(v[4], v[0], v[3], v[7], col, kind, castShadow)
	cb.quadKind(v[5], v[4], v[7], v[6], col, kind, castShadow)
	cb.quadKind(v[0], v[1], v[2], v[3], col, kind, castShadow)
}

func (cb *colorBuilder) boxRot(center, size math3d.Vec3, rx, ry, rz float32, col math3d.Vec4, kind float32, castShadow bool) {
	q := math3d.QuatFromAxisAngle(math3d.Vec3Up(), ry).
		Mul(math3d.QuatFromAxisAngle(math3d.Vec3{X: 1}, rx)).
		Mul(math3d.QuatFromAxisAngle(math3d.Vec3{Z: 1}, rz))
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
	cb.quadKind(v[3], v[2], v[6], v[7], col, kind, castShadow)
	cb.quadKind(v[4], v[5], v[1], v[0], col, kind, castShadow)
	cb.quadKind(v[1], v[5], v[6], v[2], col, kind, castShadow)
	cb.quadKind(v[4], v[0], v[3], v[7], col, kind, castShadow)
	cb.quadKind(v[5], v[4], v[7], v[6], col, kind, castShadow)
	cb.quadKind(v[0], v[1], v[2], v[3], col, kind, castShadow)
}

func (cb *colorBuilder) blob(center, rad math3d.Vec3, col math3d.Vec4, kind float32, phase float64, castShadow bool) {
	const rings = 3
	const segs = 5
	var ringPts [rings + 1][segs]math3d.Vec3
	for r := 0; r <= rings; r++ {
		phi := -math.Pi*0.44 + float64(r)/float64(rings)*math.Pi*0.88
		cp, sp := math.Cos(phi), math.Sin(phi)
		for s := 0; s < segs; s++ {
			th := float64(s) / float64(segs) * 2 * math.Pi
			ct, st := math.Cos(th), math.Sin(th)
			jitter := 1.0 + 0.17*math.Sin(3*th+phase+2*phi)*math.Cos(2*phi-phase)
			ringPts[r][s] = center.Add(math3d.Vec3{
				X: float32(cp*ct*jitter) * rad.X,
				Y: float32(sp*jitter) * rad.Y,
				Z: float32(cp*st*jitter) * rad.Z,
			})
		}
	}
	for r := 0; r < rings; r++ {
		for s := 0; s < segs; s++ {
			sn := (s + 1) % segs
			cb.triKind(ringPts[r][s], ringPts[r][sn], ringPts[r+1][sn], col, kind, castShadow)
			cb.triKind(ringPts[r+1][sn], ringPts[r+1][s], ringPts[r][s], col, kind, castShadow)
		}
	}
}

func (cb *colorBuilder) pyramid(baseCenter math3d.Vec3, radius, height float32, sides int, col math3d.Vec4, kind float32, castShadow bool) {
	apex := baseCenter.Add(math3d.Vec3{Y: height})
	step := 2 * math.Pi / float64(sides)
	for i := 0; i < sides; i++ {
		a0, a1 := float64(i)*step, float64(i+1)*step
		p0 := baseCenter.Add(math3d.Vec3{X: radius * float32(math.Cos(a0)), Z: radius * float32(math.Sin(a0))})
		p1 := baseCenter.Add(math3d.Vec3{X: radius * float32(math.Cos(a1)), Z: radius * float32(math.Sin(a1))})
		cb.triKind(p0, apex, p1, col, kind, castShadow)
	}
}

func (cb *colorBuilder) build() (render3d.ColoredMesh, render3d.Mesh) {
	sNorm := make([]math3d.Vec3, len(cb.sPos))
	for i := range sNorm {
		sNorm[i] = math3d.Vec3Up()
	}
	return render3d.ColoredMesh{
			Positions: cb.pos,
			Normals:   cb.norm,
			UVs:       cb.uv,
			Colors:    cb.col,
			Indices:   cb.idx,
		}, render3d.Mesh{
			Positions: cb.sPos,
			Normals:   sNorm,
			Indices:   cb.sIdx,
		}
}

func buildSkySphereMesh() render3d.Mesh {
	const r = float32(2700)
	const rings = 24
	const segs = 40
	var pos, norm []math3d.Vec3
	var idx []uint32
	for i := 0; i <= rings; i++ {
		phi := float64(i) / float64(rings) * math.Pi
		sp, cp := math.Sin(phi), math.Cos(phi)
		for j := 0; j <= segs; j++ {
			th := float64(j) / float64(segs) * 2 * math.Pi
			p := math3d.Vec3{
				X: r * float32(sp*math.Cos(th)),
				Y: r * float32(cp),
				Z: r * float32(sp*math.Sin(th)),
			}
			pos = append(pos, p)
			norm = append(norm, p.Scale(-1).Norm())
		}
	}
	stride := uint32(segs + 1)
	for i := 0; i < rings; i++ {
		for j := 0; j < segs; j++ {
			a := uint32(i)*stride + uint32(j)
			b := a + 1
			c := a + stride
			d := c + 1
			// Inward facing so sky renders from inside.
			idx = append(idx, a, b, d, d, c, a)
		}
	}
	return render3d.Mesh{Positions: pos, Normals: norm, Indices: idx}
}

func buildSeaPlaneMesh() render3d.Mesh {
	const half = float32(2800)
	pos := []math3d.Vec3{
		{X: -half, Y: 0, Z: half},
		{X: half, Y: 0, Z: half},
		{X: half, Y: 0, Z: -half},
		{X: -half, Y: 0, Z: -half},
	}
	norm := []math3d.Vec3{math3d.Vec3Up(), math3d.Vec3Up(), math3d.Vec3Up(), math3d.Vec3Up()}
	idx := []uint32{0, 1, 2, 2, 3, 0}
	return render3d.Mesh{Positions: pos, Normals: norm, Indices: idx}
}

type lcg struct{ s uint32 }

func (r *lcg) next() float64 {
	r.s = r.s*1664525 + 1013904223
	return float64(r.s) / 4294967296.0
}

func (r *lcg) pick(a []uint32) uint32 {
	return a[int(r.next()*float64(len(a)))]
}

// buildCoast faithfully reproduces coast.js + vegetation.js + meadow.js landmarks,
// road ribbon, cliffs, pine forest, gallery, freighter at (217, -149), terraced fishing
// village + bell tower, lavender fields, cape lighthouse, sailboats, and back-slopes.
func buildCoast() *coastWorld {
	var cb colorBuilder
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

	strip := func(s0, s1 float64, left, right, h float64, col math3d.Vec4, kind float32) {
		p := func(s, k float64) math3d.Vec3 {
			return math3d.Vec3{X: float32(routeX(s) + k), Y: float32(routeY(s) + h), Z: float32(-s)}
		}
		cb.quadKind(p(s0, left), p(s0, right), p(s1, right), p(s1, left), col, kind, false)
	}

	// Painterly tree builders (kind = 4 triggers canopy.js-inspired watercolor shading).
	addFir := func(x, y, z, h float32) {
		trunk := hexCol(0x634b3d, 1.0)
		tint := hexCol(0xb4dde8, 1.0)
		w := h * float32(0.76+rng.next()*0.44)
		cb.boxKind(math3d.Vec3{X: x, Y: y + h*0.42, Z: z}, math3d.Vec3{X: 0.34 + h*0.015, Y: h * 0.84, Z: 0.34 + h*0.015}, trunk, 0, true)
		for i := 0; i < 9; i++ {
			t := float32(i) / 8.0
			ang := float64(i)*2.4 + rng.next()*0.33
			r := (0.26 - 0.18*t) * w
			bx := x + float32(math.Sin(ang))*r*0.36
			bz := z + float32(math.Cos(ang))*r*0.36
			by := y + h*(0.24+0.68*t)
			cb.blob(math3d.Vec3{X: bx, Y: by, Z: bz}, math3d.Vec3{X: r * 1.05, Y: h * (0.11 - 0.03*t), Z: r * 1.05}, tint, 4, ang, true)
		}
		cb.blob(math3d.Vec3{X: x, Y: y + h*0.95, Z: z}, math3d.Vec3{X: w * 0.06, Y: h * 0.11, Z: w * 0.06}, tint, 4, 1.0, true)
	}

	addCypress := func(x, y, z, h float32) {
		tint := hexCol(0xb0d3dc, 1.0)
		cb.boxKind(math3d.Vec3{X: x, Y: y + h*0.18, Z: z}, math3d.Vec3{X: 0.28, Y: h * 0.36, Z: 0.28}, hexCol(0x5b4437, 1), 0, true)
		for i := 0; i < 6; i++ {
			t := float32(i) / 5.0
			r := (0.095 - 0.055*t*t) * h
			cb.blob(math3d.Vec3{X: x, Y: y + h*(0.22+0.70*t), Z: z}, math3d.Vec3{X: r, Y: h * 0.16, Z: r}, tint, 4, float64(i)*1.9, true)
		}
	}

	addBroadPine := func(x, y, z, h float32) {
		tintHex := uint32(0xe0e6bf)
		if rng.next() > 0.5 {
			tintHex = 0xfff8be
		}
		tint := hexCol(tintHex, 1.0)
		w := h * float32(0.82+rng.next()*0.40)
		cb.boxKind(math3d.Vec3{X: x, Y: y + h*0.34, Z: z}, math3d.Vec3{X: 0.32 + h*0.012, Y: h * 0.68, Z: 0.32 + h*0.012}, hexCol(0x695144, 1), 0, true)
		for i := 0; i < 6; i++ {
			a := float64(i) * 2.4
			r := (0.20 + float32(rng.next())*0.08) * w
			bx := x + float32(math.Sin(a))*r
			bz := z + float32(math.Cos(a))*r
			by := y + h*(0.58+float32(i)*0.045)
			cb.blob(math3d.Vec3{X: bx, Y: by, Z: bz}, math3d.Vec3{X: r * 0.92, Y: h * 0.12, Z: r * 0.92}, tint, 4, a, true)
		}
	}

	addMeadowTuft := func(x, y, z float32, flower bool) {
		root := hexCol(0x54742c, 1.0)
		tip := hexCol(0xcbe053, 1.0)
		if rng.next() > 0.6 {
			tip = hexCol(0x88b542, 1.0)
		}
		for b := 0; b < 4; b++ {
			a := rng.next() * math.Pi * 2
			dx := float32(math.Cos(a)) * 0.12
			dz := float32(math.Sin(a)) * 0.12
			h := float32(0.24 + rng.next()*0.36)
			p0 := math3d.Vec3{X: x - dx, Y: y - 0.05, Z: z - dz}
			p1 := math3d.Vec3{X: x + dx, Y: y - 0.05, Z: z + dz}
			p2 := math3d.Vec3{X: x + (float32(rng.next())-0.5)*0.22, Y: y + h, Z: z + (float32(rng.next())-0.5)*0.22}
			cb.triGrad(p0, p1, p2, root, root, tip, 0, false)
		}
		if flower {
			fh := float32(0.42 + rng.next()*0.22)
			cb.boxKind(math3d.Vec3{X: x, Y: y + fh, Z: z}, math3d.Vec3{X: 0.25, Y: 0.11, Z: 0.25}, hexCol(0xffdf38, 1.0), 0, false)
		}
	}

	// Build continuous cross-sections + road + guardrails + physics collider.
	type slopeRow struct {
		s    float64
		land float64
		pts  [14]math3d.Vec3
	}
	var slopes []slopeRow

	for s := routeStart - 200; s <= routeEnd+600; s += step {
		rx, ry, z := routeX(s), routeY(s), -s
		bay := routeBay(s)
		r := 1 - bay
		land := routeInland(s)
		field := smoothstep(1160, 1260, s) - smoothstep(1860, 1960, s)
		hill := land * (1 - field)

		if s < routeEnd+600 {
			strip(s, s+step, -roadHalf, roadHalf, 0, hexCol(0x646a72, float32(0.98+0.025*rng.next())), 1)
			markCol := hexCol(0xffefd4, 1.0)
			strip(s, s+step, -4.48, -4.36, 0.026, markCol, 0)
			strip(s, s+step, 4.36, 4.48, 0.026, markCol, 0)
			if int(math.Round(s))%12 == 0 {
				strip(s, s+step, -0.075, 0.075, 0.028, markCol, 0)
			}

			// Exact physics ribbon.
			p := func(ss, k float64) math3d.Vec3 {
				return math3d.Vec3{X: float32(routeX(ss) + k), Y: float32(routeY(ss)), Z: float32(-ss)}
			}
			a, b := p(s, -shoulderHalf), p(s, shoulderHalf)
			c, d := p(s+step, shoulderHalf), p(s+step, -shoulderHalf)
			addRoadTri(a, b, c)
			addRoadTri(c, d, a)

			// Coastal guardrails & stone parapets matching coast.js:55-68.
			m := s + step*0.5
			if m > -310 && m < 244 {
				rail := func(ss, h float64) math3d.Vec3 {
					return math3d.Vec3{X: float32(routeX(ss) + 4.92), Y: float32(routeY(ss) + h), Z: float32(-ss)}
				}
				for _, rc := range []struct {
					h   float64
					col uint32
				}{{0.39, 0x686675}, {0.53, 0xc5beb3}, {0.67, 0x878797}} {
					cb.quadKind(rail(s, rc.h), rail(s+step, rc.h), rail(s+step, rc.h+0.14), rail(s, rc.h+0.14), hexCol(rc.col, 1), 0, false)
				}
				if int(math.Round(s))%8 == 0 {
					cb.boxKind(math3d.Vec3{X: float32(rx + 5), Y: float32(ry + 0.4), Z: float32(z)}, math3d.Vec3{X: 0.16, Y: 0.8, Z: 0.14}, hexCol(0x4b505b, 1), 0, false)
				}
			} else if routeBay(m) < 0.98 && routeInland(m) < 0.6 {
				edge := func(ss, k, h float64) math3d.Vec3 {
					return math3d.Vec3{X: float32(routeX(ss) + k), Y: float32(routeY(ss) + h), Z: float32(-ss)}
				}
				for _, k := range []float64{4.91, 5.38} {
					cb.quadKind(edge(s, k, -0.1), edge(s+step, k, -0.1), edge(s+step, k, 0.72), edge(s, k, 0.72), hexCol(0xd7b994, 1), 3, false)
				}
				strip(s, s+step, 4.84, 5.45, 0.72, hexCol(0xf5debc, 1), 3)
				if int(math.Round(s))%12 == 0 {
					cb.boxKind(math3d.Vec3{X: float32(rx + 4.9), Y: float32(ry + 0.98), Z: float32(z)}, math3d.Vec3{X: 0.18, Y: 0.54, Z: 0.2}, hexCol(0xeee5da, 1), 3, false)
				}
			} else if int(math.Round(s))%8 == 0 && routeInland(m) < 0.6 {
				cb.boxKind(math3d.Vec3{X: float32(rx + 5), Y: float32(ry + 0.42), Z: float32(z)}, math3d.Vec3{X: 0.21, Y: 0.86, Z: 0.21}, hexCol(0x293947, 1), 0, false)
			}

			// Roadside cliff rock formations matching coast.js:69-73.
			if int(math.Round(s))%8 == 0 && routeBay(m) < 0.82 {
				h := float32((1-routeBay(m))*rng.next()*11 + 2)
				col := hexCol(rng.pick([]uint32{0x93908b, 0xa5a499, 0xbdb6a4}), 1)
				cb.blob(math3d.Vec3{X: float32(rx - 16), Y: float32(ry - 3), Z: float32(z)}, math3d.Vec3{X: 7.5, Y: (h + 9) * 0.5, Z: 5.5}, col, 2, rng.next()*6, false)
				if routeInland(m) < 0.15 {
					seaRockHex := uint32(0xb99275)
					if m > 2180 && m < 3150 {
						seaRockHex = 0x9e4931
					}
					cb.blob(math3d.Vec3{X: float32(rx + 9 + 2*math.Sin(m)), Y: float32(ry * 0.12), Z: float32(z)},
						math3d.Vec3{X: float32(5 + 1.5*math.Cos(m)), Y: float32(ry * (0.58 + 0.14*math.Sin(m*0.62))), Z: 5.5},
						hexCol(seaRockHex, 1), 2, rng.next()*6, false)
				}
			}
		}

		// Exact 14-point terrain cross-section from coast.js:80-87.
		crest, shoulder, foot := rng.next(), rng.next(), rng.next()
		offs := [14][2]float64{
			{-190, 66 + 12*math.Sin(s/67) + crest},
			{-129, 51 + 11*math.Sin(s/58) + shoulder},
			{-65, 35 + 12*math.Cos(s/36) + foot*2},
			{-28, 15 + 3*math.Sin(s/13) + rng.next()*2},
			{-14, (8-4*hill+1.6*math.Sin(s/7)+0.48*math.Cos(s/3))*r + rng.next()*0.13},
			{-7, 0},
			{-5, -0.035},
			{5, -0.035},
			{6 + 9*bay, -0.08},
			{10 + 7*bay, -ry*0.45*(1-land) + hill*0.6},
			{22 + rng.next()*3, (-ry-1)*(1-land) + hill*6},
			{39, (-ry-2)*(1-land) + hill*13},
			{68, (-ry-3)*(1-land) + land*(13+5*math.Sin(s/55))},
			{98, (-ry-4)*(1-land) + land*(23+8*math.Sin(s/65)+rng.next())},
		}
		var row slopeRow
		row.s, row.land = s, land
		for i, o := range offs {
			row.pts[i] = math3d.Vec3{X: float32(rx + o[0]), Y: float32(ry + o[1]), Z: float32(z)}
		}
		if len(slopes) > 0 {
			prev := slopes[len(slopes)-1]
			palette := [13]uint32{0x546c64, 0x70805a, 0x818450, 0x878447, 0xb58f62, 0xd1b288, 0x514f53, 0xe2c598, 0xb89272, 0xc49f81, 0x878547, 0x68804a, 0x53694a}
			if land > 0.5 {
				palette[2], palette[3], palette[4], palette[5] = 0x669441, 0x80ac3c, 0x96bc39, 0xa3bd42
				palette[7], palette[8], palette[9], palette[10], palette[11] = 0x98b746, 0xa3c13a, 0x87ae37, 0x6b973e, 0x477646
			} else if s > 2180 && s < 3150 {
				palette[4], palette[5], palette[7], palette[8], palette[9] = 0xa85538, 0xc38e6d, 0xd6b490, 0xa64e34, 0x8a3f29
			}
			for i := 0; i < 13; i++ {
				if i == 6 {
					continue // Covered by asphalt road strip.
				}
				kind := float32(0)
				if (i == 4 || i == 8) && land < 0.5 {
					kind = 2
				}
				cb.quadKind(prev.pts[i], prev.pts[i+1], row.pts[i+1], row.pts[i], hexCol(palette[i], float32(0.98+0.025*rng.next())), kind, false)
			}
			// Lush grass tufts & yellow wildflowers on sunlit inland banks (meadow.js).
			if hill > 0.65 {
				for _, idx := range []int{4, 5, 7, 8} {
					a, b, c, d := prev.pts[idx], prev.pts[idx+1], row.pts[idx+1], row.pts[idx]
					for k := 0; k < 2; k++ {
						u := float32(0.15 + 0.70*rng.next())
						v := float32(rng.next())
						pt := a.Lerp(b, u).Lerp(d.Lerp(c, u), v)
						addMeadowTuft(pt.X, pt.Y, pt.Z, rng.next() < 0.35)
					}
				}
			}
		}
		slopes = append(slopes, row)
	}

	// Ground height query matching coast.js:104-114.
	groundHeight := func(east, s float64) float32 {
		idx := int(math.Floor((s - slopes[0].s) / step))
		if idx < 0 {
			idx = 0
		}
		if idx >= len(slopes)-1 {
			idx = len(slopes) - 2
		}
		a, b := slopes[idx].pts, slopes[idx+1].pts
		t := float32((s - slopes[idx].s) / step)
		mix := func(u, v float32) float32 { return u + (v-u)*t }
		i := 0
		for i < len(a)-2 && float32(east) > mix(a[i+1].X, b[i+1].X) {
			i++
		}
		x0, x1 := mix(a[i].X, b[i].X), mix(a[i+1].X, b[i+1].X)
		y0, y1 := mix(a[i].Y, b[i].Y), mix(a[i+1].Y, b[i+1].Y)
		if math.Abs(float64(x1-x0)) < 1e-4 {
			return y0
		}
		return y0 + (float32(east)-x0)*(y1-y0)/(x1-x0)
	}

	// Exact tree placement from coast.js:115-144 (dense pine forest at start!).
	placeTree := func(a, z, h float64) {
		tall := rng.next() < 0.43
		if z > 2008 && z < 2302 && a > routeX(-z)-16 {
			return
		}
		ground := groundHeight(a, -z)
		b := ground
		if a < routeX(-z)-20 && b > float32(routeY(-z)+7) {
			b = float32(routeY(-z) + 7)
		}
		if a > routeX(-z)+7 && b < float32(routeY(-z)-1.5) {
			return
		}
		if z > 2480 {
			offset := a - routeX(-z)
			if offset > -20 && offset < 14 && math.Sin(z*0.14)+math.Cos(z*0.52) > -0.52 {
				return
			}
			if offset > 14 && math.Sin(z*0.18) > 0.52 {
				return
			}
			addFir(float32(a), b, float32(z), float32(h))
			return
		}
		if tall {
			addCypress(float32(a), b, float32(z), float32(h))
		} else {
			addBroadPine(float32(a), b, float32(z), float32(h))
		}
	}

	for s := routeStart - 120; s < routeEnd+430; s += 8 {
		a := routeX(s)
		if routeBay(s) < 0.7 && rng.next() < 0.72 {
			placeTree(a-8-rng.next()*2, -s, 6+rng.next()*8)
		}
		if s < -2480 {
			placeTree(a+8+rng.next()*2, -s, 10+rng.next()*9)
			placeTree(a+16+rng.next()*3, -s, 13+rng.next()*9)
			if s < -3200 {
				placeTree(a-7.5, -s, 14+rng.next()*6)
			}
		}
		if routeInland(s) < 0.1 && routeBay(s) < 0.6 && rng.next() < 0.18 {
			off := 6.0
			if s > -310 && s < 245 {
				off = -12.0
			}
			placeTree(a+off, -s, 6+rng.next()*5)
		}
		placeTree(a-26-rng.next()*18, -s-rng.next()*5, 9+rng.next()*12)
	}

	// Exact Mediterranean villas + shutters + balconies + awnings (coast.js:145-196).
	addVilla := func(a, b, z, w, h, d float32) {
		wall := hexCol(rng.pick([]uint32{0xf3cd98, 0xf7dbb3, 0xffefce, 0xe19a74, 0xf2b46d}), 1)
		trim := hexCol(rng.pick([]uint32{0x356364, 0x517867, 0x704e43}), 1)
		cb.boxKind(math3d.Vec3{X: a, Y: b + h*0.5 - 5, Z: z}, math3d.Vec3{X: w, Y: h + 10, Z: d}, wall, 0, true)
		for _, side := range []float32{-1, 1} {
			roofCol := hexCol(rng.pick([]uint32{0xaf482c, 0xd26038, 0xbf5535}), 1)
			cb.boxRot(math3d.Vec3{X: a + side*w*0.26, Y: b + h + 0.57, Z: z}, math3d.Vec3{X: w * 0.57, Y: 0.28, Z: d + 0.65}, 0, 0, -side*0.29, roofCol, 0, true)
		}
		cb.boxKind(math3d.Vec3{X: a, Y: b + h + 1.37, Z: z}, math3d.Vec3{X: 0.32, Y: 0.23, Z: d + 0.75}, hexCol(0xa34229, 1), 0, false)
		cb.boxKind(math3d.Vec3{X: a, Y: b + h - 0.18, Z: z}, math3d.Vec3{X: w + 0.26, Y: 0.25, Z: d + 0.26}, hexCol(0xffe6bc, 1), 0, false)
		cb.boxKind(math3d.Vec3{X: a, Y: b - 0.28, Z: z}, math3d.Vec3{X: w + 0.12, Y: 1.53, Z: d + 0.12}, hexCol(0xb5997e, 1), 3, false)
		for k := float32(1.7); k < h-0.6; k += 3.0 {
			for u := -d/2 + 1.5; u < d/2-0.6; u += 2.7 {
				cb.boxKind(math3d.Vec3{X: a + w*0.5 + 0.08, Y: b + k, Z: z + u}, math3d.Vec3{X: 0.1, Y: 1.62, Z: 1.0}, hexCol(0x293d45, 1), 0, false)
				for _, j := range []float32{-0.82, 0.82} {
					cb.boxKind(math3d.Vec3{X: a + w*0.5 + 0.1, Y: b + k, Z: z + u + j}, math3d.Vec3{X: 0.12, Y: 1.68, Z: 0.44}, trim, 0, false)
				}
			}
		}
		// Striped storefront awning.
		awningHex := uint32(0xb83928)
		if math.Sin(float64(z)) > 0.2 {
			awningHex = 0x326358
		}
		cb.boxRot(math3d.Vec3{X: a + w*0.5 + 0.68, Y: b + 2.96, Z: z}, math3d.Vec3{X: 1.65, Y: 0.14, Z: 4.8}, 0, 0, -0.31, hexCol(awningHex, 1), 0, false)
	}

	for s := 311.0; s < 543.0; s += 12.0 {
		for j := 0; j < 4; j++ {
			addVilla(float32(routeX(s)-14-float64(j)*13), float32(routeY(s)+float64(j)*6), float32(-s),
				float32(9+rng.next()*2), float32(6+3*math.Floor(rng.next()*3)), float32(9+2*rng.next()))
		}
	}
	for _, s := range []float64{-3130, -3106, -1870, -1164, -796, -780, 66, 89, 188, 620, 635, 894, 920, 931, 1240, 1760, 2490, 2505, 3490, 3510, 4120} {
		addVilla(float32(routeX(s)-16), float32(routeY(s)+4), float32(-s), 10, 9, 10)
	}
	// Village bell tower (coast.js:203-210).
	towerX := float32(routeX(394) - 27)
	cb.boxKind(math3d.Vec3{X: towerX, Y: 21, Z: -394}, math3d.Vec3{X: 5, Y: 36, Z: 5}, hexCol(0xffda9c, 1), 0, true)
	cb.boxKind(math3d.Vec3{X: towerX, Y: 39, Z: -394}, math3d.Vec3{X: 5.8, Y: 0.6, Z: 5.8}, hexCol(0xffe6b7, 1), 0, false)
	cb.pyramid(math3d.Vec3{X: towerX, Y: 39.3, Z: -394}, 3.6, 8, 4, hexCol(0x98452e, 1), 0, true)

	// EXACT coastal freighter at (217, 0, -149), bearing 0.95 rad (coast.js:211-258)!
	const bearing = 0.95
	cx, cz := math.Sin(bearing), math.Cos(bearing)
	atShip := func(u, h, l float64) math3d.Vec3 {
		return math3d.Vec3{X: float32(217 + u*cz + l*cx), Y: float32(h), Z: float32(-149 - u*cx + l*cz)}
	}
	deck := func(hex uint32, u, h, l, w, bh, d, rx float64) {
		cb.boxRot(atShip(u, h, l), math3d.Vec3{X: float32(w), Y: float32(bh), Z: float32(d)}, float32(rx), float32(bearing), 0, hexCol(hex, 1), 0, true)
	}
	const (
		white     = 0xfff1d4
		navy      = 0x153448
		vermilion = 0xd54422
		hullCol   = 0x26374a
		rustCol   = 0xa24029
		ochreCol  = 0xe3a348
	)
	shipFrames := [][3]float64{{-55, 7, 9}, {-48, 9, 9}, {-24, 9, 8}, {27, 9, 8}, {38, 8, 10}, {48, 5, 12}, {56, 0, 13}}
	var prevHull [2][4]math3d.Vec3
	hasPrevHull := false
	for _, fr := range shipFrames {
		l, w, h := fr[0], fr[1], fr[2]
		water := math.Max(-52, l)
		if l > 38 {
			water = 38 + (l-38)*0.64
		}
		var row [2][4]math3d.Vec3
		for idx, k := range []float64{-1, 1} {
			row[idx] = [4]math3d.Vec3{
				atShip(k*w*0.83, -1, water),
				atShip(k*w*0.88, 1.45, water),
				atShip(k*w, h-0.34, l),
				atShip(k*w, h, l),
			}
		}
		skin := func(a, b [4]math3d.Vec3) {
			cols := [3]uint32{rustCol, hullCol, 0xc69562}
			for i := 0; i < 3; i++ {
				cb.quadKind(a[i], b[i], b[i+1], a[i+1], hexCol(cols[i], 1), 0, true)
			}
		}
		if hasPrevHull {
			skin(prevHull[0], row[0])
			skin(prevHull[1], row[1])
			cb.quadKind(prevHull[0][3], row[0][3], row[1][3], prevHull[1][3], hexCol(0x73514a, 1), 0, false)
		} else {
			skin(row[0], row[1])
		}
		prevHull = row
		hasPrevHull = true
	}
	deck(white, 0, 12, -40, 15, 8, 17, 0)
	deck(white, 0, 17, -36, 17, 3, 10, 0)
	deck(navy, 0, 18.7, -36, 18, 0.5, 11, 0)
	for _, k := range []float64{-1, 1} {
		for j := 0; j < 5; j++ {
			deck(navy, k*8.53, 17, -40+float64(j)*2, 0.16, 1.45, 1.45, 0)
		}
		for j := 0; j < 7; j++ {
			deck(navy, k*7.54, 13, -46+float64(j)*2, 0.15, 1, 1, 0)
		}
		for _, l := range []float64{-19, 13} {
			deck(ochreCol, k*6, 16, l, 1.18, 16, 1.25, 0)
		}
	}
	for i := -4; i <= 4; i++ {
		deck(navy, float64(i)*1.82, 17, -30.94, 1.53, 1.45, 0.16, 0)
	}
	for _, l := range []float64{-19, 13} {
		deck(ochreCol, 0, 24, l, 14, 1.45, 2.3, 0)
		deck(ochreCol, 0, 22, l+6, 1.6, 1.4, 15, -0.22)
		deck(navy, 0, 18, l+12, 0.13, 10, 0.13, 0)
	}
	for i := 0; i < 5; i++ {
		deck(0x954634, 0, 8.6, -24+float64(i)*12, 12, 1.35, 10, 0)
	}
	deck(vermilion, 0, 19, -45, 4.8, 7, 5, 0)
	deck(navy, 0, 22.5, -45, 5, 2, 5.2, 0)
	deck(white, 0, 23, -36, 0.45, 10, 0.45, 0)
	deck(white, 0, 26, -36, 6, 0.3, 0.4, 0)
	deck(ochreCol, 0, 18, 39, 0.62, 17, 0.65, 0)
	deck(white, 0, 23, 39, 5, 0.38, 0.4, 0)
	deck(navy, 0, 19.75, 47, 0.16, 0.16, 20.6, 0.714)
	deck(navy, 0, 17.5, 27, 0.16, 0.16, 30, -0.62)
	// Harbor launch alongside freighter.
	deck(0xbf4023, -17, 0.65, -33, 3.5, 1.6, 12, 0)
	deck(white, -17, 1.55, -33, 3.6, 0.3, 12, 0)
	deck(white, -17, 2.48, -32, 3, 2, 5, 0)
	deck(navy, -17, 2.85, -32, 3.05, 0.87, 5.1, 0)

	// Open-sided mountain gallery (-2290..-2020, coast.js:259-277).
	for s := -2290.0; s < -2020.0; s += 4.0 {
		strip(s, s+4, -7, 7, 7.5, hexCol(0x927055, 1), 3)
		strip(s, s+4, -7, 7, 8.1, hexCol(0xe2c39e, 1), 3)
		for _, j := range []float64{-1, 1} {
			p := func(ss, h float64) math3d.Vec3 {
				return math3d.Vec3{X: float32(routeX(ss) + j*7), Y: float32(routeY(ss) + h), Z: float32(-ss)}
			}
			cb.quadKind(p(s, 7.5), p(s+4, 7.5), p(s+4, 8.1), p(s, 8.1), hexCol(0xb69272, 1), 3, true)
			if int(math.Round(s))%12 == 0 {
				px, py, pz := float32(routeX(s)+j*6.05), float32(routeY(s)), float32(-s)
				cb.boxKind(math3d.Vec3{X: px, Y: py + 3.65, Z: pz}, math3d.Vec3{X: 1, Y: 7.8, Z: 1.2}, hexCol(0xe7c59a, 1), 3, true)
				cb.boxKind(math3d.Vec3{X: px, Y: py + 0.46, Z: pz}, math3d.Vec3{X: 1.28, Y: 1.16, Z: 1.53}, hexCol(0xb79876, 1), 3, false)
				cb.boxKind(math3d.Vec3{X: px, Y: py + 6.44, Z: pz}, math3d.Vec3{X: 1.45, Y: 0.17, Z: 1.78}, hexCol(0xf5d9a9, 1), 0, false)
				cb.boxKind(math3d.Vec3{X: px, Y: py + 7.0, Z: pz}, math3d.Vec3{X: 1.7, Y: 1.0, Z: 2.0}, hexCol(0xc59670, 1), 3, true)
				if j == 1 {
					cb.boxKind(math3d.Vec3{X: float32(routeX(s)), Y: py + 7.31, Z: pz}, math3d.Vec3{X: 11.4, Y: 0.35, Z: 0.42}, hexCol(0x403b37, 1), 0, false)
					cb.boxKind(math3d.Vec3{X: float32(routeX(s)), Y: py + 7.08, Z: pz}, math3d.Vec3{X: 1.8, Y: 0.16, Z: 0.28}, hexCol(0xffe4a8, 1), 0, false)
				}
			}
		}
	}

	// Rows of lavender & cypress windbreak (1260..1860, coast.js:279-285).
	for s := 1260.0; s < 1860.0; s += 6.0 {
		for i := 0; i < 8; i++ {
			k := 9.0 + float64(i)*3.0
			colHex := uint32(0x795392)
			if i%2 == 1 {
				colHex = 0x95649a
			}
			cb.boxKind(math3d.Vec3{X: float32(routeX(s) + k), Y: float32(routeY(s) + 0.55), Z: float32(-s)}, math3d.Vec3{X: 1.9, Y: 1.2, Z: 5.2}, hexCol(colHex, 1), 0, false)
		}
		if int(math.Round(s))%18 == 0 {
			addCypress(float32(routeX(s)+36), groundHeight(routeX(s)+36, s), float32(-s), 13)
		}
	}

	// Cape Lighthouse at s = 3270 (coast.js:286-292).
	headX := float32(routeX(3270) + 58)
	cb.blob(math3d.Vec3{X: headX, Y: -4, Z: -3270}, math3d.Vec3{X: 28, Y: 13, Z: 32}, hexCol(0xb89b78, 1), 2, 0.5, false)
	for i := 0; i < 5; i++ {
		c := uint32(white)
		if i%2 == 1 {
			c = vermilion
		}
		w := float32(10 - i)
		cb.boxKind(math3d.Vec3{X: headX, Y: float32(10 + i*5), Z: -3270}, math3d.Vec3{X: w, Y: 5.1, Z: w}, hexCol(c, 1), 0, true)
	}
	cb.boxKind(math3d.Vec3{X: headX, Y: 32.8, Z: -3270}, math3d.Vec3{X: 9, Y: 0.8, Z: 9}, hexCol(navy, 1), 0, false)
	cb.boxKind(math3d.Vec3{X: headX, Y: 35, Z: -3270}, math3d.Vec3{X: 5, Y: 4, Z: 5}, hexCol(0xffce65, 1), 0, false)
	cb.pyramid(math3d.Vec3{X: headX, Y: 37, Z: -3270}, 4.5, 4, 6, hexCol(vermilion, 1), 0, true)

	// Harbour piers, 132 lateen sailboats, distant headlands, shrubs (coast.js:293-315).
	for _, s := range []float64{370, 414, 446} {
		cb.boxKind(math3d.Vec3{X: float32(routeX(s) + 32), Y: 1, Z: float32(-s)}, math3d.Vec3{X: 45, Y: 0.55, Z: 3}, hexCol(0x977357, 1), 0, false)
		for i := 0; i < 9; i++ {
			cb.boxKind(math3d.Vec3{X: float32(routeX(s) + 14 + float64(i)*5), Y: 0.5, Z: float32(-s)}, math3d.Vec3{X: 0.46, Y: 3, Z: 0.46}, hexCol(0x644e43, 1), 0, false)
		}
	}
	for i := 0; i < 96; i++ {
		s := -2200 + rng.next()*6840
		a := 185 + rng.next()*380
		if i < 16 {
			s = 330 + rng.next()*170
			a = routeX(s) + 58 + rng.next()*44
		}
		z, h := float32(-s), float32(8+rng.next()*8)
		ax := float32(a)
		cb.boxKind(math3d.Vec3{X: ax, Y: 0.35, Z: z}, math3d.Vec3{X: 2.8, Y: 1.4, Z: 9.5}, hexCol(rng.pick([]uint32{0x99402d, 0x234360, 0xfef3db}), 1), 0, false)
		cb.boxKind(math3d.Vec3{X: ax, Y: h * 0.5, Z: z}, math3d.Vec3{X: 0.14, Y: h, Z: 0.14}, hexCol(0x60443a, 1), 0, false)
		cb.triKind(math3d.Vec3{X: ax, Y: h, Z: z}, math3d.Vec3{X: ax, Y: 1.6, Z: z}, math3d.Vec3{X: ax, Y: 2, Z: z + 4}, hexCol(0xfff2d4, 1), 0, false)
		cb.triKind(math3d.Vec3{X: ax, Y: h * 0.81, Z: z - 0.3}, math3d.Vec3{X: ax, Y: 1.55, Z: z - 0.3}, math3d.Vec3{X: ax, Y: 1.7, Z: z - 3.6}, hexCol(0xffdfa8, 1), 0, false)
	}
	for i := 0; i < 32; i++ {
		cb.blob(math3d.Vec3{X: float32(rng.next()*600 - 170), Y: -27, Z: float32(-routeEnd - 420 - rng.next()*220)},
			math3d.Vec3{X: 110, Y: float32(40 + rng.next()*95), Z: 105}, hexCol(0x64657b, 1), 0, float64(i), false)
	}
	// Roadside shrubs transitioning rock to road.
	for i := 0; i < 1200; i++ {
		s := routeStart + rng.next()*(routeEnd-routeStart+200)
		if routeBay(s) > 0.8 || (s < -2480 && math.Sin(s*0.76) > 0.1) {
			continue
		}
		k := rng.next()
		col := hexCol(rng.pick([]uint32{0xbcc6a5, 0xddd6a6, 0xadbf8b, 0xcfe3a1}), 1)
		cb.blob(math3d.Vec3{X: float32(routeX(s) - 6.5 - k*2), Y: float32(routeY(s) + k*0.5 + 0.4), Z: float32(-s)},
			math3d.Vec3{X: float32(0.8 + rng.next()*0.9), Y: float32(0.6 + rng.next()*0.9), Z: float32(1.0 + rng.next()*1.0)}, col, 4, rng.next()*6, false)
	}

	// Continuous mountain back-slopes ending under water (coast.js:317-345).
	const backCols = 11
	backCol := hexCol(0x477764, 1)
	for _, side := range []float64{-1, 1} {
		width := 475.0
		peak := 56.0
		if side < 0 {
			width = 650.0
			peak = 110.0
		}
		var prevBack [backCols]math3d.Vec3
		for idx, sr := range slopes {
			if idx%4 != 0 && idx != len(slopes)-1 {
				continue
			}
			edge := sr.pts[len(sr.pts)-1]
			if side < 0 {
				edge = sr.pts[0]
			}
			var cur [backCols]math3d.Vec3
			cur[0] = edge
			mask := sr.land
			if side < 0 {
				mask = 1
			}
			for c := 1; c < backCols; c++ {
				u := float64(c) / float64(backCols-1)
				east := float64(edge.X) + (side*width-float64(edge.X))*u
				ridge := peak + 16*math.Sin(sr.s/79+east/56) + 9*math.Cos(sr.s/37-east/46) + 4*math.Sin(sr.s/16+east/18)
				su := math.Sin(math.Pi * u)
				h := (1-smoothstep(0.08, 0.8, u))*float64(edge.Y) + mask*ridge*su*su - 8*u
				cur[c] = math3d.Vec3{X: float32(east), Y: float32(h), Z: float32(-sr.s)}
			}
			if idx > 0 {
				for c := 0; c < backCols-1; c++ {
					cb.quadKind(prevBack[c], prevBack[c+1], cur[c+1], cur[c], backCol, 0, false)
				}
			}
			prevBack = cur
		}
	}

	worldMesh, shadowMesh := cb.build()
	return &coastWorld{
		mesh:       worldMesh,
		shadowMesh: shadowMesh,
		skyMesh:    buildSkySphereMesh(),
		seaMesh:    buildSeaPlaneMesh(),
		collider:   physics3d.NewTriMeshCollider(colVerts, colIdx),
	}
}
