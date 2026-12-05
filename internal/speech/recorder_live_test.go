package speech

import (
	"os"
	"testing"
	"time"
)

// TestRecorderLive captures from the real microphone. It is skipped unless
// MOTTY_SPEECH_LIVE=1, because CI machines have no input device and the test
// would fail for a reason that says nothing about the code.
func TestRecorderLive(t *testing.T) {
	if os.Getenv("MOTTY_SPEECH_LIVE") != "1" {
		t.Skip("set MOTTY_SPEECH_LIVE=1 to capture from the microphone")
	}
	recorder, err := Start()
	if err != nil {
		t.Fatalf("open microphone: %v", err)
	}
	peak := 0.0
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		if level := recorder.Level(); level > peak {
			peak = level
		}
	}
	clip, err := recorder.Stop()
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if len(clip.WAV) <= wavHeaderSize {
		t.Fatalf("captured %d bytes, no audio", len(clip.WAV))
	}
	if clip.Duration < time.Second {
		t.Fatalf("duration = %s", clip.Duration)
	}
	out := os.Getenv("MOTTY_SPEECH_LIVE_OUT")
	if out == "" {
		out = "motty-query.wav"
	}
	if err := os.WriteFile(out, clip.WAV, 0o600); err != nil {
		t.Fatalf("write %s: %v", out, err)
	}
	t.Logf("captured %s, peak level %.2f, wrote %s (%d bytes)",
		clip.Duration.Round(time.Millisecond), peak, out, len(clip.WAV))
	if peak == 0 {
		t.Log("peak level was 0: the microphone is muted, or the default device is not the one in use")
	}
}

// TestTranscribeLive sends a recording to the configured recogniser. It is here
// to check the endpoint a person actually has, which a mock server cannot.
func TestTranscribeLive(t *testing.T) {
	base := os.Getenv("MOTTY_SPEECH_ASR_URL")
	if base == "" {
		t.Skip("set MOTTY_SPEECH_ASR_URL to test a real recogniser")
	}
	wav := os.Getenv("MOTTY_SPEECH_ASR_WAV")
	data, err := os.ReadFile(wav)
	if err != nil {
		t.Fatalf("read %s: %v", wav, err)
	}
	client := &HTTP{
		BaseURL: base,
		APIKey:  os.Getenv("MOTTY_SPEECH_ASR_KEY"),
		Model:   os.Getenv("MOTTY_SPEECH_ASR_MODEL"),
	}
	text, err := client.Transcribe(t.Context(), Clip{WAV: data}, "zh")
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	t.Logf("recognised: %s", text)
}

// TestLocalWhisperLive runs the install found on this machine against a real
// recording. Finding a program is not the same as it working: only a real binary
// with a real model can answer whether the command line this program builds is
// one it accepts, so the check stays out of the default run.
func TestLocalWhisperLive(t *testing.T) {
	wav := os.Getenv("MOTTY_SPEECH_LIVE_WAV")
	if wav == "" {
		t.Skip("set MOTTY_SPEECH_LIVE_WAV to transcribe a real recording")
	}
	data, err := os.ReadFile(wav)
	if err != nil {
		t.Fatalf("read %s: %v", wav, err)
	}
	command, found := LocalWhisper()
	if !found {
		t.Fatal("no local whisper.cpp was found to test")
	}
	language := os.Getenv("MOTTY_SPEECH_LIVE_LANG")
	if language == "" {
		language = "zh"
	}
	started := time.Now()
	text, err := command.Transcribe(t.Context(), Clip{WAV: data}, language)
	if err != nil {
		t.Fatalf("%s: %v", command.Path, err)
	}
	t.Logf("%s heard %q in %s", command.Path, text, time.Since(started).Round(time.Millisecond))
}
