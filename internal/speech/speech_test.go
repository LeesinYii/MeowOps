package speech

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestEncodeWAVWritesAReadableHeader(t *testing.T) {
	pcm := []byte{1, 0, 2, 0, 3, 0}
	wav := EncodeWAV(pcm, 16000, 1)
	if len(wav) != wavHeaderSize+len(pcm) {
		t.Fatalf("length = %d", len(wav))
	}
	if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		t.Fatalf("container = %q/%q", wav[0:4], wav[8:12])
	}
	if rate := binary.LittleEndian.Uint32(wav[24:28]); rate != 16000 {
		t.Fatalf("rate = %d", rate)
	}
	if channels := binary.LittleEndian.Uint16(wav[22:24]); channels != 1 {
		t.Fatalf("channels = %d", channels)
	}
	if size := binary.LittleEndian.Uint32(wav[40:44]); int(size) != len(pcm) {
		t.Fatalf("data size = %d", size)
	}
	if !strings.Contains(string(wav[36:40]), "data") {
		t.Fatalf("data chunk = %q", wav[36:40])
	}
}

func TestClipEmptyRejectsATap(t *testing.T) {
	if !(Clip{Duration: 100 * time.Millisecond}).Empty() {
		t.Fatal("a 100 ms tap should count as empty")
	}
	if (Clip{Duration: time.Second}).Empty() {
		t.Fatal("a one second clip is not empty")
	}
}

func TestHTTPTranscriberSendsTheAudioAndReadsTheText(t *testing.T) {
	var gotModel, gotLanguage, gotFile string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer secret" {
			t.Errorf("auth = %q", auth)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("form: %v", err)
		}
		gotModel = r.FormValue("model")
		gotLanguage = r.FormValue("language")
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Errorf("file: %v", err)
		} else {
			data, _ := io.ReadAll(file)
			gotFile = string(data[0:4])
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"text": "  语义搜索  "})
	}))
	defer server.Close()

	client := &HTTP{BaseURL: server.URL + "/v1", APIKey: "secret", Model: "whisper-1"}
	text, err := client.Transcribe(context.Background(), Clip{WAV: EncodeWAV([]byte{0, 0}, 16000, 1)}, "zh")
	if err != nil {
		t.Fatal(err)
	}
	if text != "语义搜索" {
		t.Fatalf("text = %q", text)
	}
	if gotModel != "whisper-1" || gotLanguage != "zh" || gotFile != "RIFF" {
		t.Fatalf("model=%q language=%q file=%q", gotModel, gotLanguage, gotFile)
	}
}

func TestHTTPTranscriberAcceptsABaseURLWithoutVersion(t *testing.T) {
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"text":"好"}`))
	}))
	defer server.Close()
	client := &HTTP{BaseURL: server.URL}
	if _, err := client.Transcribe(context.Background(), Clip{WAV: []byte("RIFF")}, ""); err != nil {
		t.Fatal(err)
	}
	if path != "/audio/transcriptions" {
		t.Fatalf("path = %q", path)
	}
}

func TestHTTPTranscriberExplainsARejectedKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid api key", http.StatusUnauthorized)
	}))
	defer server.Close()
	client := &HTTP{BaseURL: server.URL}
	_, err := client.Transcribe(context.Background(), Clip{WAV: []byte("RIFF")}, "")
	if err == nil || !strings.Contains(err.Error(), "rejected the key") {
		t.Fatalf("err = %v", err)
	}
}

func TestHTTPTranscriberReportsSilence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"text":"   "}`))
	}))
	defer server.Close()
	client := &HTTP{BaseURL: server.URL}
	_, err := client.Transcribe(context.Background(), Clip{WAV: []byte("RIFF")}, "")
	if err != ErrSilent {
		t.Fatalf("err = %v", err)
	}
}

func TestCommandTranscriberRunsAnExternalProgram(t *testing.T) {
	// The test binary stands in for whisper: told to help, it prints the text a
	// recogniser would print and checks that it was handed a real WAV file.
	command := &Command{
		Path: os.Args[0],
		Args: []string{"-test.run=TestSpeechHelperProcess", "--", "{wav}", "{lang}"},
		Dir:  ".",
	}
	t.Setenv("MOTTY_SPEECH_HELPER_PROCESS", "1")
	text, err := command.Transcribe(context.Background(), Clip{WAV: EncodeWAV([]byte{0, 0}, 16000, 1)}, "zh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "语义搜索") {
		t.Fatalf("text = %q", text)
	}
}

