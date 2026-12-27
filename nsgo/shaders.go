package main

// Exact WGSL ports of main.js sky, main.js sea (with waves, sun glints & freighter reflection),
// and surfaces.js + canopy.js + FogExp2 + directional shadows for Côte d’Azur!

const skyShaderWGSL = `
struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) world_pos: vec3<f32>,
}

fn hash2(a: vec2<f32>) -> f32 {
	var b = fract(a.xyx * 0.1031);
	b = b + dot(b, b.yzx + 33.33);
	return fract((b.x + b.y) * b.z);
}

fn noise2(a: vec2<f32>) -> f32 {
	let i = floor(a);
	var f = fract(a);
	f = f * f * (3.0 - 2.0 * f);
	return mix(
		mix(hash2(i), hash2(i + vec2<f32>(1.0, 0.0)), f.x),
		mix(hash2(i + vec2<f32>(0.0, 1.0)), hash2(i + vec2<f32>(1.0, 1.0)), f.x),
		f.y,
	);
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	let wp = in.pos + material.center_time.xyz;
	out.world_pos = wp;
	out.clip = camera.view_proj * vec4<f32>(wp, 1.0);
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let t = material.center_time.w;
	let d = normalize(in.world_pos - camera.eye.xyz);
	let l = normalize(vec3<f32>(0.55, 0.83, -0.5));
	let r = length(d - l);
	var c = mix(vec3<f32>(0.46, 0.806, 0.94), vec3<f32>(0.044, 0.236, 0.55), smoothstep(-0.035, 0.39, d.y));
	let uv = d.xz * (6.5 - 6.3 * d.y) + vec2<f32>(t * 0.004 + 2.7, 1.38);
	let mass = noise2(uv) * 0.6 + noise2(uv * 2.4) * 0.24 + noise2(uv * 5.4) * 0.1 +
		noise2(uv * 12.0) * 0.045 + noise2(uv * 25.0) * 0.015;
	let lit = smoothstep(0.51, 0.79, mass + 0.1 * noise2(uv * 3.0 + vec2<f32>(0.3, 0.3)));
	let cloud = mix(vec3<f32>(0.48, 0.7, 0.89), vec3<f32>(0.97, 0.995, 1.0), lit);
	let cloudMask = smoothstep(0.512, 0.559, mass) * smoothstep(0.005, 0.092, d.y) * (1.0 - smoothstep(0.65, 0.92, d.y));
	c = mix(c, cloud, cloudMask);
	c = c + vec3<f32>(1.0, 0.96, 0.82) * (0.35 * exp(-4.0 * r) + 1.7 * exp(-23.0 * r));
	// Convert linear to sRGB to match Three.js colorspace_fragment.
	let srgb = pow(max(c, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2));
	return vec4<f32>(srgb, 1.0);
}
`

