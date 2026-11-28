package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

type chatMessageResponse struct {
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id"`
	Reply          string `json:"reply"`
	Intent         string `json:"intent"`
	RouteNote      string `json:"route_note"`
	EngineOnly     bool   `json:"engine_only"`
	Sources        []struct {
		SourceID string `json:"source_id"`
		Kind     string `json:"kind"`
		Ref      string `json:"ref"`
		Label    string `json:"label"`
	} `json:"sources"`
	Citations []struct {
		SourceID string `json:"source_id"`
		Kind     string `json:"kind"`
		Ref      string `json:"ref"`
		Label    string `json:"label"`
	} `json:"citations"`
}

// runChat performs one engine-routed chat turn against the daemon. It never
// streams a tool call; the daemon's chat service chooses the intent and
// retrieves the evidence, and the model only writes the reply.
func runChat(args []string) error {
	fs := flag.NewFlagSet("chat", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "daemon address")
	projectID := fs.String("project", "", "project id (project-scoped conversation)")
	conversationID := fs.String("conversation", "", "continue an existing conversation")
	scope := fs.String("scope", "", "global|workshop|project (default: project when -project is set, else global)")
	message := fs.String("message", "", "message to send")
	asJSON := fs.Bool("json", false, "print the raw JSON response")
	if err := fs.Parse(args); err != nil {
		return err
	}
	msg := strings.TrimSpace(*message)
	if msg == "" {
		msg = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if msg == "" {
		return fmt.Errorf("chat: -message or a positional message is required")
	}
	sc := strings.TrimSpace(*scope)
	if sc == "" {
		if strings.TrimSpace(*projectID) != "" {
			sc = "project"
		} else {
			sc = "global"
		}
	}
	body := map[string]string{
		"scope":           sc,
		"project_id":      strings.TrimSpace(*projectID),
		"conversation_id": strings.TrimSpace(*conversationID),
		"message":         msg,
	}
	var resp chatMessageResponse
	if err := apiCall("POST", *addr+"/chat/messages", body, &resp); err != nil {
		return err
	}
	if *asJSON {
		raw, err := json.MarshalIndent(resp, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(raw))
		return nil
	}
	fmt.Println(resp.Reply)
	if len(resp.Citations) > 0 {
		fmt.Println()
		fmt.Println("Sources:")
		for _, c := range resp.Citations {
			fmt.Printf("  [%s] %s %s", c.SourceID, c.Kind, c.Label)
			if c.Ref != "" {
				fmt.Printf(" (%s)", c.Ref)
			}
			fmt.Println()
		}
	}
	if resp.RouteNote != "" {
		fmt.Fprintf(os.Stderr, "route: %s — %s\n", resp.Intent, resp.RouteNote)
	}
	fmt.Fprintf(os.Stderr, "conversation: %s\n", resp.ConversationID)
	return nil
}
