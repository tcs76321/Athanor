package main

import (
	"context"
	"time"

	"github.com/tcs76321/athanor/internal/budget"
	"github.com/tcs76321/athanor/internal/llm"
)

// interactiveBudget records operator-initiated model calls that are not jobs
// (assist, discovery, planning, architect) against the horizon window. It is a
// no-op when the ledger is disabled or unwired. The recording is best-effort:
// accounting must never fail the interactive request.
type interactiveBudget struct {
	ledger   *budget.Ledger
	settings budget.Settings
}

func (b interactiveBudget) record(ctx context.Context, kind, projectID, model string,
	resp llm.Response, started time.Time) {

	if b.ledger == nil || !b.settings.Enabled() {
		return
	}
	tokens := int64(resp.PromptTokens + resp.CompletionTokens)
	if tokens == 0 {
		return
	}
	window, err := budget.WindowFor(time.Now(), b.settings)
	if err != nil {
		return
	}
	// The request context may be canceled after a successful response; the
	// accounting write must still land.
	_ = b.ledger.SpendInteractive(context.WithoutCancel(ctx), window, b.settings,
		kind, projectID, model, tokens, time.Since(started))
}
