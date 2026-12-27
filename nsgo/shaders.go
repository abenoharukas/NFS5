package main

// Exact WGSL ports of:
// 1. main.js skyShaderWGSL (animated fBM cumulus clouds + sun glow)
// 2. main.js seaShaderWGSL (crossed swells + ripples + Fresnel + sun glints + freighter reflection)
// 3. surfaces.js + main.js worldShaderWGSL (512x512 grain texture + asphalt tire tracks + cliff strata + masonry + 2048x2048 shadows + FogExp2)
// 4. canopy.js canopyShaderWGSL (instanced watercolor trees with 64x64x64 3D noise + grazing discard + 5-stop color ramp + shadows + FogExp2)
// 5. vegetation.js barkShaderWGSL (instanced tree trunks with procedural bark texture + shadows + FogExp2)
// 6. meadow.js meadowShaderWGSL (instanced grass blades & 5-petal yellow wildflowers + shadows + FogExp2)
// 7. r32.js haloShaderWGSL (additive radial red brake glow)
// 8. r32.js contactShadowWGSL (soft alpha-blended rounded-rect car shadow)
// 9. r32.js plateShaderWGSL (Japanese license plate texture)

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
	return vec4<f32>(pow(max(c, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2)), 1.0);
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
	return vec4<f32>(pow(max(c, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2)), 1.0);
}
`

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

fn gn(p: vec2<f32>) -> f32 {
	return textureSample(grain, grain_sampler, p / 512.0).r - 0.5;
}

fn seam(t: f32, width: f32) -> f32 {
	let aa = max(0.001, fwidth(t));
	return (1.0 - smoothstep(width, width + aa, abs(fract(t + 0.5) - 0.5))) * (1.0 - smoothstep(0.12, 0.52, aa));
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
	let fine = gn(q * 96.0);
	let mid = gn(q * 11.0);
	let coarse = gn(q * 1.55);

	var albedo = in.color.rgb;
	let n = normalize(in.normal);
	let sunDir = normalize(vec3<f32>(0.55, 0.83, -0.5));
	let dist = length(site - camera.eye.xyz);
	let vis = sample_directional_shadow(site, n);

	if (kind > 2.5) {
		let course = site.y * 2.6 + 0.016 * mid;
		let joint = (site.x + site.z) * 1.16 + floor(course) * 0.5 + 0.012 * mid;
		let mortar = max(seam(course, 0.021), seam(joint, 0.009));
		albedo = albedo * (0.93 + 0.24 * gn(floor(vec2<f32>(joint, course)) + 0.5) + 0.22 * coarse + 0.19 * mid + 0.31 * fine - 0.34 * mortar);
	} else if (kind > 1.5) {
		let face = vec2<f32>(site.z + site.x * 0.74, site.y);
		let strata = face.y + 0.12 * face.x + 0.55 * sin(face.x * 0.37) + 0.38 * gn(face * 0.42) + 0.105 * coarse;
		let ledge = gn(vec2<f32>(face.x * 0.27, strata * 2.2));
		let grainRock = gn(vec2<f32>(face.x * 1.6, strata * 8.0));
		let split = abs(gn(face * 0.53 + mid * 0.06) + 0.21 * grainRock);
		let fissure = 1.0 - smoothstep(0.012, 0.072 + fwidth(split), split);
		let detail = 1.0 - smoothstep(65.0, 210.0, dist);
		albedo = albedo * clamp(0.92 + 0.36 * gn(face * 0.31) + 0.39 * coarse + 0.31 * mid + 0.39 * fine + 0.42 * grainRock + 0.42 * ledge - 0.42 * fissure * detail, 0.27, 1.64);
		albedo = mix(albedo, vec3<f32>(0.086, 0.112, 0.043), 0.68 * smoothstep(0.14, 0.48, gn(face * 0.21) + 0.28 * coarse + 0.12 * mid));
	} else if (kind > 0.5) {
		let lateral = abs(in.uv.x);
		let tracks = abs(abs(lateral - 2.18) - 0.83);
		let wear = 1.0 - smoothstep(0.065, 0.48, tracks + 0.075 * coarse);
		let streak = gn(vec2<f32>(in.uv.x * 9.0, site.z * 0.23));
		let edge = smoothstep(3.85, 5.0, lateral + 0.16 * coarse + 0.11 * mid);
		albedo = albedo * (0.98 + 0.66 * fine + 0.21 * mid + 0.074 * coarse + 0.085 * streak - wear * (0.155 + 0.07 * streak));
		albedo = albedo + edge * vec3<f32>(0.048, 0.028, 0.009) * (0.8 + mid + coarse);
	} else {
		albedo = albedo * (0.93 + 0.53 * fine + 0.4 * mid + 0.45 * coarse + 0.27 * gn(q * 0.27));
	}

	// Exact main.js HemisphereLight(0xd4ecff, 0x99ae84, 1.88) + DirectionalLight(0xfff4cd, 2.75).
	let hemiMix = n.y * 0.5 + 0.5;
	let hemi = mix(vec3<f32>(0.32, 0.42, 0.23), vec3<f32>(0.65, 0.84, 1.0), hemiMix) * 0.76;
	let ndl = max(0.0, dot(n, sunDir));
	let sun = vec3<f32>(1.0, 0.91, 0.62) * (1.28 * ndl * vis);
	var rgb = albedo * (hemi + sun);

	let fogDensity = 0.00212;
	let fogFactor = 1.0 - exp(-fogDensity * fogDensity * dist * dist);
	let fogColor = vec3<f32>(0.46, 0.803, 0.946);
	rgb = mix(rgb, fogColor, clamp(fogFactor, 0.0, 1.0));
	return vec4<f32>(pow(max(rgb, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2)), 1.0);
}
`

