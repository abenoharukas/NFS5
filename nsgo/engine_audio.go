package main

import (
	"math"
	"math/rand"
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo-game/pkg/sound"
	"github.com/nsgo-dev/nsgo/audio"
	"github.com/nsgo-dev/nsgo/core"
)

const engineSampleRate = 48000

// engineAudio synthesizes a continuous 6-cylinder engine note (ported from engine.js)
// through NSGo's pure-Go sound.Mixer + lock-free PCMStream.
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
	// 60 cycles at 1800 rpm => 4 seconds of seamless wrapped 6-cyl pulses.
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
		mixer:  sound.NewMixer(cx, "nfs5.audio"),
		stream: sound.NewPCMStream(engineSampleRate, 1, engineSampleRate/4),
		rpm:    950,
		gain:   1.0,
		done:   make(chan struct{}),
	}
	fx := ea.mixer.StreamEffect(ea.stream, "sfx", 1)
	fx.Play(audio.Voice{Volume: 1})
	go ea.produceLoop()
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

	var phase float64
	var lpExhaust, lpCabin, lpRoad float64
	var curGain, curRPM, curLoad float64 = 0, 950, 0

	for {
		select {
		case <-ea.done:
			return
		default:
		}
		if ea.stream.CapacityFrames()-ea.stream.BufferedFrames() < chunk {
			// Avoid spinning tightly while audio buffer is full.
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
				targetMaster = gain * 0.36
			} else {
				targetMaster = gain * 0.48
			}
		}
		cabinCut := 5100.0
		if inside {
			cabinCut = 1250.0
		}
		cabinAlpha := 1 - math.Exp(-2*math.Pi*cabinCut/engineSampleRate)

		for i := 0; i < chunk; i++ {
			curRPM += (tRPM - curRPM) * 0.0025
			curLoad += (tLoad - curLoad) * 0.003
			curGain += (targetMaster - curGain) * 0.0035

			rate := curRPM / 1800.0
			phase += rate
			if phase >= loopLen {
				phase -= loopLen
			}
			i0 := int(phase)
			i1 := (i0 + 1) % len(loop)
			frac := phase - float64(i0)
			pulse := float64(loop[i0])*(1-frac) + float64(loop[i1])*frac

			rev := curRPM / 8000.0
			exCut := 320.0 + rev*520.0 + curLoad*580.0
			exAlpha := 1 - math.Exp(-2*math.Pi*exCut/engineSampleRate)
			lpExhaust += exAlpha * (pulse - lpExhaust)

			noise := rng.Float64()*2 - 1
			// Warm exhaust saturation + subtle intake & overrun texture.
			ex := math.Tanh(1.55*(lpExhaust*(0.42+0.48*curLoad)+pulse*(0.14+0.26*curLoad))) * 0.67
			intake := noise * (0.015 + curLoad*rev*0.08 + (1-curLoad)*rev*0.09)

			// Low-frequency road hum & barrier scrape noise.
			roadAlpha := 1 - math.Exp(-2*math.Pi*300.0/engineSampleRate)
			lpRoad += roadAlpha * (noise - lpRoad)
			road := lpRoad * math.Min(0.28, speed*0.0045)
			scrape := 0.0
			if contact {
				scrape = noise * 0.16
			}

			sig := ex + intake + road + scrape
			lpCabin += cabinAlpha * (sig - lpCabin)
			s := float32(lpCabin * curGain)
			if s > 0.95 {
				s = 0.95
			} else if s < -0.95 {
				s = -0.95
			}
			out[i] = s
		}
		ea.stream.Write(out)
	}
}
