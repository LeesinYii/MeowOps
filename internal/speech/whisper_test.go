package speech

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"testing"
)

// whisperProgramName is the file name the CLI has on this platform: the search
// looks for the same names the install would create.
func whisperProgramName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func writeAudioTool(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("make %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte("not really a program"), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// withoutTheOverride lets a test exercise the search itself, with nothing
// naming the program.
func withoutTheOverride(t *testing.T) {
	t.Helper()
	previous, had := os.LookupEnv("MOTTY_WHISPER")
	if err := os.Unsetenv("MOTTY_WHISPER"); err != nil {
		t.Fatalf("unset: %v", err)
	}
	t.Setenv("MOTTY_WHISPER_MODEL", "")
	t.Cleanup(func() {
		if had {
			_ = os.Setenv("MOTTY_WHISPER", previous)
		}
	})
}

// The command a found install produces has to be one the CLI would accept: the
// model by path, the recording by placeholder, no timestamps, no timing report.
func TestTheFoundProgramBecomesACommandThatRunsIt(t *testing.T) {
	dir := t.TempDir()
	program := writeAudioTool(t, filepath.Join(dir, whisperProgramName("whisper-cli")))
	model := writeAudioTool(t, filepath.Join(dir, "models", "ggml-base.bin"))
	t.Setenv("MOTTY_WHISPER", program)
	t.Setenv("MOTTY_WHISPER_MODEL", "")

	command, ok := LocalWhisper()
	if !ok {
		t.Fatal("the program it was pointed at was not taken as a recogniser")
	}
	if command.Path != program {
		t.Fatalf("path = %q, want %q", command.Path, program)
	}
	want := []string{
		"-m", model,
		"-f", "{wav}",
		"-l", "{lang}",
		"-t", strconv.Itoa(whisperThreads()),
		"-nt", "-np",
	}
	if !reflect.DeepEqual(command.Args, want) {
		t.Fatalf("args = %q, want %q", command.Args, want)
	}
}

// A model is what makes the difference between words and a usage message, so a
// program with none beside it is not handed to the search box.
func TestAProgramWithoutAModelIsNotARecogniser(t *testing.T) {
	dir := t.TempDir()
	program := writeAudioTool(t, filepath.Join(dir, whisperProgramName("whisper-cli")))
	t.Setenv("MOTTY_WHISPER", program)
	t.Setenv("MOTTY_WHISPER_MODEL", "")

	if _, ok := LocalWhisper(); ok {
		t.Fatal("a program with no model was taken as a recogniser")
	}
}

// Names people search for are the ones tiny mis-hears, so a machine holding two
// models gets the better one.
func TestTheBetterModelIsChosenWhenTwoAreInstalled(t *testing.T) {
	dir := t.TempDir()
	program := writeAudioTool(t, filepath.Join(dir, whisperProgramName("whisper-cli")))
	writeAudioTool(t, filepath.Join(dir, "models", "ggml-tiny.bin"))
	small := writeAudioTool(t, filepath.Join(dir, "models", "ggml-small.bin"))
	t.Setenv("MOTTY_WHISPER", program)
	t.Setenv("MOTTY_WHISPER_MODEL", "")

	command, ok := LocalWhisper()
	if !ok {
		t.Fatal("the install was not found")
	}
	if command.Args[1] != small {
		t.Fatalf("model = %q, want %q", command.Args[1], small)
	}
}

// The switch is what makes the search reproducible: set, even empty, it is the
// whole answer.
func TestAnEmptySwitchTurnsTheSearchOff(t *testing.T) {
	local := t.TempDir()
	writeAudioTool(t, filepath.Join(local, "Motty", "asr", "Release", whisperProgramName("whisper-cli")))
	writeAudioTool(t, filepath.Join(local, "Motty", "asr", "models", "ggml-base.bin"))
	t.Setenv("LOCALAPPDATA", local)

	t.Setenv("MOTTY_WHISPER", "")
	if _, ok := LocalWhisper(); ok {
		t.Fatal("the search ran while it was switched off")
	}

	// And with the switch gone, the same directory is found.
	withoutTheOverride(t)
	if _, ok := LocalWhisper(); !ok {
		t.Fatal("an install beside the workbench was not found")
	}
}

// Installing the recogniser where this program keeps its tools is the whole
// setup a reader has to do.
func TestAnInstallBesideTheWorkbenchIsFound(t *testing.T) {
	local := t.TempDir()
	program := writeAudioTool(t, filepath.Join(local, "Motty", "asr", "Release", whisperProgramName("whisper-cli")))
	model := writeAudioTool(t, filepath.Join(local, "Motty", "asr", "models", "ggml-base.bin"))
	t.Setenv("LOCALAPPDATA", local)
	withoutTheOverride(t)

	command, ok := LocalWhisper()
	if !ok {
		t.Fatal("an install beside the workbench was not found")
	}
	if command.Path != program {
		t.Fatalf("path = %q, want %q", command.Path, program)
	}
	if command.Args[1] != model {
		t.Fatalf("model = %q, want %q", command.Args[1], model)
	}
}

// "main" is the CLI's old name and also the name of every other program's main
// function, so it is only looked for inside a whisper directory.
func TestMainOnPathIsNotMistakenForTheRecogniser(t *testing.T) {
	bin := t.TempDir()
	writeAudioTool(t, filepath.Join(bin, whisperProgramName("main")))
	t.Setenv("PATH", bin)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	withoutTheOverride(t)

	if command, ok := LocalWhisper(); ok {
		t.Fatalf("a program called main on PATH was taken as the recogniser: %q", command.Path)
	}
}

// The names on PATH are looked for, because that is what "installed" means for a
// command line tool.
func TestAProgramOnPathIsFound(t *testing.T) {
	bin := t.TempDir()
	program := writeAudioTool(t, filepath.Join(bin, whisperProgramName("whisper-cli")))
	writeAudioTool(t, filepath.Join(bin, "models", "ggml-base.bin"))
	t.Setenv("PATH", bin)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	withoutTheOverride(t)

	command, ok := LocalWhisper()
	if !ok {
		t.Fatal("a program on PATH was not found")
	}
	if command.Path != program {
		t.Fatalf("path = %q, want %q", command.Path, program)
	}
}
