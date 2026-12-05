package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Transcriber turns a recording into text.
type Transcriber interface {
	Transcribe(ctx context.Context, clip Clip, language string) (string, error)
}

var (
	// ErrNoTranscriber says no recogniser is set up. Recording still works; the
	// caller should offer to configure one rather than report a failure.
	ErrNoTranscriber = errors.New("speech: no recogniser is set up")
	// ErrSilent says the recogniser answered but heard nothing. It is a normal
	// outcome of a quiet room, not a fault.
	ErrSilent = errors.New("speech: nothing was recognised")
)

// HTTP is a recogniser that speaks the OpenAI audio transcription API. The same
// request shape is served by OpenAI, by most local servers (whisper.cpp's server
// mode, faster-whisper, vLLM's audio route) and by the hosted Chinese providers
// that offer Whisper, so one implementation covers the realistic machines.
type HTTP struct {
	// BaseURL is the API root, with or without a trailing /v1.
	BaseURL string
	APIKey  string
	// Model is the recogniser's model name. Empty asks for whisper-1.
	Model string
	// Timeout bounds one request. A short query should never hang the window.
	Timeout time.Duration
	Client  *http.Client
}

// endpoint joins the base URL and the transcription route, accepting the base
// with or without /v1 because both forms are common in provider settings.
func (h *HTTP) endpoint() string {
	base := strings.TrimRight(strings.TrimSpace(h.BaseURL), "/")
	if strings.HasSuffix(base, "/audio/transcriptions") {
		return base
	}
	return base + "/audio/transcriptions"
}

// Transcribe sends the clip and returns the recognised text.
func (h *HTTP) Transcribe(ctx context.Context, clip Clip, language string) (string, error) {
	base := strings.TrimSpace(h.BaseURL)
	if base == "" {
		return "", ErrNoTranscriber
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "query.wav")
	if err != nil {
		return "", err
	}
	if _, err := part.Write(clip.WAV); err != nil {
		return "", err
	}
	model := strings.TrimSpace(h.Model)
	if model == "" {
		model = "whisper-1"
	}
	_ = form.WriteField("model", model)
	_ = form.WriteField("response_format", "json")
	if strings.TrimSpace(language) != "" {
		_ = form.WriteField("language", language)
	}
	if err := form.Close(); err != nil {
		return "", err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, h.endpoint(), &body)
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	if key := strings.TrimSpace(h.APIKey); key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}

	client := h.Client
	if client == nil {
		client = &http.Client{}
	}
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("speech: the recogniser did not answer in %s", timeout)
		}
		return "", fmt.Errorf("speech: %w", err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "", describeStatus(response.StatusCode, payload)
	}

	var answer struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(payload, &answer); err != nil {
		// A few servers answer with the text alone rather than a JSON object.
		text := strings.TrimSpace(string(payload))
		if text != "" && !strings.HasPrefix(text, "{") {
			return text, nil
		}
		return "", fmt.Errorf("speech: the recogniser's answer could not be read: %w", err)
	}
	text := strings.TrimSpace(answer.Text)
	if text == "" {
		return "", ErrSilent
	}
	return text, nil
}

// describeStatus turns an HTTP failure into the sentence a person can act on.
func describeStatus(code int, payload []byte) error {
	detail := strings.TrimSpace(string(payload))
	if len(detail) > 240 {
		detail = detail[:240]
	}
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("speech: the recogniser rejected the key (%d)", code)
	case http.StatusNotFound:
		return fmt.Errorf("speech: this provider has no transcription route (404)")
	case http.StatusTooManyRequests:
		return fmt.Errorf("speech: the recogniser is rate limited (429)")
	}
	if detail == "" {
		return fmt.Errorf("speech: the recogniser answered %d", code)
	}
	return fmt.Errorf("speech: the recogniser answered %d: %s", code, detail)
}

// Command is a recogniser built on an external program, for a machine that
// already has one installed — whisper.cpp's CLI being the common case.
//
// The program receives the recording as a file. Args may contain {wav}, which is
// replaced by that path; without the placeholder the path is appended, which is
// what the whisper.cpp CLI expects.
type Command struct {
	Path    string
	Args    []string
	Timeout time.Duration
	// Language is passed to the command as {lang}, and defaults to zh.
	Language string
	// Dir is the working directory. Empty runs in the process's own.
	Dir string
}

// Transcribe writes the clip to a temporary file and runs the program.
func (c *Command) Transcribe(ctx context.Context, clip Clip, language string) (string, error) {
	path := strings.TrimSpace(c.Path)
	if path == "" {
		return "", ErrNoTranscriber
	}
	temp, err := os.CreateTemp("", "motty-query-*.wav")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(clip.WAV); err != nil {
		temp.Close()
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}

	if strings.TrimSpace(language) == "" {
		language = c.Language
	}
	if strings.TrimSpace(language) == "" {
		language = "zh"
	}
	args := make([]string, 0, len(c.Args)+1)
	placed := false
	for _, arg := range c.Args {
		if strings.Contains(arg, "{wav}") {
			placed = true
			arg = strings.ReplaceAll(arg, "{wav}", temp.Name())
		}
		arg = strings.ReplaceAll(arg, "{lang}", language)
		args = append(args, arg)
	}
	if !placed {
		args = append(args, temp.Name())
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(ctx, path, args...)
	command.Dir = c.Dir
	var out, stderr bytes.Buffer
	command.Stdout = &out
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return "", fmt.Errorf("speech: %s", message)
	}
	text := strings.TrimSpace(out.String())
	if text == "" {
		return "", ErrSilent
	}
	return text, nil
}

// StripTimestamps removes the "[00:00:00.000 --> 00:00:02.000]" prefixes that
// whisper's default output carries. Transcribing with timestamps off is cleaner,
// but a command configured by hand may leave them on, and a search box should
// never receive them.
func StripTimestamps(text string) string {
	lines := strings.Split(text, "\n")
	var kept []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.Contains(trimmed, "-->") {
			if index := strings.Index(trimmed, "]"); index >= 0 && index+1 < len(trimmed) {
				trimmed = strings.TrimSpace(trimmed[index+1:])
			}
			if trimmed == "" {
				continue
			}
		}
		kept = append(kept, trimmed)
	}
	return strings.Join(kept, " ")
}
