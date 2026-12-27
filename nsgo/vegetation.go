package main

import (
	"image"
	"image/color"
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// Exact 1:1 port of canopy.js + vegetation.js:
// - 3 fir prototypes (35 spiral boughs x 8 deformed brush dabs + top leader)
// - 2 coastal pine prototypes (forked trunk + 9 limbs + 36 clusters)
// - 1 tall Mediterranean cypress prototype (14 vertical tapering rings)
// - 1 roadside shrub prototype (6 overlapping clusters)
// - 64x64x64 3D noise volume texture (seed 5731) for canopy.js broken watercolor edges
// - 512x512 stroked bark texture (seed 7283)

type treeProto struct {
	crown render3d.Mesh
	trunk render3d.Mesh
}

type treeInstance struct {
	mat   math3d.Mat4
	color math3d.Vec4
}

type vegetationData struct {
	protos        []treeProto // 0..2 firs, 3..4 pines, 5 cypress, 6 shrub
	crownInsts    [][]treeInstance
	trunkInsts    [][]treeInstance
	noise3D       []byte // 64*64*64*4 RGBA8
	barkImg       *image.NRGBA
	shadowVerts   []math3d.Vec3
	shadowIndices []uint32
}

type canopyBuilder struct {
	pos  []math3d.Vec3
	norm []math3d.Vec3
	uv   []math3d.Vec2 // stores exact canopy.js 'wash' = (y, z)
	idx  []uint32
}

func (b *canopyBuilder) addDab(rng *lcg, cx, cy, cz, w, h, d, tilt, turn, pw, ph, pl, yaw, lift float64, px, py, pz float64) {
	// SphereGeometry(1, 5, 3) with exact organic deformation from canopy.js:11-23.
	const ws, hs = 5, 3
	phase := rng.next() * 6.28
	qTilt := math3d.QuatFromAxisAngle(math3d.Vec3{X: 1}, float32(-tilt))
	qTurn := math3d.QuatFromAxisAngle(math3d.Vec3Up(), float32(turn))
	qLift := math3d.QuatFromAxisAngle(math3d.Vec3{X: 1}, float32(-lift))
	qYaw := math3d.QuatFromAxisAngle(math3d.Vec3Up(), float32(yaw))

	base := uint32(len(b.pos))
	var pts [(hs + 1) * (ws + 1)]math3d.Vec3
	var washes [(hs + 1) * (ws + 1)]math3d.Vec2

	k := 0
	for iy := 0; iy <= hs; iy++ {
		v := float64(iy) / float64(hs)
		phi := v * math.Pi
		sp, cp := math.Sin(phi), math.Cos(phi)
		for ix := 0; ix <= ws; ix++ {
			u := float64(ix) / float64(ws)
			th := u * 2 * math.Pi
			sa, ca := -math.Cos(th)*sp, math.Sin(th)*sp
			a, by, c := sa, cp, ca
			r := 1.0 + 0.19*math.Sin(4*a+phase+3*c)*math.Cos(5*by-3*c)
			p := math3d.Vec3{
				X: float32((a*r + 0.13*by) * w),
				Y: float32((by*r + 0.09*c) * h),
				Z: float32(c * r * d),
			}
			p = qTurn.RotateVec3(qTilt.RotateVec3(p))
			p = p.Add(math3d.Vec3{X: float32(cx), Y: float32(cy), Z: float32(cz)})
			// Shared per-bough wash gradient = (localY, localZ) before bough scale/place!
			washes[k] = math3d.Vec2{X: p.Y, Y: p.Z}
			p = math3d.Vec3{X: p.X * float32(pw), Y: p.Y * float32(ph), Z: p.Z * float32(pl)}
			p = qYaw.RotateVec3(qLift.RotateVec3(p))
			pts[k] = p.Add(math3d.Vec3{X: float32(px), Y: float32(py), Z: float32(pz)})
			k++
		}
	}

	// Smooth vertex normals outward from dab center.
	ctr := math3d.Vec3{X: float32(px), Y: float32(py), Z: float32(pz)}
	for i := range pts {
		b.pos = append(b.pos, pts[i])
		n := pts[i].Sub(ctr).Norm()
		if n.LenSq() < 1e-5 {
			n = math3d.Vec3Up()
		}
		b.norm = append(b.norm, n)
		b.uv = append(b.uv, washes[i])
	}
	stride := uint32(ws + 1)
	for iy := 0; iy < hs; iy++ {
		for ix := 0; ix < ws; ix++ {
			a := base + uint32(iy)*stride + uint32(ix)
			bIdx := a + 1
			c := a + stride
			dIdx := c + 1
			if iy != 0 {
				b.idx = append(b.idx, a, bIdx, dIdx)
			}
			if iy != hs-1 {
				b.idx = append(b.idx, a, dIdx, c)
			}
		}
	}
}

func (b *canopyBuilder) cluster(parentRng *lcg, px, py, pz, width, height, length, yaw, lift, taper float64) {
	sub := lcg{s: uint32(math.Floor(parentRng.next() * 4294967296.0))}
	b.addDab(&sub, 0, -0.06, -0.23, 0.88, 0.81, 0.86, 0, 0, width, height, length, yaw, lift, px, py, pz)
	for i := 0; i < 6; i++ {
		side := -1.0
		if i%2 == 1 {
			side = 1.0
		}
		t := float64(i/2)*0.39 + sub.next()*0.36 - 0.49
		sc := (1.0 - t*taper) * (0.78 + 0.31*sub.next())
		b.addDab(&sub,
			side*(0.36+sub.next()*0.29)*sc, sub.next()*0.7-0.21, t,
			0.59*sc, 0.66*sc, 0.36+sub.next()*0.18,
			0.07+sub.next()*0.25, side*(0.16+sub.next()*0.51),
			width, height, length, yaw, lift, px, py, pz,
		)
	}
	b.addDab(&sub, sub.next()*0.36-0.18, 0.22, 0.68, 0.5, 0.63, 0.38, 0.14, 0, width, height, length, yaw, lift, px, py, pz)
}

func (b *canopyBuilder) mesh() render3d.Mesh {
	return render3d.Mesh{Positions: b.pos, Normals: b.norm, UVs: b.uv, Indices: b.idx}
}

type woodBuilder struct {
	pos  []math3d.Vec3
	norm []math3d.Vec3
	uv   []math3d.Vec2
	idx  []uint32
}

func (wb *woodBuilder) limb(baseP, tipP math3d.Vec3, rBottom, rTop float32, segs int) {
	dir := tipP.Sub(baseP)
	length := dir.Len()
	if length < 1e-5 {
		return
	}
	up := dir.Scale(1.0 / length)
	ref := math3d.Vec3{X: 1}
	if math.Abs(float64(up.X)) > 0.9 {
		ref = math3d.Vec3{Z: 1}
	}
	right := up.Cross(ref).Norm()
	fwd := right.Cross(up).Norm()

	startIdx := uint32(len(wb.pos))
	for ring := 0; ring <= 1; ring++ {
		c := baseP
		r := rBottom
		v := float32(0)
		if ring == 1 {
			c = tipP
			r = rTop
			v = length * 5.0
		}
		for i := 0; i <= segs; i++ {
			u := float32(i) / float32(segs)
			ang := float64(u) * 2 * math.Pi
			n := right.Scale(float32(math.Cos(ang))).Add(fwd.Scale(float32(math.Sin(ang))))
			wb.pos = append(wb.pos, c.Add(n.Scale(r)))
			wb.norm = append(wb.norm, n)
			wb.uv = append(wb.uv, math3d.Vec2{X: u, Y: v})
		}
	}
	stride := uint32(segs + 1)
	for i := 0; i < segs; i++ {
		a := startIdx + uint32(i)
		b := a + 1
		c := a + stride
		d := c + 1
		wb.idx = append(wb.idx, a, b, d, d, c, a)
	}
}

func (wb *woodBuilder) mesh() render3d.Mesh {
	return render3d.Mesh{Positions: wb.pos, Normals: wb.norm, UVs: wb.uv, Indices: wb.idx}
}

func buildBarkTexture(rng *lcg) *image.NRGBA {
	const sz = 256
	img := image.NewNRGBA(image.Rect(0, 0, sz, sz))
	// Base #786157 matching vegetation.js:21
	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 0x78, G: 0x61, B: 0x57, A: 255})
		}
	}
	blend := func(x, y int, sr, sg, sb, sa float64) {
		wx := ((x % sz) + sz) % sz
		wy := ((y % sz) + sz) % sz
		c := img.NRGBAAt(wx, wy)
		nr := uint8(float64(c.R)*(1-sa) + sr*sa)
		ng := uint8(float64(c.G)*(1-sa) + sg*sa)
		nb := uint8(float64(c.B)*(1-sa) + sb*sa)
		img.SetNRGBA(wx, wy, color.NRGBA{R: nr, G: ng, B: nb, A: 255})
	}
	for i := 0; i < 3200; i++ {
		x0 := rng.next() * sz
		y0 := rng.next()*float64(sz+60) - 54
		dx := rng.next()*5 - 2.5
		dy := rng.next() * 52
		w := int(1 + rng.next()*3)
		dark := rng.next() < 0.48
		sr, sg, sb, sa := 0xd5*1.0, 0xb4*1.0, 0x91*1.0, 0.27
		if dark {
			sr, sg, sb, sa = 0x28, 0x1d, 0x19, 0.40
		}
		steps := int(math.Max(1, math.Abs(dy)))
		for s := 0; s <= steps; s++ {
			t := float64(s) / float64(steps)
			px := int(x0 + dx*t)
			py := int(y0 + dy*t)
			for ox := -w / 2; ox <= w/2; ox++ {
				blend(px+ox, py, sr, sg, sb, sa)
			}
		}
	}
	return img
}

