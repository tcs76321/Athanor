package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/tcs76321/athanor/internal/contract"
	"gopkg.in/yaml.v3"
)

// runContracts lists task contracts.
func runContracts(args []string) error {
	fs := flag.NewFlagSet("contracts", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	project := fs.String("project", "", "filter by project id")
	limit := fs.Int("limit", 50, "maximum rows")
	asJSON := fs.Bool("json", false, "print raw JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	url := fmt.Sprintf("%s/contracts?limit=%d", *addr, *limit)
	if *project != "" {
		url += "&project=" + *project
	}
	var out struct {
		Contracts []contract.Contract `json:"contracts"`
	}
	if err := apiCall(http.MethodGet, url, nil, &out); err != nil {
		return err
	}
	if *asJSON {
		raw, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	if len(out.Contracts) == 0 {
		fmt.Println("No task contracts recorded.")
		return nil
	}
	for _, c := range out.Contracts {
		fmt.Printf("%s  v%d  %-8s  %s  pending=%d\n",
			shortID(c.ID), c.Version, c.Workspace.Mode, c.Goal, len(c.PendingScopes()))
	}
	return nil
}

// runContract operates on one Task Contract.
func runContract(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: athanor contract create|get|list|pending|approve|reject|events")
	}
	switch args[0] {
	case "create":
		return runContractCreate(args[1:])
	case "get":
		return runContractGet(args[1:])
	case "pending":
		return runContractPending(args[1:])
	case "approve":
		return runContractDecision(args[1:], true)
	case "reject":
		return runContractDecision(args[1:], false)
	case "events":
		return runContractEvents(args[1:])
	default:
		return fmt.Errorf("unknown contract subcommand %q", args[0])
	}
}

func runContractCreate(args []string) error {
	fs := flag.NewFlagSet("contract create", flag.ContinueOnError)
	file := fs.String("file", "", "YAML or JSON contract file (required)")
	addr := fs.String("addr", defaultAddr, "daemon address")
	asJSON := fs.Bool("json", false, "print raw JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*file) == "" {
		return fmt.Errorf("-file is required")
	}
	raw, err := os.ReadFile(*file)
	if err != nil {
		return fmt.Errorf("reading contract: %w", err)
	}
	c, err := decodeContractYAML(raw)
	if err != nil {
		return err
	}
	var created contract.Contract
	if err := apiCall(http.MethodPost, *addr+"/contracts", c, &created); err != nil {
		return err
	}
	if *asJSON {
		out, _ := json.MarshalIndent(created, "", "  ")
		fmt.Println(string(out))
		return nil
	}
	printContract(created)
	return nil
}

// decodeContractYAML decodes a hand-written contract. Unknown keys are
// rejected outright: a typo such as a top-level "packages" field must not be
// silently dropped, because the contract hash and its approval scopes are
// derived from the decoded structure.
func decodeContractYAML(raw []byte) (contract.Contract, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var c contract.Contract
	if err := dec.Decode(&c); err != nil {
		return contract.Contract{}, fmt.Errorf("parsing contract: %w", err)
	}
	return c, nil
}

type contractView struct {
	Contract contract.Contract `json:"contract"`
	Pending  []string          `json:"pending"`
	Events   []contract.Event  `json:"events"`
}

func runContractGet(args []string) error {
	fs := flag.NewFlagSet("contract get", flag.ContinueOnError)
	id := fs.String("id", "", "contract id (required)")
	addr := fs.String("addr", defaultAddr, "daemon address")
	asJSON := fs.Bool("json", false, "print raw JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" {
		return fmt.Errorf("-id is required")
	}
	var view contractView
	if err := apiCall(http.MethodGet, *addr+"/contracts/"+*id, nil, &view); err != nil {
		return err
	}
	if *asJSON {
		out, _ := json.MarshalIndent(view, "", "  ")
		fmt.Println(string(out))
		return nil
	}
	printContract(view.Contract)
	fmt.Printf("pending: %s\n", scopeList(view.Pending))
	return nil
}

func runContractPending(args []string) error {
	fs := flag.NewFlagSet("contract pending", flag.ContinueOnError)
	id := fs.String("id", "", "contract id (required)")
	addr := fs.String("addr", defaultAddr, "daemon address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" {
		return fmt.Errorf("-id is required")
	}
	var view contractView
	if err := apiCall(http.MethodGet, *addr+"/contracts/"+*id, nil, &view); err != nil {
		return err
	}
	if len(view.Pending) == 0 {
		fmt.Println("all scopes approved")
		return nil
	}
	for _, scope := range view.Pending {
		fmt.Println(scope)
	}
	return nil
}

func runContractDecision(args []string, approve bool) error {
	fs := flag.NewFlagSet("contract decision", flag.ContinueOnError)
	id := fs.String("id", "", "contract id (required)")
	scope := fs.String("scope", "", "approval scope, e.g. plan or network:example.org (required)")
	note := fs.String("note", "", "decision note")
	addr := fs.String("addr", defaultAddr, "daemon address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" || *scope == "" {
		return fmt.Errorf("-id and -scope are required")
	}
	path := "/approve"
	if !approve {
		path = "/reject"
	}
	body := map[string]any{"scope": *scope, "note": *note}
	var view struct {
		Contract contract.Contract `json:"contract"`
		Pending  []string          `json:"pending"`
	}
	if err := apiCall(http.MethodPost, *addr+"/contracts/"+*id+path, body, &view); err != nil {
		return err
	}
	verb := "approved"
	if !approve {
		verb = "rejected"
	}
	fmt.Printf("%s %s; pending=%s\n", verb, *scope, scopeList(view.Pending))
	return nil
}

func runContractEvents(args []string) error {
	fs := flag.NewFlagSet("contract events", flag.ContinueOnError)
	id := fs.String("id", "", "contract id (required)")
	addr := fs.String("addr", defaultAddr, "daemon address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" {
		return fmt.Errorf("-id is required")
	}
	var view contractView
	if err := apiCall(http.MethodGet, *addr+"/contracts/"+*id, nil, &view); err != nil {
		return err
	}
	for _, e := range view.Events {
		fmt.Printf("%s  %s  %s\n", e.CreatedAt.Format("2006-01-02T15:04:05Z07:00"), e.Event, e.DataJSON)
	}
	return nil
}

func printContract(c contract.Contract) {
	fmt.Printf("contract %s v%d  hash=%s\n", c.ID, c.Version, c.Hash)
	fmt.Printf("goal: %s\n", c.Goal)
	fmt.Printf("workspace: %s %s (%s, test=%s)\n", c.Workspace.Mode, c.Workspace.Path,
		c.Workspace.Language, c.Workspace.TestCommand)
	fmt.Printf("deliverables: ")
	for i, d := range c.Deliverables {
		if i > 0 {
			fmt.Print(", ")
		}
		fmt.Printf("%s (%s)", d.Path, d.Kind)
	}
	fmt.Println()
	hosts := make([]string, 0, len(c.Network.Hosts))
	for _, h := range c.Network.Hosts {
		hosts = append(hosts, h.Host)
	}
	fmt.Printf("network: %s; credentials=%s\n", scopeList(hosts), c.Network.Credentials)
	pkgs := make([]string, 0, len(c.Environment.Packages))
	for _, p := range c.Environment.Packages {
		pkgs = append(pkgs, p.Name+"@"+p.Version)
	}
	fmt.Printf("packages: %s\n", scopeList(pkgs))
	fmt.Printf("approval scopes: %s\n", scopeList(c.RequiredScopes()))
	fmt.Printf("approved: %s\n", scopeList(approvedScopes(c)))
}

func approvedScopes(c contract.Contract) []string {
	var out []string
	for _, scope := range c.RequiredScopes() {
		if c.Approved(scope) {
			out = append(out, scope)
		}
	}
	return out
}

func scopeList(in []string) string {
	if len(in) == 0 {
		return "—"
	}
	return strings.Join(in, ", ")
}

func shortID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}
