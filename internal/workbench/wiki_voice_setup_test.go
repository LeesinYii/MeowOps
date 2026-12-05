package workbench

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"motty/internal/speech"
)

// A Windows path has a space in it. A command line that splits on spaces turns
// C:\Program Files\… into a program called C:\Program and four arguments.
func TestSplitCommandLineKeepsAQuotedPath(t *testing.T) {
	path, args, err := splitCommandLine(`"C:\Program Files\whisper\whisper-cli.exe" -m ggml-base.bin -f {wav}`)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if path != `C:\Program Files\whisper\whisper-cli.exe` {
		t.Fatalf("program = %q", path)
	}
	want := []string{"-m", "ggml-base.bin", "-f", "{wav}"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %q, want %q", args, want)
	}
}

func TestSplitCommandLineRejectsAnUnclosedQuote(t *testing.T) {
	if _, _, err := splitCommandLine(`"C:\whisper-cli.exe -f {wav}`); err == nil {
		t.Fatal("an unclosed quote was accepted")
	}
}

// The form opens with what is saved, so a reader editing one flag does not have
// to retype the path. That round trip has to survive the quoting.
func TestACommandWithASpaceSurvivesTheForm(t *testing.T) {
	saved := joinCommandLine(`C:\Program Files\whisper\whisper-cli.exe`, []string{"-f", "{wav}"})
	path, args, err := splitCommandLine(saved)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if path != `C:\Program Files\whisper\whisper-cli.exe` || !reflect.DeepEqual(args, []string{"-f", "{wav}"}) {
		t.Fatalf("round trip changed the command: %q %q", path, args)
	}
}

// The guess at which AI provider can hear is the part that used to fail after
// the reader had already spoken. A chat-only address must not be guessed at.
func TestSpeaksTranscriptionsKnowsWhichServicesCanHear(t *testing.T) {
	yes := []string{
		"https://api.openai.com/v1",
		"https://api.groq.com/openai/v1",
		"https://api.siliconflow.cn/v1",
		"http://127.0.0.1:8080/v1",
		"http://localhost:8000",
	}
	for _, address := range yes {
		if !speaksTranscriptions(address) {
			t.Errorf("%s was not recognised as a transcriber", address)
		}
	}
	no := []string{
		"https://api.deepseek.com/v1",
		"https://api.moonshot.cn/v1",
		"https://dashscope.aliyuncs.com/compatible-mode/v1",
	}
	for _, address := range no {
		if speaksTranscriptions(address) {
			t.Errorf("%s was taken for a transcriber", address)
		}
	}
}

// Filling the form in is what makes the next press of the microphone record
// instead of asking again.
func TestTheSetupFormSavesACommandTheNextPressUses(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.openWikiVoiceSetup()
	state.form.set(0, "whisper-cli.exe -m ggml-base.bin -f {wav}")
	if message := state.runWikiVoiceSetup(&state.form); message != "" {
		t.Fatalf("the form refused a command: %q", message)
	}
	if state.wiki.asrCommand != "whisper-cli.exe" {
		t.Fatalf("program = %q", state.wiki.asrCommand)
	}
	if want := []string{"-m", "ggml-base.bin", "-f", "{wav}"}; !reflect.DeepEqual(state.wiki.asrArgs, want) {
		t.Fatalf("args = %q, want %q", state.wiki.asrArgs, want)
	}
	transcriber, reason := state.wikiTranscriber()
	if reason != "" {
		t.Fatalf("the recogniser still complains: %q", reason)
	}
	if _, ok := transcriber.(*speech.Command); !ok {
		t.Fatalf("the recogniser is %T, want a command", transcriber)
	}
	// The window is told, so it stops offering to set up what is set up.
	if state.wiki.voice.needSetup {
		t.Fatal("the setup button is still offered after saving")
	}
}

func TestTheSetupFormSavesAnAddressAndItsKey(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.openWikiVoiceSetup()
	state.form.set(1, "https://api.openai.com/v1")
	state.form.set(2, "sk-test")
	state.form.set(3, "whisper-1")
	if message := state.runWikiVoiceSetup(&state.form); message != "" {
		t.Fatalf("the form refused the address: %q", message)
	}
	if state.wiki.asrBaseURL != "https://api.openai.com/v1" {
		t.Fatalf("address = %q", state.wiki.asrBaseURL)
	}
	transcriber, reason := state.wikiTranscriber()
	if reason != "" {
		t.Fatalf("the recogniser still complains: %q", reason)
	}
	http, ok := transcriber.(*speech.HTTP)
	if !ok {
		t.Fatalf("the recogniser is %T, want HTTP", transcriber)
	}
	if http.APIKey != "sk-test" {
		t.Fatalf("the key was not handed to the service: %q", http.APIKey)
	}
	if http.Model != "whisper-1" {
		t.Fatalf("model = %q", http.Model)
	}
}

// An empty form would close over a microphone that still cannot be used, so it
// stays open and says which half is missing.
func TestTheSetupFormNeedsACommandOrAnAddress(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.openWikiVoiceSetup()
	if message := state.runWikiVoiceSetup(&state.form); message == "" {
		t.Fatal("an empty form was accepted")
	}
	if state.modal != modalForm {
		t.Fatalf("the form closed on its own: modal %d", state.modal)
	}
}

