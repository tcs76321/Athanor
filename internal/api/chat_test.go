package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/chat"
)

type fakeChat struct {
	last chat.AskInput
	res  chat.AskResult
	err  error
}

func (f *fakeChat) Ask(ctx context.Context, in chat.AskInput) (chat.AskResult, error) {
	f.last = in
	return f.res, f.err
}

func (f *fakeChat) Conversations(ctx context.Context, scope chat.Scope, projectID string, limit int) ([]chat.Conversation, error) {
	return []chat.Conversation{{ID: "c1", Scope: scope, ProjectID: projectID, Title: "t"}}, f.err
}

func (f *fakeChat) Conversation(ctx context.Context, id string) (chat.Conversation, []chat.Message, error) {
	return chat.Conversation{ID: id}, []chat.Message{{ID: "m1", ConversationID: id, Role: "assistant", Content: "hi"}}, f.err
}

func (f *fakeChat) Sources(ctx context.Context, messageID string) ([]chat.Source, error) {
	return []chat.Source{{SourceID: "S1", Kind: "project", Ref: "p1", Label: "Project"}}, nil
}

func (f *fakeChat) Citations(ctx context.Context, messageID string) ([]chat.Citation, error) {
	return []chat.Citation{{SourceID: "S1", Kind: "project", Ref: "p1", Label: "Project"}}, nil
}

func TestChatRoutes(t *testing.T) {
	fake := &fakeChat{res: chat.AskResult{
		Conversation: chat.Conversation{ID: "c1", Scope: chat.ScopeProject, ProjectID: "p1"},
		Assistant:    chat.Message{ID: "m2", ConversationID: "c1", Role: "assistant", Content: "answer [S1]"},
		Intent:       chat.IntentAnswer,
		Sources:      []chat.Source{{SourceID: "S1", Kind: "project", Ref: "p1", Label: "Project"}},
		Citations:    []chat.Citation{{SourceID: "S1", Kind: "project", Ref: "p1", Label: "Project"}},
	}}
	a := &API{chat: fake}
	mux := http.NewServeMux()
	a.Register(mux)

	body := strings.NewReader(`{"scope":"project","project_id":"p1","message":"what?"}`)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/chat/messages", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp chatMessageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Reply != "answer [S1]" || resp.ConversationID != "c1" || len(resp.Citations) != 1 {
		t.Fatalf("response = %+v", resp)
	}
	if fake.last.Scope != chat.ScopeProject || fake.last.ProjectID != "p1" || fake.last.Message != "what?" {
		t.Fatalf("ask input = %+v", fake.last)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/chat/conversations?scope=project&project_id=p1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"c1"`) {
		t.Fatalf("conversations: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/chat/conversations/c1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sources"`) {
		t.Fatalf("conversation: %d %s", rec.Code, rec.Body.String())
	}
}

func TestChatRouteUnwired(t *testing.T) {
	a := &API{}
	mux := http.NewServeMux()
	a.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/chat/messages", strings.NewReader(`{}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
}
