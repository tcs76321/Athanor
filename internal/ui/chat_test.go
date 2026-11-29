package ui

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/chat"
)

type fakeUIChat struct {
	asked chat.AskInput
	conv  chat.Conversation
	msgs  []chat.Message
}

func (f *fakeUIChat) Ask(ctx context.Context, in chat.AskInput) (chat.AskResult, error) {
	f.asked = in
	if f.conv.ID == "" {
		f.conv = chat.Conversation{ID: "c1", Scope: in.Scope, ProjectID: in.ProjectID, Title: in.Message}
	}
	user := chat.Message{ID: "u1", ConversationID: f.conv.ID, Role: "user", Content: in.Message}
	assistant := chat.Message{ID: "a1", ConversationID: f.conv.ID, Role: "assistant", Content: "answer [S1]"}
	f.msgs = []chat.Message{user, assistant}
	return chat.AskResult{
		Conversation: f.conv, UserMessage: user, Assistant: assistant,
		Intent:    chat.IntentAnswer,
		Sources:   []chat.Source{{SourceID: "S1", Kind: "project", Ref: "p1", Label: "Project"}},
		Citations: []chat.Citation{{SourceID: "S1", Kind: "project", Ref: "p1", Label: "Project"}},
	}, nil
}

func (f *fakeUIChat) Conversations(ctx context.Context, scope chat.Scope, projectID string, limit int) ([]chat.Conversation, error) {
	if f.conv.ID == "" {
		return nil, nil
	}
	return []chat.Conversation{f.conv}, nil
}

func (f *fakeUIChat) Conversation(ctx context.Context, id string) (chat.Conversation, []chat.Message, error) {
	return f.conv, f.msgs, nil
}

func (f *fakeUIChat) Sources(ctx context.Context, messageID string) ([]chat.Source, error) {
	return []chat.Source{{SourceID: "S1", Kind: "project", Ref: "p1", Label: "Project"}}, nil
}

func (f *fakeUIChat) Citations(ctx context.Context, messageID string) ([]chat.Citation, error) {
	return []chat.Citation{{SourceID: "S1", Kind: "project", Ref: "p1", Label: "Project"}}, nil
}

func TestChatPageGlobal(t *testing.T) {
	f := setup(t)
	f.ui.deps.Chat = &fakeUIChat{}
	status, body := get(t, f.ts.URL+"/ui/chat")
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	if !strings.Contains(body, "Global read-only conversation") || !strings.Contains(body, "/status") {
		t.Fatalf("chat page missing copy: %s", body)
	}
}

func TestWorkshopPage(t *testing.T) {
	f := setup(t)
	f.ui.deps.Chat = &fakeUIChat{}
	status, body := get(t, f.ts.URL+"/ui/workshop")
	if status != http.StatusOK || !strings.Contains(body, "Limited-write global surface") {
		t.Fatalf("workshop: %d %s", status, body)
	}
}

func TestChatProjectPostAndRender(t *testing.T) {
	f := setup(t)
	fake := &fakeUIChat{conv: chat.Conversation{ID: "c1", Scope: chat.ScopeProject, ProjectID: f.project.ID, Title: "hello"}}
	f.ui.deps.Chat = fake

	form := url.Values{"message": {"what is this project?"}}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.PostForm(f.ts.URL+"/ui/projects/"+f.project.ID+"/chat", form)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("post status = %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if !strings.Contains(loc, "conversation=c1") {
		t.Fatalf("location = %q", loc)
	}
	if fake.asked.Scope != chat.ScopeProject || fake.asked.ProjectID != f.project.ID {
		t.Fatalf("asked = %+v", fake.asked)
	}

	status, body := get(t, f.ts.URL+"/ui/projects/"+f.project.ID+"/chat?conversation=c1")
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	if !strings.Contains(body, "answer") || !strings.Contains(body, "S1") {
		t.Fatalf("thread missing: %s", body)
	}
}