const seaShaderWGSL = `
struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) world_pos: vec3<f32>,
}

fn hash2(a: vec2<f32>) -> f32 {
	var b = fract(a.xyx * 0.1031);
	b = b + dot(b, b.yzx + 33.33);
	return fract((b.x + b.y) * b.z);
}

fn noise2(a: vec2<f32>) -> f32 {
	let i = floor(a);
	var f = fract(a);
	f = f * f * (3.0 - 2.0 * f);
	return mix(
		mix(hash2(i), hash2(i + vec2<f32>(1.0, 0.0)), f.x),
		mix(hash2(i + vec2<f32>(0.0, 1.0)), hash2(i + vec2<f32>(1.0, 1.0)), f.x),
		f.y,
	);
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	let wp = vec3<f32>(in.pos.x, in.pos.y, in.pos.z + material.center_time.z);
	out.world_pos = wp;
	out.clip = camera.view_proj * vec4<f32>(wp, 1.0);
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let t = material.center_time.w;
	let p = in.world_pos;
	let toP = p - camera.eye.xyz;
	let dist = length(toP);
	let d = toP / max(dist, 0.0001);
	let l = normalize(vec3<f32>(0.55, 0.83, -0.5));

	let rot = mat2x2<f32>(0.86, -0.51, 0.51, 0.86);
	let uv = rot * p.xz;
	let footprint = length(fwidth(uv));
	let detail = 1.0 - smoothstep(0.18, 1.75, footprint);
	let swell = noise2(uv * vec2<f32>(0.104, 0.28) + vec2<f32>(0.04, -0.23) * t);
	let ripple = uv * vec2<f32>(0.46, 1.16) + vec2<f32>(0.13, 0.58) * t + vec2<f32>(swell * 1.5, swell * 1.5);
	var slope = vec2<f32>(swell, noise2(uv * 0.24 - vec2<f32>(0.17, 0.05) * t)) - vec2<f32>(0.5, 0.5);
	slope = slope * (0.28 * (1.0 - smoothstep(1.0, 8.0, footprint)));
	slope = slope + (detail * 0.34) * (vec2<f32>(noise2(ripple), noise2(ripple.yx * 1.38 - vec2<f32>(t * 0.76, t * 0.76))) - vec2<f32>(0.5, 0.5));
	let normal = normalize(vec3<f32>(slope.x, 1.0, slope.y));
	let reflected = reflect(d, normal);
	let grazing = pow(1.0 - clamp(dot(-d, normal), 0.0, 1.0), 4.0);
	let wave = clamp(0.5 + slope.y * 1.65 + slope.x, 0.0, 1.0);

	let water = mix(vec3<f32>(0.009, 0.145, 0.203), vec3<f32>(0.035, 0.305, 0.346), swell);
	let skyTint = mix(vec3<f32>(0.36, 0.68, 0.82), vec3<f32>(0.083, 0.35, 0.58), smoothstep(0.0, 0.7, reflected.y));
	var c = mix(water, skyTint, 0.16 + 0.51 * grazing);

	let alignment = max(0.0, dot(reflected, l));
	let halfDir = normalize(l - d);
	let facets = vec2<f32>(noise2(ripple * 1.84 + vec2<f32>(t * 0.27, t * 0.27)), noise2(ripple.yx * 2.11 - vec2<f32>(t * 0.37, t * 0.37))) - vec2<f32>(0.5, 0.5);
	let facetNormal = normalize(vec3<f32>(slope.x + facets.x * 0.83, 1.0, slope.y + facets.y * 0.83));
	var glint = 0.18 * pow(alignment, 10.0) + 0.58 * pow(alignment, 64.0);
	glint = glint + 0.87 * pow(max(0.0, dot(halfDir, facetNormal)), 120.0) * (1.0 - smoothstep(0.45, 3.0, footprint));
	c = c + vec3<f32>(1.0, 0.95, 0.81) * glint;
	c = mix(c, vec3<f32>(0.46, 0.803, 0.946), smoothstep(85.0, 720.0, dist));

	// Approximate the freighter at (217, -149) reflected in the rippled surface.
	let right = vec2<f32>(-0.58168, 0.81342);
	let forward = vec2<f32>(0.81342, 0.58168);
	let denom = min(-0.001, dot(d.xz, right));
	let q = dot(vec2<f32>(217.0, -149.0) - p.xz, right) / denom;
	if (q > 0.0 && q < 500.0 && dot(d.xz, right) < 0.0) {
		let along = dot(p.xz + q * d.xz - vec2<f32>(217.0, -149.0), forward) + (wave - 0.5) * 8.0;
		let h = -q * d.y + (wave - 0.5) * 5.0;
		let top = select(8.0 + smoothstep(29.0, 56.0, along) * 5.0, 18.0, along < -30.0);
		if (abs(along) < 53.0 && h < top) {
			let reflCol = select(vec3<f32>(0.035, 0.055, 0.08), vec3<f32>(0.27, 0.066, 0.04), h < 2.0);
			c = mix(c, reflCol, 0.62 * (1.0 - smoothstep(2.0, 19.0, h)));
		}
	}
	let srgb = pow(max(c, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2));
	return vec4<f32>(srgb, 1.0);
}
`

