package main

import (
	"flag"
	"fmt"
	"sort"

	"github.com/tcs76321/athanor/internal/telemetry"
)

// runMetrics prints the ADR-0149 cost and quality report for a window.
func runMetrics(args []string) error {
	fs := flag.NewFlagSet("metrics", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	hours := fs.Int("hours", 24, "window length in hours")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var report telemetry.Report
	if err := apiCall("GET", fmt.Sprintf("%s/metrics?hours=%d", *addr, *hours), nil, &report); err != nil {
		return err
	}

	fmt.Printf("Athanor metrics — last %dh\n\n", *hours)
	fmt.Printf("jobs:        %d terminal (%d completed, %d failed, %d cancelled)\n",
		report.Jobs, report.Completed, report.Failed, report.Cancelled)
	fmt.Printf("accepted:    %d new, %d previous\n", report.AcceptedNew, report.AcceptedPrevious)
	fmt.Printf("tokens:      %d (prompt %d, completion %d, reasoning %d)\n",
		report.Tokens, report.PromptTokens, report.CompletionTokens, report.ReasoningTokens)
	fmt.Printf("wall:        %d ms\n", report.WallMS)
	fmt.Printf("efficiency:  %.0f tokens/accepted, %.2f accepted per 1M tokens, %.2f quality per 1M tokens, avg score %.2f\n",
		report.TokensPerAccepted, report.AcceptedPer1MTokens, report.QualityPer1MTokens, report.AvgAcceptedScore)

	phases := sortedKeys(report.Phases)
	if len(phases) > 0 {
		fmt.Println("\nphases:")
		for _, name := range phases {
			p := report.Phases[name]
			fmt.Printf("  %-14s %4d calls  %8d tokens (%d prompt, %d completion, %d reasoning)\n",
				name, p.Calls, p.Tokens, p.PromptTokens, p.CompletionTokens, p.ReasoningTokens)
		}
	}
	models := sortedKeys(report.Models)
	if len(models) > 0 {
		fmt.Println("\nmodels:")
		for _, name := range models {
			m := report.Models[name]
			fmt.Printf("  %-24s %4d calls  %8d tokens\n", name, m.Calls, m.Tokens)
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