// TestSpeechHelperProcess is not a test: it is the program the transcriber runs.
func TestSpeechHelperProcess(t *testing.T) {
	if os.Getenv("MOTTY_SPEECH_HELPER_PROCESS") != "1" {
		t.Skip("helper process only")
	}
	args := os.Args
	wav := ""
	lang := ""
	for i, arg := range args {
		if arg == "--" && i+2 < len(args) {
			wav, lang = args[i+1], args[i+2]
		}
	}
	data, err := os.ReadFile(wav)
	if err != nil {
		os.Stderr.WriteString(err.Error())
		os.Exit(2)
	}
	if len(data) < wavHeaderSize || string(data[0:4]) != "RIFF" {
		os.Stderr.WriteString("not a wav")
		os.Exit(2)
	}
	if lang != "zh" {
		os.Stderr.WriteString("language placeholder was not replaced")
		os.Exit(2)
	}
	os.Stdout.WriteString("[00:00:00.000 --> 00:00:02.000] 语义搜索\n")
	os.Exit(0)
}

func TestStripTimestampsRemovesWhisperPrefixes(t *testing.T) {
	got := StripTimestamps("[00:00:00.000 --> 00:00:02.000] 语义搜索\n\n[00:00:02.000 --> 00:00:03.000] 怎么做\n")
	if got != "语义搜索 怎么做" {
		t.Fatalf("got = %q", got)
	}
	if plain := StripTimestamps("直接就是文本"); plain != "直接就是文本" {
		t.Fatalf("plain = %q", plain)
	}
}

func TestRMSLevelFollowsTheSignal(t *testing.T) {
	quiet := make([]byte, 3200) // one second of silence
	if level := rmsLevel(quiet); level != 0 {
		t.Fatalf("silence = %v", level)
	}
	// A constant amplitude of 3000 is someone talking at a laptop; the meter
	// should sit near the middle rather than at either end.
	loud := make([]byte, 3200)
	for i := 0; i+1 < len(loud); i += 2 {
		loud[i] = byte(3000 & 0xFF)
		loud[i+1] = byte(3000 >> 8)
	}
	level := rmsLevel(loud)
	if level < 0.3 || level > 0.8 {
		t.Fatalf("speech level = %v, want between 0.3 and 0.8", level)
	}
	// Full scale must not overflow the bar.
	full := make([]byte, 3200)
	for i := 0; i+1 < len(full); i += 2 {
		full[i] = 0xFF
		full[i+1] = 0x7F
	}
	if capped := rmsLevel(full); capped != 1 {
		t.Fatalf("full scale = %v", capped)
	}
}

// A recogniser answers silence with an invented line rather than with nothing,
// so silence has to be caught here, before it becomes a search.
func TestASilentClipIsNotWorthRecognising(t *testing.T) {
	quiet := EncodeWAV(make([]byte, 32000), 16000, 1)
	if !(Clip{WAV: quiet, Duration: time.Second}).Silent() {
		t.Fatal("a second of silence was taken for speech")
	}
	if !(Clip{}).Silent() {
		t.Fatal("a clip with no audio at all was taken for speech")
	}
	speech := make([]byte, 32000)
	for i := 0; i+1 < len(speech); i += 2 {
		speech[i] = byte(3000 & 0xFF)
		speech[i+1] = byte(3000 >> 8)
	}
	if (Clip{WAV: EncodeWAV(speech, 16000, 1), Duration: time.Second}).Silent() {
		t.Fatal("speech was thrown away as silence")
	}
}

// The check reads only the opening of a recording to stay cheap, so the
// boundary has to be pinned. What it must not do is let a loud tail talk it out
// of the answer its own first two seconds gave, nor throw away a clip that
// starts with a word.
func TestSilenceIsJudgedByTheStartOfALongRecording(t *testing.T) {
	const rate = 16000
	const duration = 30 * time.Second
	pcm := make([]byte, int(duration/time.Second)*rate*2) // 16-bit mono
	// Speech from the third second on: the tail is loud, the opening is not.
	for i := 2 * rate * 2; i+1 < len(pcm); i += 2 {
		pcm[i] = byte(3000 & 0xFF)
		pcm[i+1] = byte(3000 >> 8)
	}
	clip := func(pcm []byte) Clip {
		return Clip{WAV: EncodeWAV(pcm, rate, 1), Duration: duration, SampleRate: rate, Channels: 1}
	}
	if !clip(pcm).Silent() {
		t.Fatal("a recording that opens in silence was measured by its loud tail")
	}
	// The same audio with the speech moved to the front is worth sending, so
	// the window cannot answer "silent" for every long clip.
	spoken := make([]byte, len(pcm))
	copy(spoken, pcm[2*rate*2:])
	if clip(spoken).Silent() {
		t.Fatal("a recording that opens with speech was thrown away")
	}
	// Anything shorter than the window is measured whole, and an empty clip
	// still short-circuits: the guarantee here is the window, not the reading.
	if !(Clip{WAV: EncodeWAV(make([]byte, rate), rate, 1), Duration: 500 * time.Millisecond}).Silent() {
		t.Fatal("half a second of silence was taken for speech")
	}
	if !(Clip{}).Silent() {
		t.Fatal("a clip with no audio at all was taken for speech")
	}
}
