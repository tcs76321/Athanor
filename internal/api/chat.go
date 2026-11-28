package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/tcs76321/athanor/internal/chat"
	"github.com/tcs76321/athanor/internal/project"
)

type chatMessageRequest struct {
	Scope          string `json:"scope"`
	ProjectID      string `json:"project_id"`
	ConversationID string `json:"conversation_id"`
	Message        string `json:"message"`
}

type chatMessageResponse struct {
	ConversationID string          `json:"conversation_id"`
	MessageID      string          `json:"message_id"`
	Reply          string          `json:"reply"`
	Intent         string          `json:"intent"`
	RouteNote      string          `json:"route_note,omitempty"`
	EngineOnly     bool            `json:"engine_only"`
	Sources        []chat.Source   `json:"sources,omitempty"`
	Citations      []chat.Citation `json:"citations,omitempty"`
}

// handleChatMessage routes one user message. The body is the only input; the
// engine chooses the intent, retrieves the sources, and only then calls the
// model for prose.
func (a *API) handleChatMessage(w http.ResponseWriter, r *http.Request) {
	if a.chat == nil {
		writeError(w, http.StatusServiceUnavailable, "chat is not wired on this daemon")
		return
	}
	var req chatMessageRequest
	if !decodeBody(w, r, &req) {
		return
	}
	scope := chat.Scope(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = chat.ScopeGlobal
	}
	res, err := a.chat.Ask(r.Context(), chat.AskInput{
		Scope:          scope,
		ProjectID:      strings.TrimSpace(req.ProjectID),
		ConversationID: strings.TrimSpace(req.ConversationID),
		Message:        req.Message,
	})
	if err != nil {
		writeError(w, chatStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, chatMessageResponse{
		ConversationID: res.Conversation.ID,
		MessageID:      res.Assistant.ID,
		Reply:          res.Assistant.Content,
		Intent:         string(res.Intent),
		RouteNote:      res.RouteNote,
		EngineOnly:     res.EngineOnly,
		Sources:        res.Sources,
		Citations:      res.Citations,
	})
}

// handleChatConversations lists threads for a surface.
func (a *API) handleChatConversations(w http.ResponseWriter, r *http.Request) {
	if a.chat == nil {
		writeError(w, http.StatusServiceUnavailable, "chat is not wired on this daemon")
		return
	}
	scope := chat.Scope(strings.TrimSpace(r.URL.Query().Get("scope")))
	projectID := strings.TrimSpace(r.URL.Query().Get("project_id"))
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	convs, err := a.chat.Conversations(r.Context(), scope, projectID, limit)
	if err != nil {
		writeError(w, chatStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": convs})
}

// handleChatConversation returns one thread with its messages and the
// sources/citations behind each assistant message.
func (a *API) handleChatConversation(w http.ResponseWriter, r *http.Request) {
	if a.chat == nil {
		writeError(w, http.StatusServiceUnavailable, "chat is not wired on this daemon")
		return
	}
	conv, msgs, err := a.chat.Conversation(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, chatStatus(err), err.Error())
		return
	}
	type messageView struct {
		chat.Message
		Sources   []chat.Source   `json:"sources,omitempty"`
		Citations []chat.Citation `json:"citations,omitempty"`
	}
	views := make([]messageView, 0, len(msgs))
	for _, m := range msgs {
		v := messageView{Message: m}
		if m.Role == "assistant" {
			v.Sources, _ = a.chat.Sources(r.Context(), m.ID)
			v.Citations, _ = a.chat.Citations(r.Context(), m.ID)
		}
		views = append(views, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversation": conv, "messages": views})
}

func chatStatus(err error) int {
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, chat.ErrUnknownScope), errors.Is(err, chat.ErrProjectRequired):
		return http.StatusBadRequest
	case errors.Is(err, project.ErrNotFound):
		return http.StatusNotFound
	default:
		return http.StatusBadRequest
	}
}