func buildLeafNoise3D() []byte {
	const dim = 64
	out := make([]byte, dim*dim*dim*4)
	var seed uint32 = 5731
	for i := 0; i < dim*dim*dim; i++ {
		seed = seed*1664525 + 1013904223
		v := byte(seed >> 24)
		off := i * 4
		out[off], out[off+1], out[off+2], out[off+3] = v, v, v, 255
	}
	return out
}

func buildTreeProto(rng *lcg, cypress, shrub, fir bool) treeProto {
	var cb canopyBuilder
	var wb woodBuilder
	if shrub {
		cb.cluster(rng, 0, 0.21, 0, 0.34, 0.41, 0.34, 0, 0, 0)
		for i := 0; i < 5; i++ {
			cb.cluster(rng, 0.22*math.Sin(float64(i)*2.4), 0.15, 0.22*math.Cos(float64(i)*2.4), 0.2, 0.32*rng.next()+0.13, 0.21, 0, 0, 0)
		}
	} else if fir {
		wb.limb(math3d.Vec3{Y: -0.1}, math3d.Vec3{Y: 0.94}, 0.022, 0.003, 7)
		for i := 0; i < 35; i++ {
			t := float64(i) / 35.0
			a := float64(i)*2.4 + rng.next()*0.33
			r := (0.245 - 0.191*t) * (0.64 + 0.53*rng.next())
			px, py, pz := math.Sin(a)*r*0.48, 0.18+0.76*t+rng.next()*0.037, math.Cos(a)*r*0.48
			cb.cluster(rng, px, py, pz, r*0.43, 0.039+0.023*rng.next(), r*0.64, a, 0.02+0.49*t+rng.next()*0.23, 0.24)
		}
		cb.cluster(rng, 0, 0.934, 0, 0.032, 0.089, 0.032, 0, 0, 0)
	} else if cypress {
		wb.limb(math3d.Vec3{Y: -0.08}, math3d.Vec3{Y: 0.93}, 0.017, 0.004, 6)
		for i := 0; i < 14; i++ {
			t := float64(i) / 14.0
			r := 0.078 - 0.058*t*t
			cb.cluster(rng, 0.38*r*math.Sin(float64(i)*2.4), 0.22+0.72*t, 0.38*r*math.Cos(float64(i)*2.4), r, 0.174-0.055*t, r, 0, 0, 0)
		}
	} else {
		fork := math3d.Vec3{X: float32(rng.next()*0.08 - 0.04), Y: float32(0.36 + rng.next()*0.1)}
		wb.limb(math3d.Vec3{Y: -0.09}, fork, 0.018, 0.011, 7)
		wb.limb(fork, math3d.Vec3{Y: 0.82}, 0.015, 0.005, 6)
		for i := 0; i < 9; i++ {
			a := float64(i) * 2.4
			r := 0.235 + rng.next()*0.09 - float64(i)*0.02
			p := math3d.Vec3{X: float32(math.Sin(a) * r), Y: float32(0.57 + float64(i)*0.031 + rng.next()*0.055), Z: float32(math.Cos(a) * r)}
			base := fork.Lerp(math3d.Vec3{Y: 0.82}, float32(i)*0.085)
			elbow := base.Lerp(p, 0.61)
			elbow.Y -= 0.047
			wb.limb(base, elbow, 0.009, 0.006, 5)
			wb.limb(elbow, p, 0.006, 0.002, 5)
			cb.cluster(rng, float64(p.X), float64(p.Y), float64(p.Z), 0.138, 0.091, 0.19, a, 0.24, 0)
			for j := 0; j < 3; j++ {
				dir := a + float64(j)*2.09
				cx := float64(p.X) + 0.134*math.Sin(dir)
				cy := float64(p.Y) + rng.next()*0.095
				cz := float64(p.Z) + 0.134*math.Cos(dir)
				cb.cluster(rng, cx, cy, cz, 0.098, 0.055+rng.next()*0.043, 0.127, dir, 0.27, 0.37)
			}
		}
	}
	return treeProto{crown: cb.mesh(), trunk: wb.mesh()}
}