// Exact 1:1 WGSL port of canopy.js!
// Uses real 64x64x64 texture_3d<f32> noise, grazing-angle discard, whole-tree crown + wash lighting, and 5-stop watercolor ramp!
const canopyShaderWGSL = `
struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) wash: vec2<f32>,
	@location(3) m0: vec4<f32>,
	@location(4) m1: vec4<f32>,
	@location(5) m2: vec4<f32>,
	@location(6) m3: vec4<f32>,
	@location(7) tint: vec4<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) leafSite: vec3<f32>,
	@location(1) crown: vec3<f32>,
	@location(2) stroke: vec2<f32>,
	@location(3) normal: vec3<f32>,
	@location(4) tint: vec4<f32>,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	let inst = mat4x4<f32>(in.m0, in.m1, in.m2, in.m3);
	let wp = (inst * vec4<f32>(in.pos, 1.0)).xyz;
	let m3 = mat3x3<f32>(in.m0.xyz, in.m1.xyz, in.m2.xyz);
	let scaleY = max(0.001, length(in.m1.xyz));
	out.leafSite = wp;
	out.crown = (m3 * in.pos) / scaleY;
	out.stroke = in.wash;
	out.normal = normalize(m3 * in.normal);
	out.tint = in.tint;
	out.clip = camera.view_proj * vec4<f32>(wp, 1.0);
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	var q = in.leafSite * vec3<f32>(0.79, 1.24, 0.85);
	q.y = q.y - 0.32 * q.x;
	let pool = textureSample(leafNoise, leafNoise_sampler, q * 0.023).r - 0.5;
	let bleed = textureSample(leafNoise, leafNoise_sampler, q * 0.088).r - 0.5;
	let grain = textureSample(leafNoise, leafNoise_sampler, q * 0.24).r - 0.5;
	let pigment = pool + 0.51 * bleed + 0.22 * grain;

	let viewDir = normalize(camera.eye.xyz - in.leafSite);
	let n = normalize(in.normal);
	let facing = abs(dot(n, viewDir));
	if (facing < max(0.08, 0.34 + 0.92 * bleed + 0.57 * grain + 0.28 * pool)) {
		discard;
	}

	let sunDir = normalize(vec3<f32>(0.55, 0.83, -0.5));
	let vis = sample_directional_shadow(in.leafSite, n);
	let side = dot(in.crown.xz, normalize(sunDir.xz)) / max(0.075, length(in.crown.xz));
	let sky = clamp(length(in.crown.xz) * 3.6 + in.crown.y * 0.64, 0.0, 1.0);
	let sun = max(0.0, dot(n, sunDir)) * vis * 1.15;
	let light = 0.04 + 0.32 * side + 0.32 * sky + 0.21 * in.stroke.x + 0.12 * in.stroke.y + 0.24 * sun + 0.34 * pigment;

	var shade = mix(vec3<f32>(0.019, 0.044, 0.044), vec3<f32>(0.045, 0.102, 0.074), smoothstep(0.12, 0.21, light));
	shade = mix(shade, vec3<f32>(0.106, 0.196, 0.114), smoothstep(0.39, 0.47, light));
	shade = mix(shade, vec3<f32>(0.294, 0.39, 0.17), smoothstep(0.62, 0.71, light));
	shade = mix(shade, vec3<f32>(0.71, 0.72, 0.35), smoothstep(0.84, 0.94, light));
	var rgb = shade * mix(vec3<f32>(1.0), in.tint.rgb, 0.58) * (0.96 + 0.29 * pigment);

	let dist = length(in.leafSite - camera.eye.xyz);
	let fogDensity = 0.00212;
	let fogFactor = 1.0 - exp(-fogDensity * fogDensity * dist * dist);
	let fogColor = vec3<f32>(0.46, 0.803, 0.946);
	rgb = mix(rgb, fogColor, clamp(fogFactor, 0.0, 1.0));
	return vec4<f32>(pow(max(rgb, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2)), 1.0);
}
`

