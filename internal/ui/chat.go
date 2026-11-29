package ui

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/tcs76321/athanor/internal/chat"
	"github.com/tcs76321/athanor/internal/project"
)

type chatMessageView struct {
	chat.Message
	Sources   []chat.Source
	Citations []chat.Citation
}

// handleChat renders the global conversation surface.
func (u *UI) handleChat(w http.ResponseWriter, r *http.Request) {
	u.renderChat(w, r, chat.ScopeGlobal, "", project.Project{}, "")
}

// handleWorkshop renders the limited-write global surface.
func (u *UI) handleWorkshop(w http.ResponseWriter, r *http.Request) {
	u.renderChat(w, r, chat.ScopeWorkshop, "", project.Project{}, "")
}

// handleProjectChat renders one project's conversation surface.
func (u *UI) handleProjectChat(w http.ResponseWriter, r *http.Request) {
	p, err := u.deps.Projects.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		u.fail(w, err)
		return
	}
	u.renderChat(w, r, chat.ScopeProject, p.ID, p, "")
}

func (u *UI) renderChat(w http.ResponseWriter, r *http.Request, scope chat.Scope, projectID string, p project.Project, actionError string) {
	if u.deps.Chat == nil {
		u.render(w, "Chat", chatUnavailableBody, map[string]any{"Scope": scope})
		return
	}
	ctx := r.Context()
	conversationID := strings.TrimSpace(r.URL.Query().Get("conversation"))
	var conv chat.Conversation
	var views []chatMessageView
	if conversationID != "" {
		c, msgs, err := u.deps.Chat.Conversation(ctx, conversationID)
		if err != nil {
			u.fail(w, err)
			return
		}
		if c.Scope != scope || c.ProjectID != projectID {
			u.fail(w, &chatScopeError{})
			return
		}
		conv = c
		for _, m := range msgs {
			v := chatMessageView{Message: m}
			if m.Role == "assistant" {
				v.Sources, _ = u.deps.Chat.Sources(ctx, m.ID)
				v.Citations, _ = u.deps.Chat.Citations(ctx, m.ID)
			}
			views = append(views, v)
		}
	}
	threads, err := u.deps.Chat.Conversations(ctx, scope, projectID, 20)
	if err != nil {
		u.fail(w, err)
		return
	}
	title := "Chat"
	if scope == chat.ScopeProject {
		title = "Chat — " + p.Name
	}
	if scope == chat.ScopeWorkshop {
		title = "Workshop"
	}
	u.render(w, title, chatBody, map[string]any{
		"Scope":        scope,
		"Project":      p,
		"ProjectID":    projectID,
		"Conversation": conv,
		"Messages":     views,
		"Threads":      threads,
		"ActionError":  actionError,
		"Help":         chat.HelpText(scope),
		"Global":       scope == chat.ScopeGlobal,
		"Workshop":     scope == chat.ScopeWorkshop,
		"ProjectChat":  scope == chat.ScopeProject,
	})
}

func (u *UI) handleChatPost(w http.ResponseWriter, r *http.Request) {
	u.postChat(w, r, chat.ScopeGlobal, "")
}

func (u *UI) handleWorkshopPost(w http.ResponseWriter, r *http.Request) {
	u.postChat(w, r, chat.ScopeWorkshop, "")
}

func (u *UI) handleProjectChatPost(w http.ResponseWriter, r *http.Request) {
	p, err := u.deps.Projects.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		u.fail(w, err)
		return
	}
	u.postChat(w, r, chat.ScopeProject, p.ID)
}

func (u *UI) postChat(w http.ResponseWriter, r *http.Request, scope chat.Scope, projectID string) {
	if u.deps.Chat == nil {
		http.Error(w, "chat is not wired", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		u.fail(w, err)
		return
	}
	var p project.Project
	if scope == chat.ScopeProject {
		var err error
		p, err = u.deps.Projects.Get(r.Context(), projectID)
		if err != nil {
			u.fail(w, err)
			return
		}
	}
	message := strings.TrimSpace(r.PostFormValue("message"))
	if message == "" {
		u.renderChat(w, r, scope, projectID, p, "Type a message first.")
		return
	}
	res, err := u.deps.Chat.Ask(r.Context(), chat.AskInput{
		Scope:          scope,
		ProjectID:      projectID,
		ConversationID: strings.TrimSpace(r.PostFormValue("conversation_id")),
		Message:        message,
	})
	if err != nil {
		u.renderChat(w, r, scope, projectID, p, err.Error())
		return
	}
	path := "/ui/chat"
	if scope == chat.ScopeProject {
		path = "/ui/projects/" + url.PathEscape(projectID) + "/chat"
	}
	if scope == chat.ScopeWorkshop {
		path = "/ui/workshop"
	}
	http.Redirect(w, r, path+"?conversation="+url.QueryEscape(res.Conversation.ID), http.StatusSeeOther)
}

type chatScopeError struct{}

func (*chatScopeError) Error() string { return "conversation belongs to another chat scope" }