func newVegetationData() *vegetationData {
	rng := lcg{s: 7283}
	bark := buildBarkTexture(&rng)
	protos := []treeProto{
		buildTreeProto(&rng, false, false, true),  // 0: fir A
		buildTreeProto(&rng, false, false, true),  // 1: fir B
		buildTreeProto(&rng, false, false, true),  // 2: fir C
		buildTreeProto(&rng, false, false, false), // 3: coastal pine A
		buildTreeProto(&rng, false, false, false), // 4: coastal pine B
		buildTreeProto(&rng, true, false, false),  // 5: cypress spire
		buildTreeProto(&rng, false, true, false),  // 6: roadside shrub
	}
	return &vegetationData{
		protos:     protos,
		crownInsts: make([][]treeInstance, len(protos)),
		trunkInsts: make([][]treeInstance, len(protos)),
		noise3D:    buildLeafNoise3D(),
		barkImg:    bark,
	}
}

func (v *vegetationData) addTree(rng *lcg, x, y, z, h float64, tall, needle bool) {
	var idx int
	var tintHex uint32
	if needle {
		idx = int(rng.next() * 3)
		tintHex = 0xb4dde8
	} else if tall {
		idx = 5
		tintHex = 0xb0d3dc
	} else {
		idx = 3
		if rng.next() >= 0.5 {
			idx = 4
		}
		tintHex = 0xe0e6bf
		if rng.next() >= 0.5 {
			tintHex = 0xfff8be
		}
	}
	yaw := float32(rng.next() * 2 * math.Pi)
	w := float32(h * (0.76 + rng.next()*0.47))
	hf := float32(h)
	m := math3d.TRS(math3d.Vec3{X: float32(x), Y: float32(y), Z: float32(z)}, math3d.QuatFromAxisAngle(math3d.Vec3Up(), yaw), math3d.Vec3{X: w, Y: hf, Z: w})
	v.trunkInsts[idx] = append(v.trunkInsts[idx], treeInstance{mat: m, color: math3d.Vec4{X: 1, Y: 1, Z: 1, W: 1}})
	v.crownInsts[idx] = append(v.crownInsts[idx], treeInstance{mat: m, color: hexCol(tintHex, 1)})

	// Lightweight shadow-casting proxy cone so every tree casts crisp 2048x2048 shadows on the asphalt!
	baseIdx := uint32(len(v.shadowVerts))
	r := w * 0.24
	if tall && !needle {
		r = hf * 0.11
	}
	apex := math3d.Vec3{X: float32(x), Y: float32(y) + hf*0.95, Z: float32(z)}
	bY := float32(y) + hf*0.24
	const sides = 5
	for i := 0; i < sides; i++ {
		a0 := float64(i) * 2 * math.Pi / sides
		a1 := float64(i+1) * 2 * math.Pi / sides
		p0 := math3d.Vec3{X: float32(x) + r*float32(math.Cos(a0)), Y: bY, Z: float32(z) + r*float32(math.Sin(a0))}
		p1 := math3d.Vec3{X: float32(x) + r*float32(math.Cos(a1)), Y: bY, Z: float32(z) + r*float32(math.Sin(a1))}
		sb := baseIdx + uint32(i*3)
		v.shadowVerts = append(v.shadowVerts, p0, apex, p1)
		v.shadowIndices = append(v.shadowIndices, sb, sb+1, sb+2)
	}
}

func (v *vegetationData) addShrub(colorHex uint32, x, y, z, w, h, d, yaw float64) {
	m := math3d.TRS(
		math3d.Vec3{X: float32(x), Y: float32(y), Z: float32(z)},
		math3d.QuatFromAxisAngle(math3d.Vec3Up(), float32(yaw)),
		math3d.Vec3{X: float32(w), Y: float32(h * 0.65), Z: float32(d)},
	)
	v.crownInsts[6] = append(v.crownInsts[6], treeInstance{mat: m, color: hexCol(colorHex, 1)})
}
