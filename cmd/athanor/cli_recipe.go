package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/tcs76321/athanor/internal/recipe"
	"gopkg.in/yaml.v3"
)

// runRecipes lists the ADR-0157 recipe ledger.
func runRecipes(args []string) error {
	fs := flag.NewFlagSet("recipes", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	status := fs.String("status", "", "proposed|build_approved|built|approved|rejected|revoked")
	limit := fs.Int("limit", 50, "maximum rows")
	asJSON := fs.Bool("json", false, "print raw JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var out struct {
		Recipes []recipe.Record `json:"recipes"`
	}
	url := fmt.Sprintf("%s/recipes?limit=%d", *addr, *limit)
	if s := strings.TrimSpace(*status); s != "" {
		url += "&status=" + s
	}
	if err := apiCall("GET", url, nil, &out); err != nil {
		return err
	}
	if *asJSON {
		raw, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	if len(out.Recipes) == 0 {
		fmt.Println("No recipe versions recorded.")
		return nil
	}
	fmt.Printf("%-24s %-12s %-16s %-10s %s\n", "ID", "VERSION", "TECHNOLOGY", "STATUS", "DIGEST")
	for _, r := range out.Recipes {
		digest := r.Digest
		if digest == "" {
			digest = "—"
		}
		fmt.Printf("%-24s %-12s %-16s %-10s %s\n", r.ID, r.Version, r.Technology, r.Status, digest)
	}
	return nil
}

// runRecipe operates on one recipe version. The consent subcommands are the
// user's final key; the daemon enforces the ordering and hash binding.
func runRecipe(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: athanor recipe propose|plan|get|approve|reject|forge|build|revoke|pin|unpin|pinned")
	}
	switch args[0] {
	case "propose":
		return runRecipePropose(args[1:])
	case "plan":
		return runRecipePlan(args[1:])
	case "get":
		return runRecipeGet(args[1:])
	case "approve":
		return runRecipeDecision(args[1:], recipe.DecisionApproved)
	case "reject":
		return runRecipeDecision(args[1:], recipe.DecisionRejected)
	case "build":
		return runRecipeBuild(args[1:])
	case "forge":
		return runRecipeForge(args[1:])
	case "revoke":
		return runRecipeRevoke(args[1:])
	case "pin":
		return runRecipePin(args[1:])
	case "unpin":
		return runRecipeUnpin(args[1:])
	case "pinned":
		return runRecipePinned(args[1:])
	default:
		return fmt.Errorf("unknown recipe subcommand %q", args[0])
	}
}

func runRecipePropose(args []string) error {
	fs := flag.NewFlagSet("recipe propose", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	manifestPath := fs.String("manifest", "", "manifest YAML/JSON file")
	evidencePath := fs.String("evidence", "", "evidence JSON file (optional)")
	reviewPath := fs.String("review", "", "model review JSON file")
	asJSON := fs.Bool("json", false, "print raw JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *manifestPath == "" || *reviewPath == "" {
		return fmt.Errorf("recipe propose: -manifest and -review are required")
	}
	var m recipe.Manifest
	if err := decodeFile(*manifestPath, &m); err != nil {
		return err
	}
	var review recipe.Review
	if err := decodeFile(*reviewPath, &review); err != nil {
		return err
	}
	body := map[string]any{"manifest": m, "review": review}
	if *evidencePath != "" {
		raw, err := os.ReadFile(*evidencePath)
		if err != nil {
			return err
		}
		body["evidence"] = json.RawMessage(raw)
	}
	var rec recipe.Record
	if err := apiCall("POST", *addr+"/recipes", body, &rec); err != nil {
		return err
	}
	if *asJSON {
		raw, _ := json.MarshalIndent(rec, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	fmt.Printf("proposed %s@%s (%s)\n", rec.ID, rec.Version, rec.Status)
	fmt.Printf("evidence %s\nreview   %s\n", rec.EvidenceHash, rec.ReviewHash)
	return nil
}

func runRecipePlan(args []string) error {
	fs := flag.NewFlagSet("recipe plan", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	manifestPath := fs.String("manifest", "", "manifest YAML/JSON file (or use -id/-version)")
	id := fs.String("id", "", "stored recipe id")
	version := fs.String("version", "", "stored recipe version")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *manifestPath != "" {
		var m recipe.Manifest
		if err := decodeFile(*manifestPath, &m); err != nil {
			return err
		}
		plan, err := recipe.ForgePlan(m)
		if err != nil {
			return err
		}
		fmt.Print(plan.Containerfile)
		return nil
	}
	if *id == "" || *version == "" {
		return fmt.Errorf("recipe plan: -manifest or -id and -version are required")
	}
	var plan recipe.Plan
	if err := apiCall("GET", *addr+"/recipes/"+*id+"/"+*version+"/plan", nil, &plan); err != nil {
		return err
	}
	fmt.Print(plan.Containerfile)
	return nil
}

func runRecipeGet(args []string) error {
	fs := flag.NewFlagSet("recipe get", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	id := fs.String("id", "", "recipe id")
	version := fs.String("version", "", "recipe version")
	asJSON := fs.Bool("json", false, "print raw JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" || *version == "" {
		return fmt.Errorf("recipe get: -id and -version are required")
	}
	var out struct {
		Recipe   recipe.Record    `json:"recipe"`
		Consents []recipe.Consent `json:"consents"`
		Events   []recipe.Event   `json:"events"`
	}
	if err := apiCall("GET", *addr+"/recipes/"+*id+"/"+*version, nil, &out); err != nil {
		return err
	}
	if *asJSON {
		raw, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	r := out.Recipe
	fmt.Printf("%s@%s — %s (%s)\n", r.ID, r.Version, r.Status, r.Technology)
	fmt.Printf("base: %s\n", r.Manifest.Base)
	fmt.Printf("digest: %s\n", orDash(r.Digest))
	fmt.Printf("evidence: %s\nreview:   %s\n", r.EvidenceHash, r.ReviewHash)
	fmt.Printf("consents: %d\nevents:   %d\n", len(out.Consents), len(out.Events))
	return nil
}

func runRecipeDecision(args []string, decision recipe.Decision) error {
	fs := flag.NewFlagSet("recipe decision", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	id := fs.String("id", "", "recipe id")
	version := fs.String("version", "", "recipe version")
	stage := fs.String("stage", "build", "build|use")
	scope := fs.String("scope", "global", "global|project")
	projectID := fs.String("project", "", "project id for scope=project")
	note := fs.String("note", "", "decision note")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" || *version == "" {
		return fmt.Errorf("recipe decision: -id and -version are required")
	}
	var detail struct {
		Recipe recipe.Record `json:"recipe"`
	}
	if err := apiCall("GET", *addr+"/recipes/"+*id+"/"+*version, nil, &detail); err != nil {
		return err
	}
	body := map[string]any{
		"stage": *stage, "decision": decision, "scope": *scope,
		"project_id": *projectID, "note": *note,
		"evidence_hash": detail.Recipe.EvidenceHash, "review_hash": detail.Recipe.ReviewHash,
	}
	var rec recipe.Record
	if err := apiCall("POST", *addr+"/recipes/"+*id+"/"+*version+"/decision", body, &rec); err != nil {
		return err
	}
	fmt.Printf("%s@%s — %s\n", rec.ID, rec.Version, rec.Status)
	return nil
}

func runRecipeForge(args []string) error {
	fs := flag.NewFlagSet("recipe forge", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	id := fs.String("id", "", "recipe id")
	version := fs.String("version", "", "recipe version")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" || *version == "" {
		return fmt.Errorf("recipe forge: -id and -version are required")
	}
	var rec recipe.Record
	if err := apiCall("POST", *addr+"/recipes/"+*id+"/"+*version+"/forge", nil, &rec); err != nil {
		return err
	}
	fmt.Printf("%s@%s — %s (%s)\n", rec.ID, rec.Version, rec.Status, rec.Digest)
	return nil
}

func runRecipeBuild(args []string) error {
	fs := flag.NewFlagSet("recipe build", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	id := fs.String("id", "", "recipe id")
	version := fs.String("version", "", "recipe version")
	sbomPath := fs.String("sbom", "", "SBOM file")
	digest := fs.String("digest", "", "image digest (sha256:...)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" || *version == "" || *sbomPath == "" || *digest == "" {
		return fmt.Errorf("recipe build: -id, -version, -sbom, and -digest are required")
	}
	raw, err := os.ReadFile(*sbomPath)
	if err != nil {
		return err
	}
	var rec recipe.Record
	if err := apiCall("POST", *addr+"/recipes/"+*id+"/"+*version+"/build",
		map[string]string{"sbom": string(raw), "digest": *digest}, &rec); err != nil {
		return err
	}
	fmt.Printf("%s@%s — %s (%s)\n", rec.ID, rec.Version, rec.Status, rec.Digest)
	return nil
}

func runRecipeRevoke(args []string) error {
	fs := flag.NewFlagSet("recipe revoke", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	id := fs.String("id", "", "recipe id")
	version := fs.String("version", "", "recipe version")
	reason := fs.String("reason", "", "reason (recorded)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" || *version == "" || strings.TrimSpace(*reason) == "" {
		return fmt.Errorf("recipe revoke: -id, -version, and -reason are required")
	}
	var rec recipe.Record
	if err := apiCall("POST", *addr+"/recipes/"+*id+"/"+*version+"/revoke",
		map[string]string{"reason": *reason}, &rec); err != nil {
		return err
	}
	fmt.Printf("%s@%s — %s\n", rec.ID, rec.Version, rec.Status)
	return nil
}

func runRecipePin(args []string) error {
	fs := flag.NewFlagSet("recipe pin", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	projectID := fs.String("project", "", "project id")
	id := fs.String("id", "", "recipe id")
	version := fs.String("version", "", "recipe version")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *projectID == "" || *id == "" || *version == "" {
		return fmt.Errorf("recipe pin: -project, -id, and -version are required")
	}
	var pin recipe.Pin
	if err := apiCall("POST", *addr+"/projects/"+*projectID+"/recipe",
		map[string]string{"recipe_id": *id, "version": *version}, &pin); err != nil {
		return err
	}
	fmt.Printf("pinned %s@%s to project %s (%s)\n", pin.RecipeID, pin.Version, pin.ProjectID, pin.Reference())
	return nil
}

func runRecipeUnpin(args []string) error {
	fs := flag.NewFlagSet("recipe unpin", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	projectID := fs.String("project", "", "project id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *projectID == "" {
		return fmt.Errorf("recipe unpin: -project is required")
	}
	if err := apiCall("DELETE", *addr+"/projects/"+*projectID+"/recipe", nil, nil); err != nil {
		return err
	}
	fmt.Println("unpinned")
	return nil
}

func runRecipePinned(args []string) error {
	fs := flag.NewFlagSet("recipe pinned", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	projectID := fs.String("project", "", "project id")
	asJSON := fs.Bool("json", false, "print raw JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *projectID == "" {
		return fmt.Errorf("recipe pinned: -project is required")
	}
	var pin recipe.Pin
	if err := apiCall("GET", *addr+"/projects/"+*projectID+"/recipe", nil, &pin); err != nil {
		return err
	}
	if *asJSON {
		raw, _ := json.MarshalIndent(pin, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	fmt.Printf("%s@%s → %s\n", pin.RecipeID, pin.Version, pin.Reference())
	return nil
}

func decodeFile(path string, out any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if strings.HasSuffix(path, ".json") {
		return json.Unmarshal(raw, out)
	}
	return yaml.Unmarshal(raw, out)
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
