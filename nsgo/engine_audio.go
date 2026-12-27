package main

import (
	"fmt"
	"math"
	"math/rand"
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo-game/pkg/sound"
	"github.com/nsgo-dev/nsgo/audio"
	"github.com/nsgo-dev/nsgo/core"
)

const engineSampleRate = 48000

// biquad implements a standard Audio EQ Cookbook 2nd-order filter (LP, BP, Peaking)
// matching Web Audio's BiquadFilterNode used in engine.js.
type biquad struct {
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     float64
}

func (f *biquad) setLowpass(sr, hz, q float64) {
	if hz < 20 {
		hz = 20
	}
	if hz > sr*0.45 {
		hz = sr * 0.45
	}
	w0 := 2 * math.Pi * hz / sr
	cw := math.Cos(w0)
	alpha := math.Sin(w0) / (2 * q)
	a0 := 1 + alpha
	f.b0 = ((1 - cw) * 0.5) / a0
	f.b1 = (1 - cw) / a0
	f.b2 = f.b0
	f.a1 = (-2 * cw) / a0
	f.a2 = (1 - alpha) / a0
}

func (f *biquad) setBandpass(sr, hz, q float64) {
	if hz < 20 {
		hz = 20
	}
	if hz > sr*0.45 {
		hz = sr * 0.45
	}
	w0 := 2 * math.Pi * hz / sr
	cw := math.Cos(w0)
	alpha := math.Sin(w0) / (2 * q)
	a0 := 1 + alpha
	f.b0 = alpha / a0
	f.b1 = 0
	f.b2 = -alpha / a0
	f.a1 = (-2 * cw) / a0
	f.a2 = (1 - alpha) / a0
}

func (f *biquad) setPeaking(sr, hz, q, gainDB float64) {
	w0 := 2 * math.Pi * hz / sr
	cw := math.Cos(w0)
	alpha := math.Sin(w0) / (2 * q)
	A := math.Pow(10, gainDB/40)
	a0 := 1 + alpha/A
	f.b0 = (1 + alpha*A) / a0
	f.b1 = (-2 * cw) / a0
	f.b2 = (1 - alpha*A) / a0
	f.a1 = f.b1
	f.a2 = (1 - alpha/A) / a0
}

func (f *biquad) process(x float64) float64 {
	y := f.b0*x + f.b1*f.x1 + f.b2*f.x2 - f.a1*f.y1 - f.a2*f.y2
	f.x2, f.x1 = f.x1, x
	f.y2, f.y1 = f.y1, y
	return y
}

// engineAudio synthesizes the exact 6-cylinder RB26 sound graph from engine.js
// over NSGo's real-time software PCM mixer (hardware CoreAudio/WASAPI/ALSA output).
type engineAudio struct {
	mixer  *sound.Mixer
	stream *sound.PCMStream
	muted  atomic.Bool

	mu       sync.Mutex
	rpm      float64
	load     float64
	speed    float64
	contact  bool
	inside   bool
	audible  bool
	gain     float64
	stopOnce sync.Once
	done     chan struct{}
}

func bakeCombustionLoop(sr int) []float32 {
	cycles := 60
	n := sr * cycles / 15
	buf := make([]float32, n)
	rng := rand.New(rand.NewSource(5731))
	strength := [6]float64{1.0, 0.79, 0.93, 0.86, 1.04, 0.74}
	pulseLen := int(float64(sr) * 0.018)
	for k := 0; k < cycles*6; k++ {
		start := int(math.Round((float64(k) + 0.035*rng.Float64()) * float64(n) / float64(cycles*6)))
		g := strength[k%6] * (0.83 + 0.32*rng.Float64())
		w := 0.0016 + 0.00065*rng.Float64()
		for i := 0; i < pulseLen; i++ {
			u := float64(i) / (float64(sr) * w)
			pressure := (1 - math.Exp(-14*u)) * math.Exp(-u)
			flow := 0.24 * (rng.Float64()*2 - 1)
			buf[(start+i)%n] += float32(g * pressure * (1 - u + flow))
		}
	}
	return buf
}

func newEngineAudio(cx *core.Scope) *engineAudio {
	ea := &engineAudio{
		stream: sound.NewPCMStream(engineSampleRate, 1, engineSampleRate/4),
		rpm:    900,
		gain:   1.0,
		done:   make(chan struct{}),
	}
	mixer, err := sound.NewRealtimeMixer(cx, "nfs5.audio", sound.SoftwareOutputOptions{
		SampleRate: engineSampleRate,
		Channels:   2,
	})
	if err != nil {
		fmt.Printf("nfs5 audio: realtime output unavailable (%v)\n", err)
		mixer = sound.NewMixer(cx, "nfs5.audio")
	} else {
		fmt.Printf("nfs5 audio: realtime output started (%d Hz stereo)\n", engineSampleRate)
	}
	mixer.SetDefaultMaster(1.0)
	mixer.SetDefaultVolume("sfx", 1.0)
	ea.mixer = mixer

	// Pre-fill a small silent prime block before starting playback so the audio thread never starves.
	ea.stream.Write(make([]float32, 1024))
	go ea.produceLoop()
	fx := mixer.StreamEffect(ea.stream, "sfx", 1)
	fx.Play(audio.Voice{Volume: 1.0})
	return ea
}

