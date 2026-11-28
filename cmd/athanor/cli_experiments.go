package main

import (
	"flag"
	"fmt"
	"time"

	"github.com/tcs76321/athanor/internal/experiment"
)

// runExperiments prints the ADR-0150 arm ledger and per-arm summary.
func runExperiments(args []string) error {
	fs := flag.NewFlagSet("experiments", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	limit := fs.Int("limit", 50, "recent runs to print")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var body struct {
		Runs []experiment.Run        `json:"runs"`
		Arms []experiment.ArmSummary `json:"arms"`
	}
	if err := apiCall("GET", fmt.Sprintf("%s/experiments?limit=%d", *addr, *limit), nil, &body); err != nil {
		return err
	}
	if len(body.Arms) > 0 {
		fmt.Println("arms:")
		fmt.Printf("  %-12s %5s %8s %10s %10s %12s\n", "arm", "runs", "accepted", "tokens", "accept%", "score/1M")
		for _, a := range body.Arms {
			fmt.Printf("  %-12s %5d %8d %10d %9.1f%% %12.2f\n",
				a.Arm, a.Runs, a.Accepted, a.Tokens, a.AcceptRate*100, a.ScorePer1MTokens)
		}
	} else {
		fmt.Println("no experiment runs recorded yet")
	}
	if len(body.Runs) > 0 {
		fmt.Println("\nrecent runs:")
		fmt.Printf("  %-20s %-8s %-12s %8s %10s %s\n", "when", "kind", "arm", "tokens", "score", "result")
		for _, r := range body.Runs {
			when := r.CreatedAt
			if when.IsZero() {
				when = time.Now()
			}
			fmt.Printf("  %-20s %-8s %-12s %8d %10.2f %s\n",
				when.Format("2006-01-02 15:04"), r.Kind, r.Arm, r.Tokens, r.Score, r.Result)
		}
	}
	return nil
}
