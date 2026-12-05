// Package speech captures a short spoken query from the default microphone and
// turns it into text.
//
// The two halves are independent on purpose. Recording is local and always
// works. Transcription needs a recogniser, and which one is available differs
// per machine, so it is an interface with two implementations: an HTTP endpoint
// that speaks the OpenAI audio API, and an external command that takes a WAV
// file. A command is looked for on the machine before anything is asked of the
// reader, because a person who installed whisper.cpp has already chosen one.
// A build with neither still records, and the caller can say so.
package speech

import (
	"time"
)

// Clip is one recording: the audio as a WAV file, ready to send or hand to a
// command, and how long it ran.
type Clip struct {
	WAV      []byte
	Duration time.Duration
	// SampleRate and Channels describe what the WAV holds. A recogniser that
	// resamples needs them without parsing the header again.
	SampleRate int
	Channels   int
}

// Empty reports a clip too short to hold a word. A tap on the microphone should
// not cost a request that comes back with nothing.
func (clip Clip) Empty() bool {
	return clip.Duration < 300*time.Millisecond
}

// silenceLevel is the meter reading below which a recording is treated as
// silence. Ordinary speech at a laptop reaches about 0.5, and a quiet room sits
// under 0.02, so nothing real lives in between.
const silenceLevel = 0.02

// silentWindow is how much of a recording Silent reads. Measuring the whole
// clip is not needed to answer the question: what whisper turns into an
// invented line is a recording that never had anything in it, and a clip that
// opens in silence and only later picks up a voice is the same clip a reader
// would record and abandon. Twenty seconds of audio was 320k sample iterations
// on the window thread, which is where the stop press runs, so the check reads
// a bounded prefix instead.
const silentWindow = 2 * time.Second

// Silent reports whether the clip holds nothing worth handing to a recogniser.
//
// This is not politeness. A recogniser does not answer "nothing" to silence, it
// invents a line: two seconds of an open but quiet microphone came back from
// whisper as "(字幕製作:貝爾)". Sending that to the search box, or paying a
// service for it, is worse than saying the microphone heard nothing.
func (clip Clip) Silent() bool {
	if len(clip.WAV) <= wavHeaderSize {
		return true
	}
	return rmsLevel(clip.leadSamples()) < silenceLevel
}

// leadSamples is the part of the PCM that Silent reads: the opening of the
// recording, at most silentWindow long, or all of it when it is shorter. A clip
// that ends before the window is measured whole, so a very short recording is
// judged exactly as it was before the window existed.
func (clip Clip) leadSamples() []byte {
	pcm := clip.WAV[wavHeaderSize:]
	rate := clip.SampleRate
	if rate <= 0 {
		// The guard is for a hand-built clip in a test, not for the recorder,
		// which always fills these in: the window only has to be bounded, not
		// exact, for the answer to be the same.
		rate = 16000
	}
	channels := clip.Channels
	if channels <= 0 {
		channels = 1
	}
	window := int(silentWindow/time.Second) * rate * channels * 2
	if window <= 0 || window >= len(pcm) {
		return pcm
	}
	return pcm[:window]
}
