package main

import (
	"flag"
	"fmt"
	"net/http"
	"strings"

	"github.com/tcs76321/athanor/internal/environment"
)

func runEnv(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: athanor env detect -repo PATH | setup -project ID")
	}
	switch args[0] {
	case "detect", "plan":
		fs := flag.NewFlagSet("env detect", flag.ContinueOnError)
		repo := fs.String("repo", "", "repository path (required)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *repo == "" {
			return fmt.Errorf("-repo is required")
		}
		spec, err := environment.Detect(*repo)
		if err != nil {
			return err
		}
		printEnvironment(spec)
		return nil
	case "setup":
		fs := flag.NewFlagSet("env setup", flag.ContinueOnError)
		projectID := fs.String("project", "", "project id (required)")
		addr := fs.String("addr", defaultAddr, "daemon address")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *projectID == "" {
			return fmt.Errorf("-project is required")
		}
		var out struct {
			Language    string   `json:"language"`
			Manager     string   `json:"manager"`
			Files       []string `json:"files"`
			Install     string   `json:"install"`
			TestCommand string   `json:"test_command"`
		}
		if err := apiCall(http.MethodPost, *addr+"/projects/"+*projectID+"/setup", nil, &out); err != nil {
			return err
		}
		printEnvironment(environment.Spec{
			Language: out.Language, Manager: out.Manager, Files: out.Files,
			Install: out.Install, TestCommand: out.TestCommand,
		})
		fmt.Println("environment ready")
		return nil
	default:
		return fmt.Errorf("unknown env subcommand %q", args[0])
	}
}

func printEnvironment(spec environment.Spec) {
	fmt.Printf("language: %s\n", spec.Language)
	if spec.Manager != "" {
		fmt.Printf("manager: %s\n", spec.Manager)
	}
	if len(spec.Files) > 0 {
		fmt.Printf("files: %s\n", strings.Join(spec.Files, ", "))
	}
	if spec.TestCommand != "" {
		fmt.Printf("test command: %s\n", spec.TestCommand)
	}
	if spec.Install != "" {
		fmt.Printf("install: %s\n", spec.Install)
	} else {
		fmt.Println("install: none (base environment is enough)")
	}
}
