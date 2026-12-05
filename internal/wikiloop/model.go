// Package wikiloop grows a knowledge bundle: it reads the sources that have
// arrived, decides which concept pages the library is missing or wrong about,
// writes them, and files them as drafts for the review step.
//
// It is deliberately not an agent with tools. Every stage here answers one
// bounded question with one call, because a round that writes to a library has
// to be explainable afterwards: the report names what was read, what was asked,
// what came back and what it cost. Tool loops make that bookkeeping harder than
// the work they save.
//
// The interface to a model is one method. That is what lets the whole loop be
// tested against scripted answers, with no provider, no network and no spend.
package wikiloop

import (
	"context"
	"errors"
	"strings"

	"motty/internal/ai/llm"
)

// Prompt is one question put to a model.
type Prompt struct {
	System string
	User   string
	// MaxTokens bounds the answer. Zero leaves the provider's default.
	MaxTokens int
}

// Answer is what came back, with the size of the exchange.
type Answer struct {
	Text   string
	Input  int
	Output int
}

// Model answers one prompt. Everything in this package goes through it.
type Model interface {
	Complete(ctx context.Context, prompt Prompt) (Answer, error)
}

// ProviderModel is a Model backed by one of the window's providers.
type ProviderModel struct {
	Provider llm.Provider
	// Name is the model to ask for; empty lets the provider choose.
	Name string
	// Effort is passed to providers that think before answering.
	Effort string
}

// Complete sends the prompt and collects the streamed answer. A tool call in the
// stream is ignored: these prompts ask for text and nothing else, so a call is
// the model going off script rather than an instruction to follow.
func (model ProviderModel) Complete(ctx context.Context, prompt Prompt) (Answer, error) {
	if model.Provider == nil {
		return Answer{}, errors.New("wikiloop: no provider")
	}
	stream, err := model.Provider.Stream(ctx, llm.Request{
		Model:           model.Name,
		System:          prompt.System,
		Messages:        []llm.Message{{Role: llm.RoleUser, Text: prompt.User}},
		MaxTokens:       prompt.MaxTokens,
		ReasoningEffort: model.Effort,
	})
	if err != nil {
		return Answer{}, err
	}
	var text strings.Builder
	for {
		select {
		case <-ctx.Done():
			return Answer{}, ctx.Err()
		case event, ok := <-stream:
			if !ok {
				return Answer{}, errors.New("wikiloop: the answer ended without a verdict")
			}
			switch event.Kind {
			case llm.EventText:
				text.WriteString(event.Text)
			case llm.EventDone:
				return Answer{
					Text:   text.String(),
					Input:  event.Usage.InputTokens,
					Output: event.Usage.OutputTokens,
				}, nil
			case llm.EventError:
				if event.Err == nil {
					return Answer{}, errors.New("wikiloop: the model reported an error")
				}
				return Answer{}, event.Err
			}
		}
	}
}
