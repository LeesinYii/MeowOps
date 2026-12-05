package workbench

import (
	"errors"
	"strings"
)

// A recording is not a query until something has turned it into words. This
// machine can do that in one of two ways: run a command it has installed, or
// send the clip to a service that speaks the OpenAI transcription call. Both
// are asked for in one small form, because a reader who cannot search by voice
// does not care which half was missing.

// wikiASRSecretName is where the typed-in service's key lives. It shares the
// aikey: prefix, so the sync engine carries it to another machine the way it
// carries the providers' keys.
func wikiASRSecretName() string { return "aikey:wiki-asr" }

// errUnclosedQuote is what a command line with a quote that never closes fails
// with. It is the one mistake in this form a reader can make without noticing.
var errUnclosedQuote = errors.New("workbench: unclosed quote in command")

// openWikiVoiceSetup asks for the recogniser. The command field comes first
// because a machine with whisper.cpp on it needs nothing else: no key is asked
// for, and no recording leaves the disk.
func (state *State) openWikiVoiceSetup() {
	view := &state.wiki
	form := state.openForm(formDialog{
		title: state.wikiText("Voice search", "语音搜索"),
		description: state.wikiText(
			"A recording has to be turned into words before it can be searched. "+
				"Say what to run on this machine, or where to send the clip.",
			"录音要先变成文字才能搜。填一条在本机跑的命令，或者填一个服务的地址。"),
		submit: state.wikiText("Save", "保存"),
		run:    (*State).runWikiVoiceSetup,
	},
		formField{
			label:       state.wikiText("Run on this machine", "在这台机器上跑"),
			placeholder: `whisper-cli.exe -m ggml-small.bin -f {wav} -l {lang}`,
		},
		formField{
			label:       state.wikiText("Or send the clip to", "或者把录音发给"),
			placeholder: "https://api.openai.com/v1",
		},
		formField{
			label:       state.wikiText("Key", "密钥"),
			placeholder: "sk-…",
			secure:      true,
		},
		formField{
			label:       state.wikiText("Model", "模型"),
			placeholder: "whisper-1",
		},
	)
	// The form opens with what is saved; when nothing is saved but a whisper.cpp
	// install was found, it opens with that instead. Showing the found command
	// is what lets a reader keep it, edit one flag, or replace it.
	line := joinCommandLine(view.asrCommand, view.asrArgs)
	if line == "" {
		// The same cached probe the microphone uses: opening the form must not
		// search the disk for a command the microphone has already looked for.
		if local, ok := state.localWhisper(); ok {
			line = joinCommandLine(local.Path, local.Args)
		}
	}
	form.set(0, line)
	form.set(1, view.asrBaseURL)
	form.set(3, view.asrModel)
}

// runWikiVoiceSetup saves the form. One of the two ways has to be filled in: an
// empty form would close over a microphone that still cannot be used.
func (state *State) runWikiVoiceSetup(form *formDialog) string {
	view := &state.wiki
	path, args, err := splitCommandLine(form.value(0))
	if err != nil {
		return state.wikiText("The command has a quote that never closes.",
			"命令里的引号没有闭合。")
	}
	address := strings.TrimSpace(form.value(1))
	key := strings.TrimSpace(form.value(2))
	model := strings.TrimSpace(form.value(3))
	switch {
	case path == "" && address == "":
		return state.wikiText(
			"Fill in one of the two: a command to run here, or the address of a service.",
			"两样填一样：要在这台机器上跑的命令，或者一个服务的地址。")
	case address != "" && !strings.HasPrefix(strings.ToLower(address), "http"):
		return state.wikiText("The address starts with http.", "服务地址要以 http 开头。")
	}
	if key != "" {
		if state.secrets.vault == nil {
			return state.wikiText(
				"The vault is locked, so the key was not saved. Unlock it and try again.",
				"密钥库没有解锁，密钥没保存。解锁后再试一次。")
		}
		if err := state.secrets.vault.Set(wikiASRSecretName(), key); err != nil {
			return state.wikiText("The key could not be saved.", "密钥没能保存。")
		}
	}
	view.asrCommand, view.asrArgs = path, args
	view.asrBaseURL, view.asrModel = address, model
	view.voice.err, view.voice.errTone = "", wikiToneQuiet
	view.voice.needSetup, view.voice.heard = false, ""
	state.save()
	state.wakeWiki()
	return ""
}

// splitCommandLine cuts a command into the program and its arguments the way a
// shell would, quotes included: a Windows path has spaces in it, and a program
// name is not a program plus half a path.
func splitCommandLine(line string) (string, []string, error) {
	var (
		fields  []string
		current strings.Builder
		quote   rune
		started bool
	)
	flush := func() {
		if started {
			fields = append(fields, current.String())
			current.Reset()
			started = false
		}
	}
	for _, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			current.WriteRune(r)
		case r == '"' || r == '\'':
			quote, started = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			flush()
		default:
			current.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return "", nil, errUnclosedQuote
	}
	flush()
	if len(fields) == 0 {
		return "", nil, nil
	}
	return fields[0], fields[1:], nil
}

// joinCommandLine is the other direction, for filling the form with what is
// saved. Anything with a space in it goes back inside quotes so the round trip
// through splitCommandLine returns the same command: a program path with a
// space in it is common on Windows, and a model path can have one too.
func joinCommandLine(path string, args []string) string {
	if path == "" {
		return ""
	}
	quote := func(field string) string {
		if strings.ContainsAny(field, " \t") {
			return `"` + field + `"`
		}
		return field
	}
	quoted := make([]string, 0, len(args)+1)
	quoted = append(quoted, quote(path))
	for _, arg := range args {
		quoted = append(quoted, quote(arg))
	}
	return strings.Join(quoted, " ")
}