func (ea *engineAudio) setMuted(m bool) {
	ea.muted.Store(m)
}

func (ea *engineAudio) isMuted() bool {
	return ea.muted.Load()
}

func (ea *engineAudio) update(rpm, load, speed float64, contact, inside, audible bool, gain float64) {
	ea.mu.Lock()
	ea.rpm = rpm
	ea.load = load
	ea.speed = speed
	ea.contact = contact
	ea.inside = inside
	ea.audible = audible
	ea.gain = gain
	ea.mu.Unlock()
}

func (ea *engineAudio) close() {
	ea.stopOnce.Do(func() {
		close(ea.done)
		ea.stream.Close()
	})
}

func (ea *engineAudio) produceLoop() {
	loop := bakeCombustionLoop(engineSampleRate)
	loopLen := float64(len(loop))
	const chunk = 256
	out := make([]float32, chunk)
	rng := rand.New(rand.NewSource(993))

	var exhaustF, bodyF, warmthF, intakeF, rumbleF, inductionF, overrunF, roadF, scrapeF, cabinF biquad
	bodyF.setLowpass(engineSampleRate, 235, 1.1)
	warmthF.setPeaking(engineSampleRate, 185, 0.72, 3.0)
	rumbleF.setBandpass(engineSampleRate, 160, 0.85)
	inductionF.setBandpass(engineSampleRate, 1150, 1.2)
	overrunF.setBandpass(engineSampleRate, 245, 1.5)
	roadF.setLowpass(engineSampleRate, 300, 0.6)
	scrapeF.setBandpass(engineSampleRate, 1750, 0.85)

	var phase float64
	var curRPM, curLoad, curGain, curCabinHz, curScrape float64 = 900, 0, 0, 5100, 0

	for {
		select {
		case <-ea.done:
			return
		default:
		}
		if ea.stream.CapacityFrames()-ea.stream.BufferedFrames() < chunk {
			yieldPause()
			continue
		}
		ea.mu.Lock()
		tRPM := ea.rpm
		tLoad := ea.load
		speed := ea.speed
		contact := ea.contact
		inside := ea.inside
		audible := ea.audible && !ea.muted.Load()
		gain := ea.gain
		ea.mu.Unlock()

		if tRPM < 750 {
			tRPM = 750
		}
		if tRPM > 8200 {
			tRPM = 8200
		}
		targetMaster := 0.0
		if audible {
			if inside {
				targetMaster = gain * 0.42
			} else {
				targetMaster = gain * 0.55
			}
		}
		targetCabin := 5100.0
		if inside {
			targetCabin = 1250.0
		}
		targetScrape := 0.0
		if contact {
			targetScrape = 0.29
		}

		// Update dynamic filter coefficients once per 256-sample block (~5.3 ms).
		rev := curRPM / 8000.0
		exhaustF.setLowpass(engineSampleRate, 320+rev*480+curLoad*560, 0.65)
		intakeF.setBandpass(engineSampleRate, 590+rev*450, 1.4)
		cabinF.setLowpass(engineSampleRate, curCabinHz, 0.707)

		exVol := 0.36 + 0.46*curLoad
		bodyVol := 0.20 + 0.22*curLoad
		rumbleVol := 0.048 + curLoad*0.11
		intakeVol := 0.15 + curLoad*0.37
		indVol := 0.016 + curLoad*rev*0.19
		overVol := (1 - curLoad) * rev * 0.36
		roadVol := speed * 0.004

		for i := 0; i < chunk; i++ {
			curRPM += (tRPM - curRPM) * 0.0018
			curLoad += (tLoad - curLoad) * 0.0012
			curGain += (targetMaster - curGain) * 0.0018
			curCabinHz += (targetCabin - curCabinHz) * 0.0015
			curScrape += (targetScrape - curScrape) * 0.002

			phase += curRPM / 1800.0
			if phase >= loopLen {
				phase -= loopLen
			}
			i0 := int(phase)
			i1 := (i0 + 1) % len(loop)
			frac := phase - float64(i0)
			firing := float64(loop[i0])*(1-frac) + float64(loop[i1])*frac
			nz := rng.Float64()*2 - 1

			// Exhaust warmth + soft tanh saturation stage (exact engine.js topology).
			warmBus := exhaustF.process(firing)*exVol + bodyF.process(firing)*bodyVol + rumbleF.process(nz)*rumbleVol
			saturated := math.Tanh(1.55*warmthF.process(warmBus)) * 0.67

			// Intake, induction, overrun, road & scrape outside saturation.
			dryBus := intakeF.process(firing)*intakeVol +
				inductionF.process(nz)*indVol +
				overrunF.process(nz)*overVol +
				roadF.process(nz)*roadVol +
				scrapeF.process(nz)*curScrape

			sig := cabinF.process(saturated+dryBus) * curGain
			if sig > 0.96 {
				sig = 0.96
			} else if sig < -0.96 {
				sig = -0.96
			}
			out[i] = float32(sig)
		}
		ea.stream.Write(out)
	}
}
