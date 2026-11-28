package chat

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/store"
)

// ErrNotFound reports a missing conversation.
var ErrNotFound = errors.New("chat conversation not found")

// Conversation is one persisted thread.
type Conversation struct {
	ID        string
	ProjectID string
	Scope     Scope
	Title     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Message is one persisted turn.
type Message struct {
	ID               string
	ConversationID   string
	Role             string
	Content          string
	Intent           Intent
	RouteNote        string
	Model            string
	PromptTokens     int
	CompletionTokens int
	CreatedAt        time.Time
}

// Source is one engine-supplied piece of evidence. SourceID is the
// model-facing label ("S1", "S2", ...).
type Source struct {
	SourceID string
	Kind     string
	Ref      string
	Label    string
	Content  string
}

// Citation is one validated [S#] reference from an assistant message.
type Citation struct {
	SourceID string
	Kind     string
	Ref      string
	Label    string
}

// Repo persists conversations, messages, sources, and citations.
type Repo struct{ store *store.Store }

// NewRepo returns a repository over s.
func NewRepo(s *store.Store) *Repo { return &Repo{store: s} }

const conversationColumns = `id, COALESCE(project_id,''), scope, title, created_at, updated_at`
const messageColumns = `id, conversation_id, role, content, intent, route_note, model,
	prompt_tokens, completion_tokens, created_at`

// CreateConversation inserts a thread.
func (r *Repo) CreateConversation(ctx context.Context, scope Scope, projectID, title string) (Conversation, error) {
	id := ids.New()
	now := time.Now().UTC()
	_, err := r.store.DB().ExecContext(ctx,
		`INSERT INTO conversations (id, project_id, scope, title, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		id, nullString(projectID), string(scope), title, formatTime(now), formatTime(now))
	if err != nil {
		return Conversation{}, fmt.Errorf("creating conversation: %w", err)
	}
	return Conversation{ID: id, ProjectID: projectID, Scope: scope, Title: title, CreatedAt: now, UpdatedAt: now}, nil
}

// GetConversation loads one thread.
func (r *Repo) GetConversation(ctx context.Context, id string) (Conversation, error) {
	row := r.store.ReadDB().QueryRowContext(ctx,
		`SELECT `+conversationColumns+` FROM conversations WHERE id = ?`, id)
	c, err := scanConversation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Conversation{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return c, err
}

// ListConversations returns recent threads, newest first. Empty scope means
// every scope; a project filter is applied when projectID is non-empty.
func (r *Repo) ListConversations(ctx context.Context, scope Scope, projectID string, limit int) ([]Conversation, error) {
	q := `SELECT ` + conversationColumns + ` FROM conversations WHERE 1=1`
	args := []any{}
	if scope != "" {
		q += ` AND scope = ?`
		args = append(args, string(scope))
	}
	if projectID != "" {
		q += ` AND project_id = ?`
		args = append(args, projectID)
	}
	q += ` ORDER BY updated_at DESC, id DESC`
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := r.store.ReadDB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("listing conversations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Conversation
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// AppendMessage inserts one message and touches its conversation.
func (r *Repo) AppendMessage(ctx context.Context, m Message) (Message, error) {
	if m.ID == "" {
		m.ID = ids.New()
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	if m.Intent == "" {
		m.Intent = IntentAnswer
	}
	tx, err := r.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return Message{}, fmt.Errorf("beginning chat message: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx,
		`INSERT INTO chat_messages
		   (id, conversation_id, role, content, intent, route_note, model,
		    prompt_tokens, completion_tokens, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ConversationID, m.Role, m.Content, string(m.Intent), m.RouteNote,
		m.Model, m.PromptTokens, m.CompletionTokens, formatTime(m.CreatedAt))
	if err != nil {
		return Message{}, fmt.Errorf("inserting chat message: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE conversations SET updated_at = ? WHERE id = ?`,
		formatTime(m.CreatedAt), m.ConversationID); err != nil {
		return Message{}, fmt.Errorf("touching conversation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Message{}, fmt.Errorf("committing chat message: %w", err)
	}
	return m, nil
}

// Messages returns a conversation's messages oldest-first. limit <= 0 means
// no limit; a positive limit returns the most recent N in chronological order.
func (r *Repo) Messages(ctx context.Context, conversationID string, limit int) ([]Message, error) {
	q := `SELECT ` + messageColumns + ` FROM chat_messages WHERE conversation_id = ?`
	args := []any{conversationID}
	if limit > 0 {
		q += ` ORDER BY created_at DESC, id DESC LIMIT ?`
		args = append(args, limit)
	} else {
		q += ` ORDER BY created_at ASC, id ASC`
	}
	rows, err := r.store.ReadDB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("listing chat messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if limit > 0 {
		// The query returned newest-first; reverse into chronological order.
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

// AddSources records the source list behind one assistant message.
func (r *Repo) AddSources(ctx context.Context, messageID string, sources []Source) error {
	if len(sources) == 0 {
		return nil
	}
	tx, err := r.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning chat sources: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := formatTime(time.Now().UTC())
	for _, s := range sources {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO chat_sources (id, message_id, source_id, kind, ref, label, content, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			ids.New(), messageID, s.SourceID, s.Kind, s.Ref, s.Label, s.Content, now)
		if err != nil {
			return fmt.Errorf("inserting chat source %s: %w", s.SourceID, err)
		}
	}
	return tx.Commit()
}

// AddCitations records the validated citations for one assistant message.
func (r *Repo) AddCitations(ctx context.Context, messageID string, citations []Citation) error {
	if len(citations) == 0 {
		return nil
	}
	tx, err := r.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning chat citations: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := formatTime(time.Now().UTC())
	for _, c := range citations {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO chat_citations (id, message_id, source_id, kind, ref, label, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			ids.New(), messageID, c.SourceID, c.Kind, c.Ref, c.Label, now)
		if err != nil {
			return fmt.Errorf("inserting chat citation %s: %w", c.SourceID, err)
		}
	}
	return tx.Commit()
}

// SourcesForMessage returns a message's source list in display order.
func (r *Repo) SourcesForMessage(ctx context.Context, messageID string) ([]Source, error) {
	rows, err := r.store.ReadDB().QueryContext(ctx,
		`SELECT source_id, kind, ref, label, content FROM chat_sources
		 WHERE message_id = ? ORDER BY source_id ASC`, messageID)
	if err != nil {
		return nil, fmt.Errorf("listing chat sources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Source
	for rows.Next() {
		var s Source
		if err := rows.Scan(&s.SourceID, &s.Kind, &s.Ref, &s.Label, &s.Content); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// CitationsForMessage returns a message's validated citations.
func (r *Repo) CitationsForMessage(ctx context.Context, messageID string) ([]Citation, error) {
	rows, err := r.store.ReadDB().QueryContext(ctx,
		`SELECT source_id, kind, ref, label FROM chat_citations
		 WHERE message_id = ? ORDER BY source_id ASC`, messageID)
	if err != nil {
		return nil, fmt.Errorf("listing chat citations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Citation
	for rows.Next() {
		var c Citation
		if err := rows.Scan(&c.SourceID, &c.Kind, &c.Ref, &c.Label); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func scanConversation(row interface{ Scan(...any) error }) (Conversation, error) {
	var c Conversation
	var scope, created, updated string
	if err := row.Scan(&c.ID, &c.ProjectID, &scope, &c.Title, &created, &updated); err != nil {
		return Conversation{}, err
	}
	c.Scope = Scope(scope)
	c.CreatedAt = parseTime(created)
	c.UpdatedAt = parseTime(updated)
	return c, nil
}

func scanMessage(row interface{ Scan(...any) error }) (Message, error) {
	var m Message
	var intent, created string
	if err := row.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content, &intent,
		&m.RouteNote, &m.Model, &m.PromptTokens, &m.CompletionTokens, &created); err != nil {
		return Message{}, err
	}
	m.Intent = Intent(intent)
	m.CreatedAt = parseTime(created)
	return m, nil
}

// chatTimeLayout is fixed-width so SQLite's text ordering is chronological.
// RFC3339Nano trims trailing zeros, which makes `.123Z` sort after `.1234Z`.
const chatTimeLayout = "2006-01-02T15:04:05.000000000Z"

func formatTime(t time.Time) string { return t.UTC().Format(chatTimeLayout) }

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