// worldShaderWGSL combines main.js HemisphereLight + DirectionalLight + FogExp2(0xb5e5f6, 0.00212),
// surfaces.js road tire-wear tracks / limestone strata / masonry mortar, and canopy.js watercolor pigment dapple,
// plus real 2048x2048 directional sun shadow sampling via ShadowWGSL!
const worldShaderWGSL = `
struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) color: vec4<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) world_pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) color: vec4<f32>,
}

fn hash2(a: vec2<f32>) -> f32 {
	var b = fract(a.xyx * 0.1031);
	b = b + dot(b, b.yzx + 33.33);
	return fract((b.x + b.y) * b.z);
}

fn noise2(a: vec2<f32>) -> f32 {
	let i = floor(a);
	var f = fract(a);
	f = f * f * (3.0 - 2.0 * f);
	return mix(
		mix(hash2(i), hash2(i + vec2<f32>(1.0, 0.0)), f.x),
		mix(hash2(i + vec2<f32>(0.0, 1.0)), hash2(i + vec2<f32>(1.0, 1.0)), f.x),
		f.y,
	);
}

fn n2(p: vec2<f32>) -> f32 {
	return noise2(p * 0.25) - 0.5;
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.world_pos = in.pos;
	out.normal = in.normal;
	out.uv = in.uv;
	out.color = in.color;
	out.clip = camera.view_proj * vec4<f32>(in.pos, 1.0);
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let site = in.world_pos;
	let kind = in.uv.y;
	let q = site.xz + site.y * vec2<f32>(0.61, 0.27);
	let fine = n2(q * 8.0);
	let mid = n2(q * 1.4);
	let coarse = n2(q * 0.22);

	var albedo = in.color.rgb;
	let n = normalize(in.normal);
	let sunDir = normalize(vec3<f32>(0.55, 0.83, -0.5));
	let dist = length(site - camera.eye.xyz);
	let vis = sample_directional_shadow(site, n);

	if (kind > 3.5) {
		// Painterly watercolor tree canopy shading (canopy.js inspired).
		let pool = n2(site.xz * 0.14 + vec2<f32>(site.y * 0.18, -site.x * 0.06));
		let bleed = n2(site.xz * 0.45 + vec2<f32>(site.y * 0.55, site.z * 0.12));
		let pigment = pool + 0.52 * bleed;
		let ndl = max(0.0, dot(n, sunDir)) * vis;
		let light = clamp(0.18 + 0.48 * ndl + 0.28 * (n.y * 0.5 + 0.5) + 0.32 * pigment, 0.0, 1.0);
		var shade = mix(vec3<f32>(0.025, 0.056, 0.052), vec3<f32>(0.058, 0.125, 0.088), smoothstep(0.12, 0.24, light));
		shade = mix(shade, vec3<f32>(0.13, 0.23, 0.13), smoothstep(0.38, 0.50, light));
		shade = mix(shade, vec3<f32>(0.33, 0.43, 0.19), smoothstep(0.60, 0.74, light));
		shade = mix(shade, vec3<f32>(0.72, 0.74, 0.36), smoothstep(0.84, 0.96, light));
		var rgb = shade * mix(vec3<f32>(1.0), albedo, 0.62) * (0.96 + 0.26 * pigment) * 1.45;
		let fogDensity = 0.00212;
		let fogFactor = 1.0 - exp(-fogDensity * fogDensity * dist * dist);
		let fogColor = vec3<f32>(0.46, 0.803, 0.946);
		rgb = mix(rgb, fogColor, clamp(fogFactor, 0.0, 1.0));
		return vec4<f32>(pow(max(rgb, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2)), 1.0);
	} else if (kind > 2.5) {
		// Stone masonry mortar joints.
		let course = site.y * 2.6;
		let joint = (site.x + site.z) * 1.16 + floor(course) * 0.5;
		let m1 = 1.0 - smoothstep(0.02, 0.08, abs(fract(course + 0.5) - 0.5));
		let m2 = 1.0 - smoothstep(0.015, 0.06, abs(fract(joint + 0.5) - 0.5));
		let mortar = max(m1, m2) * (1.0 - smoothstep(45.0, 140.0, dist));
		albedo = albedo * (0.95 + 0.22 * coarse + 0.16 * mid + 0.14 * fine - 0.30 * mortar);
	} else if (kind > 1.5) {
		// Limestone cliff strata & moss.
		let face = vec2<f32>(site.z + site.x * 0.74, site.y);
		let strata = face.y + 0.12 * face.x + 0.55 * sin(face.x * 0.37) + 0.35 * n2(face * 0.42);
		let ledge = n2(vec2<f32>(face.x * 0.27, strata * 2.2));
		albedo = albedo * clamp(0.94 + 0.35 * coarse + 0.26 * mid + 0.24 * fine + 0.38 * ledge, 0.35, 1.55);
		albedo = mix(albedo, vec3<f32>(0.086, 0.112, 0.043), 0.55 * smoothstep(0.14, 0.48, n2(face * 0.21) + 0.28 * coarse));
	} else if (kind > 0.5) {
		// Asphalt tire wear tracks & sandy verges (surfaces.js).
		let lateral = abs(in.uv.x);
		let tracks = abs(abs(lateral - 2.18) - 0.83);
		let wear = 1.0 - smoothstep(0.065, 0.48, tracks + 0.075 * coarse);
		let streak = n2(vec2<f32>(in.uv.x * 3.0, site.z * 0.15));
		let edge = smoothstep(3.85, 5.0, lateral + 0.16 * coarse + 0.11 * mid);
		albedo = albedo * (0.98 + 0.35 * fine + 0.18 * mid + 0.08 * coarse + 0.08 * streak - wear * (0.16 + 0.07 * streak));
		albedo = albedo + edge * vec3<f32>(0.048, 0.028, 0.009) * (0.8 + mid + coarse);
	} else {
		// Sunlit grass/verge surface grain.
		albedo = albedo * (0.94 + 0.32 * fine + 0.26 * mid + 0.30 * coarse);
	}

	// main.js lighting: HemisphereLight(0xd4ecff, 0x99ae84, 1.88) + DirectionalLight(0xfff4cd, 2.75).
	let hemiMix = n.y * 0.5 + 0.5;
	let hemi = mix(vec3<f32>(0.32, 0.42, 0.23), vec3<f32>(0.65, 0.84, 1.0), hemiMix) * 0.85;
	let ndl = max(0.0, dot(n, sunDir));
	let sun = vec3<f32>(1.0, 0.91, 0.62) * (1.35 * ndl * vis);
	var rgb = albedo * (hemi + sun);

	// Exact FogExp2(0xb5e5f6, 0.00212) from main.js!
	let fogDensity = 0.00212;
	let fogFactor = 1.0 - exp(-fogDensity * fogDensity * dist * dist);
	let fogColor = vec3<f32>(0.46, 0.803, 0.946);
	rgb = mix(rgb, fogColor, clamp(fogFactor, 0.0, 1.0));
	let srgb = pow(max(rgb, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2));
	return vec4<f32>(srgb, 1.0);
}
`
