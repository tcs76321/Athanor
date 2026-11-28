package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/composition"
	"github.com/tcs76321/athanor/internal/llm"
)

// assistGenerator is the interactive prompt-editor model call. It prefers the
// measured pool (quality over speed for an explicit user action) and falls
// back to the tall persona when no pool is available.
type assistGenerator struct {
	client   *llm.Client
	selector *composition.Selector
	fallback llm.Persona
	budget   interactiveBudget
}

func (g *assistGenerator) Generate(ctx context.Context, system, user string) (string, error) {
	return g.GenerateModel(ctx, system, user, "")
}

// GenerateModel runs one refinement with an explicit model when the operator
// chose one; an empty model keeps the automatic pool/tall selection.
func (g *assistGenerator) GenerateModel(ctx context.Context, system, user, requested string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	model := strings.TrimSpace(requested)
	family := ""
	contextTarget := g.fallback.ContextTarget
	if model == "" {
		model = g.fallback.Model
		family = g.fallback.Family
		// The pool is authoritative when it has measurements. Before scores
		// exist, the shared resolver uses the smallest usable installed model.
		if g.selector != nil && g.selector.Pool != nil {
			if c, ok := g.selector.Pool.AutoAssistChoice(); ok {
				model = c.Model
				family = c.Family
				contextTarget = c.ContextTarget
			}
		}
	}
	if model == "" {
		return "", fmt.Errorf("no model is available for field refinement")
	}
	if contextTarget < 8192 {
		contextTarget = 8192
	}
	maxTokens := 1800
	if len(user) > 4000 {
		maxTokens = 4000
	}
	temperature := 0.2
	if strings.Contains(user, "OPERATOR ACTION") {
		// The forced pass exists because the model echoed the original. A
		// little more sampling freedom helps it produce a real revision while
		// JSON mode keeps the shape stable.
		temperature = 0.5
	}
	started := time.Now()
	resp, err := g.client.Chat(ctx, llm.Request{
		Model: model,
		Messages: []llm.Message{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Temperature:   temperature,
		ContextTarget: contextTarget,
		Format:        "json",
		MaxTokens:     maxTokens,
		Think:         llm.Off(),
	})
	if err != nil {
		return "", fmt.Errorf("refinement model (%s, %s): %w", model, family, err)
	}
	g.budget.record(ctx, "assist", "", model, resp, started)
	slog.Debug("assist: model response", "model", model, "family", family,
		"prompt_bytes", len(user), "response_bytes", len(resp.Content))
	return resp.Content, nil
}