const barkShaderWGSL = `
struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) m0: vec4<f32>,
	@location(4) m1: vec4<f32>,
	@location(5) m2: vec4<f32>,
	@location(6) m3: vec4<f32>,
	@location(7) tint: vec4<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) world_pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	let inst = mat4x4<f32>(in.m0, in.m1, in.m2, in.m3);
	let wp = (inst * vec4<f32>(in.pos, 1.0)).xyz;
	let m3 = mat3x3<f32>(in.m0.xyz, in.m1.xyz, in.m2.xyz);
	out.world_pos = wp;
	out.normal = normalize(m3 * in.normal);
	out.uv = in.uv;
	out.clip = camera.view_proj * vec4<f32>(wp, 1.0);
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let tex = textureSample(bark, bark_sampler, in.uv).rgb;
	let n = normalize(in.normal);
	let sunDir = normalize(vec3<f32>(0.55, 0.83, -0.5));
	let vis = sample_directional_shadow(in.world_pos, n);
	let hemi = mix(vec3<f32>(0.32, 0.42, 0.23), vec3<f32>(0.65, 0.84, 1.0), n.y * 0.5 + 0.5) * 0.72;
	let sun = vec3<f32>(1.0, 0.91, 0.62) * (1.18 * max(0.0, dot(n, sunDir)) * vis);
	var rgb = tex * (hemi + sun);

	let dist = length(in.world_pos - camera.eye.xyz);
	let fogDensity = 0.00212;
	let fogFactor = 1.0 - exp(-fogDensity * fogDensity * dist * dist);
	rgb = mix(rgb, vec3<f32>(0.46, 0.803, 0.946), clamp(fogFactor, 0.0, 1.0));
	return vec4<f32>(pow(max(rgb, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2)), 1.0);
}
`

const meadowShaderWGSL = `
struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) color: vec4<f32>,
	@location(4) m0: vec4<f32>,
	@location(5) m1: vec4<f32>,
	@location(6) m2: vec4<f32>,
	@location(7) m3: vec4<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) world_pos: vec3<f32>,
	@location(1) color: vec4<f32>,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	let inst = mat4x4<f32>(in.m0, in.m1, in.m2, in.m3);
	let wp = (inst * vec4<f32>(in.pos, 1.0)).xyz;
	out.world_pos = wp;
	out.color = in.color;
	out.clip = camera.view_proj * vec4<f32>(wp, 1.0);
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let n = vec3<f32>(0.0, 1.0, 0.0);
	let sunDir = normalize(vec3<f32>(0.55, 0.83, -0.5));
	let vis = sample_directional_shadow(in.world_pos, n);
	let hemi = vec3<f32>(0.65, 0.84, 1.0) * 0.72;
	let sun = vec3<f32>(1.0, 0.91, 0.62) * (1.15 * max(0.0, dot(n, sunDir)) * vis);
	var rgb = in.color.rgb * (hemi + sun);

	let dist = length(in.world_pos - camera.eye.xyz);
	let fogDensity = 0.00212;
	let fogFactor = 1.0 - exp(-fogDensity * fogDensity * dist * dist);
	rgb = mix(rgb, vec3<f32>(0.46, 0.803, 0.946), clamp(fogFactor, 0.0, 1.0));
	return vec4<f32>(pow(max(rgb, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2)), 1.0);
}
`

