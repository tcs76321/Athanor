package main

import (
	"context"
	"fmt"
	"time"

	"github.com/tcs76321/athanor/internal/chat"
	"github.com/tcs76321/athanor/internal/composition"
	"github.com/tcs76321/athanor/internal/llm"
)

// chatGenerator is the production model seam for the engine-routed chat. It
// is deliberately indistinguishable from any other text generator: the
// request has no tools, no action schema, and no function-calling field. The
// engine has already chosen the intent and supplied the sources.
type chatGenerator struct {
	client   *llm.Client
	selector *composition.Selector
	fallback llm.Persona
	budget   interactiveBudget
}

func (g *chatGenerator) Generate(ctx context.Context, system, user string) (chat.Generation, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	model := g.fallback.Model
	family := g.fallback.Family
	contextTarget := g.fallback.ContextTarget
	if g.selector != nil && g.selector.Pool != nil {
		if c, ok := g.selector.Pool.AutoAssistChoice(); ok {
			model = c.Model
			family = c.Family
			contextTarget = c.ContextTarget
		}
	}
	if model == "" {
		return chat.Generation{}, fmt.Errorf("no chat model is available")
	}
	if contextTarget < 8192 {
		contextTarget = 8192
	}
	started := time.Now()
	resp, err := g.client.Chat(ctx, llm.Request{
		Model: model,
		Messages: []llm.Message{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Temperature:   0.25,
		ContextTarget: contextTarget,
		MaxTokens:     1600,
		Think:         llm.Off(),
	})
	if err != nil {
		return chat.Generation{}, fmt.Errorf("chat model (%s, %s): %w", model, family, err)
	}
	g.budget.record(ctx, "chat", "", model, resp, started)
	return chat.Generation{
		Content:          resp.Content,
		Model:            model,
		PromptTokens:     resp.PromptTokens,
		CompletionTokens: resp.CompletionTokens,
	}, nil
}
