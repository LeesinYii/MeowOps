package speech

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// A person who has whisper.cpp installed has already chosen a recogniser. It
// runs on the machine, costs nothing per query and the recording never leaves
// the disk, so it is worth looking for instead of asking for its path in a form.
// What is looked for is narrow on purpose: a program named like the CLI, with a
// model file beside it. A directory full of guesses would find something that
// prints its usage and call it a recogniser.

// whisperPrograms are the names the CLI is installed under, current name first.
func whisperPrograms() []string {
	if runtime.GOOS == "windows" {
		return []string{"whisper-cli.exe", "whisper.exe"}
	}
	return []string{"whisper-cli", "whisper"}
}

// whisperLegacyPrograms are names only looked for inside a whisper directory.
// "main" was the CLI's old name, and it is far too common a word to hand the
// task of finding a program on PATH to.
func whisperLegacyPrograms() []string {
	if runtime.GOOS == "windows" {
		return []string{"main.exe"}
	}
	return []string{"main"}
}

// whisperModels is the order a model is chosen in. Not the smallest: a spoken
// query is a few seconds long and the small model answers in about a second,
// while tiny mis-hears the very names people search for.
var whisperModels = []string{
	"ggml-small.bin",
	"ggml-base.bin",
	"ggml-tiny.bin",
	"ggml-medium.bin",
}

// LocalWhisper finds a whisper.cpp install this machine already has.
//
// MOTTY_WHISPER names the program outright, and setting it at all stops the
// search: a machine that says where the recogniser is does not want a second
// one found, and a test can turn the search off without depending on what the
// machine running it happens to have installed.
func LocalWhisper() (*Command, bool) {
	if path, set := os.LookupEnv("MOTTY_WHISPER"); set {
		path = strings.TrimSpace(path)
		if path == "" {
			return nil, false
		}
		return whisperCommand(path)
	}
	for _, path := range whisperCandidates() {
		if command, ok := whisperCommand(path); ok {
			return command, true
		}
	}
	return nil, false
}

// whisperCommand turns a program path into a recogniser, or says it is not one.
// The model is part of the answer: the CLI without one only prints its usage,
// which is an error the reader would see after speaking a sentence.
func whisperCommand(path string) (*Command, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil, false
	}
	model := strings.TrimSpace(os.Getenv("MOTTY_WHISPER_MODEL"))
	if model == "" {
		model = findWhisperModel(filepath.Dir(path))
	}
	if model == "" {
		return nil, false
	}
	// -nt keeps timestamps out of the answer and -np keeps the timing report
	// out of it; what is left is exactly the words, which is what a search box
	// wants. A command typed by hand may leave both on, so the text is stripped
	// again on the way back. -t because whisper's own default is four threads
	// whatever the machine has: on a sixteen-core laptop eight threads turned a
	// three-second query from 4.5 s into 3.4 s, and the run borrows the cores for
	// only as long as the query.
	return &Command{
		Path: path,
		Args: []string{
			"-m", model,
			"-f", "{wav}",
			"-l", "{lang}",
			"-t", strconv.Itoa(whisperThreads()),
			"-nt", "-np",
		},
	}, true
}

// whisperThreads is how many cores one query may use. Capped, because past a
// dozen threads whisper slows down again and there is no point in making a
// laptop fan spin for a word.
func whisperThreads() int {
	threads := runtime.NumCPU()
	if threads > 12 {
		threads = 12
	}
	if threads < 1 {
		threads = 1
	}
	return threads
}

// findWhisperModel looks for a model the CLI would accept, beside the program
// and one directory up, which covers a release zip and a source build.
func findWhisperModel(dir string) string {
	roots := []string{
		filepath.Join(dir, "models"),
		filepath.Join(filepath.Dir(dir), "models"),
		dir,
		filepath.Dir(dir),
	}
	for _, name := range whisperModels {
		for _, root := range roots {
			candidate := filepath.Join(root, name)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate
			}
		}
	}
	return ""
}

// whisperCandidates is every place the CLI is looked for, in the order of how
// likely it is to be the one in use: a name on PATH was installed to be used,
// and the directories cover an unpacked release and the usual source build.
func whisperCandidates() []string {
	var found []string
	seen := map[string]bool{}
	add := func(path string) {
		if path == "" || seen[path] {
			return
		}
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			return
		}
		seen[path] = true
		found = append(found, path)
	}
	for _, name := range whisperPrograms() {
		if path, err := exec.LookPath(name); err == nil {
			add(path)
		}
	}
	for _, dir := range whisperDirectories() {
		for _, name := range whisperPrograms() {
			add(filepath.Join(dir, name))
		}
		for _, name := range whisperLegacyPrograms() {
			add(filepath.Join(dir, name))
		}
	}
	return found
}

// whisperDirectories are the places an unpacked release or a source build ends
// up. The first entry is where this program's own tools are put, so installing
// the recogniser next to the workbench needs no configuration at all.
func whisperDirectories() []string {
	var dirs []string
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		dirs = append(dirs,
			filepath.Join(local, "Motty", "asr", "Release"),
			filepath.Join(local, "Motty", "asr"),
			filepath.Join(local, "Programs", "whisper.cpp", "Release"),
			filepath.Join(local, "Programs", "whisper.cpp"),
		)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs,
			filepath.Join(home, "whisper.cpp", "build", "bin"),
			filepath.Join(home, "whisper.cpp"),
		)
	}
	return dirs
}