// Exact r32.js:63-75 additive red radial brake halo!
const haloShaderWGSL = `
struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) p: vec2<f32>,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.p = in.uv * 2.0 - vec2<f32>(1.0, 1.0);
	out.clip = camera.view_proj * (material.model * vec4<f32>(in.pos, 1.0));
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let a = 0.78 * exp(-4.8 * dot(in.p, in.p));
	return vec4<f32>(1.0, 0.08, 0.02, a);
}
`

// Exact r32.js:84-95 soft rounded-rect contact shadow under the R32!
const contactShadowWGSL = `
struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) p: vec2<f32>,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.p = (in.uv - vec2<f32>(0.5, 0.5)) * vec2<f32>(2.65, 5.36);
	out.clip = camera.view_proj * (material.model * vec4<f32>(in.pos, 1.0));
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let d = length(max(abs(in.p) - vec2<f32>(0.61, 1.73), vec2<f32>(0.0, 0.0)));
	let a = 0.68 * (1.0 - smoothstep(0.03, 0.7, d));
	return vec4<f32>(0.06, 0.046, 0.08, a);
}
`

// Textured R32 license plate shader ("品川 33 / ぬ 32-90").
const plateShaderWGSL = `
struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) uv: vec2<f32>,
	@location(1) normal: vec3<f32>,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	let wp = material.model * vec4<f32>(in.pos, 1.0);
	out.uv = in.uv;
	out.normal = normalize((material.model * vec4<f32>(in.normal, 0.0)).xyz);
	out.clip = camera.view_proj * wp;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let tex = textureSample(plate, plate_sampler, in.uv).rgb;
	let n = normalize(in.normal);
	let sunDir = normalize(vec3<f32>(0.55, 0.83, -0.5));
	let shade = 0.42 + 0.46 * max(0.0, dot(n, sunDir));
	return vec4<f32>(pow(max(tex * shade, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.2)), 1.0);
}
`

// Exact 1:1 WGSL port of r32.js runningLight(lens) + transparent clear headlamp glass!
const headlampShaderWGSL = `
struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) lensXY: vec2<f32>,
	@location(1) world_pos: vec3<f32>,
	@location(2) normal: vec3<f32>,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	let wp = material.model * vec4<f32>(in.pos, 1.0);
	out.lensXY = in.pos.xy * 32767.0;
	out.world_pos = wp.xyz;
	out.normal = normalize((material.model * vec4<f32>(in.normal, 0.0)).xyz);
	out.clip = camera.view_proj * wp;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let p = vec2<f32>(abs(in.lensXY.x), in.lensXY.y);
	let inner = length(p - vec2<f32>(6230.0, -1470.0)) / 545.0;
	let outer = length(p - vec2<f32>(7880.0, -1465.0)) / 570.0;
	let r = min(inner, outer);
	let aa = clamp(fwidth(r), 0.035, 0.45);
	let rim = 1.0 - smoothstep(0.94 - aa, 1.0 + aa, r);
	let core = exp(-3.2 * r * r);
	let glow = exp(-1.9 * r * r);
	let lampA = min(1.0, rim * (0.57 + 0.45 * core) + 0.42 * glow);
	let lampCol = vec3<f32>(1.0, 0.965 + 0.035 * core, 0.85 + 0.15 * core);

	// Subtle clear glass Fresnel tint around the glowing round lamps.
	let v = normalize(camera.eye.xyz - in.world_pos);
	let fres = pow(1.0 - clamp(abs(dot(normalize(in.normal), v)), 0.0, 1.0), 3.0);
	let glassA = 0.14 + 0.24 * fres;
	let a = max(glassA, lampA);
	let rgb = mix(vec3<f32>(0.72, 0.82, 0.92), lampCol, clamp(lampA / max(a, 0.001), 0.0, 1.0));
	return vec4<f32>(rgb, a);
}
`
