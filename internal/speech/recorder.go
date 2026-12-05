package speech

import (
	"bytes"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/vivaui/viva/audio"
)

// SampleRate is the rate recordings are captured at. Sixteen kilohertz is what
// speech recognisers are trained on; capturing at the device's own 48 kHz and
// resampling afterwards would cost more than asking for it directly.
const SampleRate = 16000

// MaxDuration is the longest a single query may run. A spoken search is one
// sentence; anything longer is a mistake, and an unbounded capture in a window
// that stays open would hold the microphone forever.
const MaxDuration = 20 * time.Second

var (
	// ErrNoMicrophone says the machine has no input device the audio package can
	// open. It is the normal state on a server, not a fault to report as one.
	ErrNoMicrophone = errors.New("speech: no microphone is available")
	// ErrRecording says the capture device failed while the query was running.
	ErrRecording = errors.New("speech: the microphone stopped mid-recording")
	// ErrAlreadyStopped says Stop was called on a recorder that had finished.
	ErrAlreadyStopped = errors.New("speech: the recorder already stopped")
)

// Recorder captures from the default microphone into memory.
type Recorder struct {
	input *audio.Input
	done  chan struct{}

	mu      sync.Mutex
	pcm     bytes.Buffer
	level   float64
	failed  error
	stopped bool

	started time.Time
	// collected is how much audio the buffer holds, kept apart from the buffer
	// so a read of it never has to look at the bytes.
	collected time.Duration
}

// Start opens the default microphone and begins capturing.
func Start() (*Recorder, error) {
	input, err := audio.OpenInput(audio.Format{SampleRate: SampleRate, Channels: 1})
	if err != nil {
		return nil, ErrNoMicrophone
	}
	recorder := &Recorder{
		input:   input,
		done:    make(chan struct{}),
		started: time.Now(),
	}
	recorder.pcm.Grow(PCMBytes(int(MaxDuration/time.Second), SampleRate, 1))
	go recorder.run()
	return recorder, nil
}

// run drains the capture device until the buffer holds the maximum, the device
// fails, or the recorder is stopped.
func (recorder *Recorder) run() {
	defer close(recorder.done)
	// One read is 40 ms of audio: small enough that Stop keeps what was said
	// right up to the press, large enough not to spin the CPU.
	const chunk = 640
	buffer := make([]byte, chunk*2)
	for {
		n, err := recorder.input.Read(buffer)
		if n > 0 {
			recorder.store(buffer[:n])
		}
		if err != nil {
			recorder.mu.Lock()
			if !recorder.stopped {
				recorder.failed = ErrRecording
			}
			recorder.mu.Unlock()
			return
		}
		recorder.mu.Lock()
		full := recorder.collected >= MaxDuration
		recorder.mu.Unlock()
		if full {
			return
		}
	}
}

// store appends captured samples and updates the level the interface shows.
func (recorder *Recorder) store(pcm []byte) {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.stopped {
		return
	}
	if recorder.collected >= MaxDuration {
		return
	}
	if _, err := recorder.pcm.Write(pcm); err != nil {
		recorder.failed = err
		return
	}
	recorder.collected += time.Duration(len(pcm)/2) * time.Second / SampleRate
	recorder.level = rmsLevel(pcm)
}

// Level is how loud the last chunk was, from 0 to 1. The interface draws it as
// a meter so a silent microphone — muted, or the wrong device — is visible
// before the recording ends rather than after it is transcribed to nothing.
func (recorder *Recorder) Level() float64 {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	return recorder.level
}

// Elapsed is how long the recording has run.
func (recorder *Recorder) Elapsed() time.Duration {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	return recorder.collected
}

// Full reports whether the recording reached its limit and stopped on its own.
func (recorder *Recorder) Full() bool {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	return recorder.collected >= MaxDuration
}

// Stop ends the capture and returns what was recorded.
func (recorder *Recorder) Stop() (Clip, error) {
	recorder.mu.Lock()
	if recorder.stopped {
		recorder.mu.Unlock()
		return Clip{}, ErrAlreadyStopped
	}
	recorder.stopped = true
	recorder.mu.Unlock()

	_ = recorder.input.Close()
	<-recorder.done

	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.failed != nil && recorder.pcm.Len() == 0 {
		return Clip{}, recorder.failed
	}
	pcm := append([]byte(nil), recorder.pcm.Bytes()...)
	duration := time.Duration(len(pcm)/2) * time.Second / SampleRate
	return Clip{
		WAV:        EncodeWAV(pcm, SampleRate, 1),
		Duration:   duration,
		SampleRate: SampleRate,
		Channels:   1,
	}, nil
}

// Abandon releases the microphone and throws the audio away.
func (recorder *Recorder) Abandon() {
	recorder.mu.Lock()
	already := recorder.stopped
	recorder.stopped = true
	recorder.mu.Unlock()
	if already {
		return
	}
	_ = recorder.input.Close()
	<-recorder.done
}

// rmsLevel turns one chunk of 16-bit samples into a 0..1 loudness. The scale is
// deliberately generous: speech at a normal distance sits well below full scale,
// and a meter that barely moves reads as a broken microphone.
func rmsLevel(pcm []byte) float64 {
	if len(pcm) < 2 {
		return 0
	}
	var sum float64
	samples := len(pcm) / 2
	for i := 0; i+1 < len(pcm); i += 2 {
		value := float64(int16(pcm[i]) | int16(pcm[i+1])<<8)
		sum += value * value
	}
	mean := sum / float64(samples)
	// Full scale is 32768; the square root of the mean square is the RMS. The
	// gain lifts ordinary speech, which sits near 0.02 of full scale, into the
	// middle of the meter.
	level := math.Sqrt(mean) / 32768 * levelGain
	if level > 1 {
		level = 1
	}
	return level
}

// levelGain is how much the meter amplifies the raw RMS. Values around 3000 RMS
// — someone talking at a laptop — reach roughly 0.5 of the bar.
const levelGain = 6