// With no recogniser the page offers to set one up, and pressing that opens the
// form rather than starting a recording that could not be read.
func TestAMissingRecogniserOffersTheSetupButton(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.wiki.voice.err = state.wikiText(
		"No recogniser yet.", "还没有识别服务。")
	state.wiki.voice.needSetup = true
	canvas, _ := paintedTexts(state)
	if _, ok := canvasHit(canvas.Hits(), hitWikiVoiceSetup); !ok {
		t.Fatal("the missing recogniser did not offer a way to set one up")
	}
	state.Click(hitWikiVoiceSetup)
	if state.modal != modalForm {
		t.Fatalf("the setup button opened modal %d, want the form", state.modal)
	}
}

// "Nothing is configured" and "the key will not open" are different answers:
// only the first one is the setup form's business.
func TestCouldTranscribeReadsSettingsNotTheVault(t *testing.T) {
	state := newWikiState(t)
	if state.wikiCouldTranscribe() {
		t.Fatal("a machine with nothing written down claims a recogniser")
	}
	state.wiki.asrBaseURL = "https://api.openai.com/v1"
	if !state.wikiCouldTranscribe() {
		t.Fatal("a service address was not taken as a configured recogniser")
	}
	state.wiki.asrBaseURL, state.wiki.asrCommand = "", "whisper-cli"
	if !state.wikiCouldTranscribe() {
		t.Fatal("a command was not taken as a configured recogniser")
	}
}

func TestTheSetupButtonIsHiddenWhenTheRecogniserWorks(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	canvas, _ := paintedTexts(state)
	if _, ok := canvasHit(canvas.Hits(), hitWikiVoiceSetup); ok {
		t.Fatal("a working page still offers to set up a recogniser")
	}
}

// installWhisper puts a whisper.cpp install where the search looks for one and
// turns the search back on, which the fixture turns off for every other test.
func installWhisper(t *testing.T) string {
	t.Helper()
	name := "whisper-cli"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	local := t.TempDir()
	program := filepath.Join(local, "Motty", "asr", "Release", name)
	model := filepath.Join(local, "Motty", "asr", "models", "ggml-base.bin")
	for _, path := range []string{program, model} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("make %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("MOTTY_WHISPER_MODEL", "")
	if err := os.Unsetenv("MOTTY_WHISPER"); err != nil {
		t.Fatalf("unset: %v", err)
	}
	return program
}

// A reader who has whisper.cpp installed has already chosen a recogniser. The
// microphone should use it, not ask where it is, and the page should stop
// offering to set one up.
func TestALocalWhisperNeedsNoSetupAtAll(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	program := installWhisper(t)

	transcriber, reason := state.wikiTranscriber()
	if reason != "" {
		t.Fatalf("a machine with whisper.cpp still complains: %q", reason)
	}
	command, ok := transcriber.(*speech.Command)
	if !ok {
		t.Fatalf("the recogniser is %T, want a command", transcriber)
	}
	if command.Path != program {
		t.Fatalf("path = %q, want %q", command.Path, program)
	}
	if !state.wikiCouldTranscribe() {
		t.Fatal("an installed recogniser was not counted as configured")
	}
	canvas, _ := paintedTexts(state)
	if _, ok := canvasHit(canvas.Hits(), hitWikiVoiceSetup); ok {
		t.Fatal("a machine with a recogniser still offers to set one up")
	}
}

// Opening the form anyway shows the found command, so a reader can keep it,
// change one flag, or replace it with a service.
func TestTheSetupFormShowsTheFoundCommand(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	program := installWhisper(t)
	state.openWikiVoiceSetup()
	if line := state.form.value(0); !strings.Contains(line, program) {
		t.Fatalf("the form did not show the found command: %q", line)
	}
	if !strings.Contains(state.form.value(0), "ggml-base.bin") {
		t.Fatalf("the form lost the model: %q", state.form.value(0))
	}
}

// A command the reader typed is a decision, so it outranks the one that was
// found on disk.
func TestATypedCommandOutranksTheFoundOne(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	installWhisper(t)
	state.wiki.asrCommand = "my-own-cli"
	state.wiki.asrArgs = []string{"-f", "{wav}"}

	transcriber, reason := state.wikiTranscriber()
	if reason != "" {
		t.Fatalf("the typed command was ignored: %q", reason)
	}
	command, ok := transcriber.(*speech.Command)
	if !ok {
		t.Fatalf("the recogniser is %T, want a command", transcriber)
	}
	if command.Path != "my-own-cli" {
		t.Fatalf("path = %q, want the typed command", command.Path)
	}
	state.openWikiVoiceSetup()
	if line := state.form.value(0); !strings.HasPrefix(line, "my-own-cli") {
		t.Fatalf("the form replaced the typed command: %q", line)
	}
}

// The look for a local whisper.cpp is paid once per window. It runs
// exec.LookPath and stats a dozen directories and up to sixteen model files,
// which on a network home directory is tens of milliseconds; the microphone
// asked on every press and the setup form again on every open.
func TestTheLocalWhisperIsLookedForOnce(t *testing.T) {
	state := newWikiState(t)
	program := installWhisper(t)
	found, ok := state.localWhisper()
	if !ok || found.Path != program {
		t.Fatalf("localWhisper = %+v (found %v), want %s", found, ok, program)
	}
	// Take the install away. A second press must not search again: the answer
	// belongs to this window, and pressing the microphone is not a refresh.
	if err := os.RemoveAll(filepath.Dir(filepath.Dir(program))); err != nil {
		t.Fatalf("remove the install: %v", err)
	}
	if _, ok := speech.LocalWhisper(); ok {
		t.Fatal("the install was not actually removed, so the cache proves nothing")
	}
	if again, ok := state.localWhisper(); !ok || again.Path != program {
		t.Fatalf("the second look = %+v (found %v), want the cached answer", again, ok)
	}
}
