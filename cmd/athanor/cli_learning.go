package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"

	"github.com/tcs76321/athanor/internal/learning"
)

func runLessons(args []string) error {
	fs := flag.NewFlagSet("lessons", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	project := fs.String("project", "", "project id")
	limit := fs.Int("limit", 50, "maximum rows")
	asJSON := fs.Bool("json", false, "print raw JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	url := fmt.Sprintf("%s/lessons?limit=%d", *addr, *limit)
	if *project != "" {
		url += "&project=" + *project
	}
	var out struct {
		Lessons []learning.Lesson `json:"lessons"`
	}
	if err := apiCall(http.MethodGet, url, nil, &out); err != nil {
		return err
	}
	if *asJSON {
		raw, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	if len(out.Lessons) == 0 {
		fmt.Println("No lessons yet. Capture a few jobs, then run `athanor learn -project <id>`.")
		return nil
	}
	for _, l := range out.Lessons {
		fmt.Printf("[%s] %s (n=%d, confidence=%.2f)\n  %s\n",
			l.Status, l.Subject, l.Samples, l.Confidence, l.Statement)
	}
	return nil
}

func runLearn(args []string) error {
	fs := flag.NewFlagSet("learn", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	project := fs.String("project", "", "project id (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *project == "" {
		return fmt.Errorf("-project is required")
	}
	var out struct {
		Lessons []learning.Lesson `json:"lessons"`
	}
	if err := apiCall(http.MethodPost, *addr+"/learning/mine?project="+*project, nil, &out); err != nil {
		return err
	}
	if len(out.Lessons) == 0 {
		fmt.Println("No cohort has enough grounded samples yet (minimum 3).")
		return nil
	}
	for _, l := range out.Lessons {
		fmt.Printf("%s\n  %s\n", l.Subject, l.Statement)
	}
	return nil
}
