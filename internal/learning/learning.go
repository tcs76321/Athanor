// Package learning turns captured task experiences into deterministic,
// evidence-bearing lessons. It does not change policy: a lesson starts
// proposed and a later, human-approved selection pass may act on it.
package learning

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/experience"
	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/store"
)

// ErrNotFound reports a missing lesson.
var ErrNotFound = errors.New("learning: not found")

// Lesson is one scoped observation mined from experiences.
type Lesson struct {
	ID           string
	Scope        string
	ProjectID    string
	Kind         string
	Subject      string
	Statement    string
	EvidenceJSON string
	Samples      int
	Confidence   float64
	Status       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Repo persists lessons.
type Repo struct{ db *store.Store }

// NewRepo returns a lesson repository over s.
func NewRepo(s *store.Store) *Repo { return &Repo{db: s} }

// Service mines and reads lessons.
type Service struct {
	experiences *experience.Repo
	repo        *Repo
}

// NewService returns the learning service.
func NewService(experiences *experience.Repo, repo *Repo) *Service {
	return &Service{experiences: experiences, repo: repo}
}

// List returns lessons for a project (or all when projectID is empty).
func (s *Service) List(ctx context.Context, projectID string, limit int) ([]Lesson, error) {
	return s.repo.List(ctx, projectID, limit)
}

// MineProject computes one observation per capability/language cohort with at
// least three samples. It is deterministic and idempotent: re-mining upserts
// the same subject instead of creating duplicates.
func (s *Service) MineProject(ctx context.Context, projectID string) ([]Lesson, error) {
	if s == nil || s.experiences == nil || s.repo == nil {
		return nil, errors.New("learning: service is not configured")
	}
	exps, err := s.experiences.List(ctx, projectID, 500)
	if err != nil {
		return nil, err
	}
	type cohort struct {
		samples, accepted, testsPassed int
		tokens, wallMS                 int64
	}
	groups := map[string]*cohort{}
	for _, e := range exps {
		capability := strings.TrimSpace(e.Capability)
		if capability == "" {
			capability = "unknown"
		}
		language := strings.TrimSpace(e.Language)
		if language == "" {
			language = "unknown"
		}
		key := capability + "/" + language
		g := groups[key]
		if g == nil {
			g = &cohort{}
			groups[key] = g
		}
		g.samples++
		if e.Accepted {
			g.accepted++
		}
		if e.TestsPassed {
			g.testsPassed++
		}
		g.tokens += int64(e.Tokens)
		g.wallMS += e.WallMS
	}
	var out []Lesson
	for key, g := range groups {
		if g.samples < 3 {
			continue
		}
		denom := int64(g.samples)
		if g.accepted > 0 {
			denom = int64(g.accepted)
		}
		tokensPer := g.tokens / denom
		wallPer := time.Duration(g.wallMS/denom) * time.Millisecond
		statement := fmt.Sprintf(
			"%s: %d/%d accepted (%.0f%%), %d tests passed; %d tokens and %s per accepted task.",
			key, g.accepted, g.samples,
			100*float64(g.accepted)/float64(g.samples),
			g.testsPassed, tokensPer, wallPer.Round(time.Second))
		evidence, _ := json.Marshal(map[string]any{
			"samples": g.samples, "accepted": g.accepted, "tests_passed": g.testsPassed,
			"tokens": g.tokens, "wall_ms": g.wallMS,
		})
		lesson := Lesson{
			Scope: "project", ProjectID: projectID, Kind: "observation",
			Subject: "capability:" + key, Statement: statement,
			EvidenceJSON: string(evidence), Samples: g.samples,
			Confidence: math.Min(1, float64(g.samples)/10),
			Status:     "proposed",
		}
		saved, err := s.repo.Upsert(ctx, lesson)
		if err != nil {
			return nil, err
		}
		out = append(out, saved)
	}
	return out, nil
}

// Upsert inserts or updates one lesson by (scope, project, subject). An
// existing active/retired status is preserved; the statement and evidence are
// refreshed.
func (r *Repo) Upsert(ctx context.Context, l Lesson) (Lesson, error) {
	if r == nil || r.db == nil {
		return Lesson{}, errors.New("learning: nil store")
	}
	if strings.TrimSpace(l.Subject) == "" || strings.TrimSpace(l.Statement) == "" {
		return Lesson{}, errors.New("learning: lesson needs a subject and statement")
	}
	if l.Scope == "" {
		l.Scope = "project"
	}
	if l.Status == "" {
		l.Status = "proposed"
	}
	if l.ID == "" {
		l.ID = ids.New()
	}
	now := time.Now().UTC()
	if l.CreatedAt.IsZero() {
		l.CreatedAt = now
	}
	l.UpdatedAt = now
	if _, err := r.db.DB().ExecContext(ctx, `
		INSERT INTO learning_lessons
		  (id, scope, project_id, kind, subject, statement, evidence_json,
		   samples, confidence, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(scope, project_id, subject) DO UPDATE SET
		  statement = excluded.statement,
		  evidence_json = excluded.evidence_json,
		  samples = excluded.samples,
		  confidence = excluded.confidence,
		  updated_at = excluded.updated_at`,
		l.ID, l.Scope, l.ProjectID, l.Kind, l.Subject, l.Statement, l.EvidenceJSON,
		l.Samples, l.Confidence, l.Status,
		l.CreatedAt.Format(time.RFC3339Nano), l.UpdatedAt.Format(time.RFC3339Nano)); err != nil {
		return Lesson{}, fmt.Errorf("learning: upsert: %w", err)
	}
	return r.bySubject(ctx, l.Scope, l.ProjectID, l.Subject)
}

// List returns lessons, newest first.
func (r *Repo) List(ctx context.Context, projectID string, limit int) ([]Lesson, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("learning: nil store")
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	q := `SELECT ` + columns + ` FROM learning_lessons`
	args := []any{}
	if projectID != "" {
		q += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	q += ` ORDER BY updated_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.ReadDB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("learning: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Lesson
	for rows.Next() {
		l, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *Repo) bySubject(ctx context.Context, scope, projectID, subject string) (Lesson, error) {
	row := r.db.ReadDB().QueryRowContext(ctx,
		`SELECT `+columns+` FROM learning_lessons WHERE scope = ? AND project_id = ? AND subject = ?`,
		scope, projectID, subject)
	l, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Lesson{}, ErrNotFound
	}
	return l, err
}

const columns = `id, scope, project_id, kind, subject, statement, evidence_json,
	samples, confidence, status, created_at, updated_at`

type scanner interface{ Scan(...any) error }

func scan(s scanner) (Lesson, error) {
	var l Lesson
	var created, updated string
	if err := s.Scan(&l.ID, &l.Scope, &l.ProjectID, &l.Kind, &l.Subject, &l.Statement,
		&l.EvidenceJSON, &l.Samples, &l.Confidence, &l.Status, &created, &updated); err != nil {
		return Lesson{}, err
	}
	l.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	l.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return l, nil
}
