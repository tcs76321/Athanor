package recipe

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/store"
)

// ErrNotFound reports a missing recipe version.
var ErrNotFound = errors.New("recipe version not found")

// Status is the recipe version's lifecycle.
type Status string

const (
	StatusProposed      Status = "proposed"
	StatusBuildApproved Status = "build_approved"
	StatusBuilt         Status = "built"
	StatusApproved      Status = "approved"
	StatusRejected      Status = "rejected"
	StatusRevoked       Status = "revoked"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusProposed, StatusBuildApproved, StatusBuilt, StatusApproved, StatusRejected, StatusRevoked:
		return true
	default:
		return false
	}
}

// Record is one persisted recipe version.
type Record struct {
	ID           string    `json:"id"`
	Version      string    `json:"version"`
	Technology   string    `json:"technology"`
	Status       Status    `json:"status"`
	Manifest     Manifest  `json:"manifest"`
	EvidenceJSON string    `json:"evidence_json,omitempty"`
	ReviewJSON   string    `json:"review_json,omitempty"`
	EvidenceHash string    `json:"evidence_hash"`
	ReviewHash   string    `json:"review_hash"`
	SBOM         string    `json:"sbom,omitempty"`
	Digest       string    `json:"digest,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Pin is one project's approved recipe attachment.
type Pin struct {
	ProjectID string    `json:"project_id"`
	RecipeID  string    `json:"recipe_id"`
	Version   string    `json:"version"`
	Image     string    `json:"image"`
	Digest    string    `json:"digest"`
	PinnedAt  time.Time `json:"pinned_at"`
}

// Reference returns the digest-pinned image reference.
func (p Pin) Reference() string {
	if p.Image == "" || p.Digest == "" {
		return ""
	}
	return p.Image + "@" + p.Digest
}

// Event is one append-only recipe audit entry.
type Event struct {
	RecipeID  string    `json:"recipe_id"`
	Version   string    `json:"version"`
	Event     string    `json:"event"`
	DataJSON  string    `json:"data_json"`
	CreatedAt time.Time `json:"created_at"`
}

// Store persists recipe versions, consents, and events.
type Store struct{ db *store.Store }

// NewStore returns a recipe ledger over s.
func NewStore(s *store.Store) *Store { return &Store{db: s} }

const recipeColumns = `id, version, technology, status, manifest_json, evidence_json,
	review_json, evidence_hash, review_hash, sbom, digest, created_at, updated_at`

// Propose records a recipe version with its evidence and cited model review.
// It validates the proposal, the default official-source policy, and the
// review before writing anything.
func (s *Store) Propose(ctx context.Context, m Manifest, evidence any, review Review) (Record, error) {
	if err := m.ValidateProposal(); err != nil {
		return Record{}, err
	}
	if err := DefaultSourcePolicy().CheckManifest(m); err != nil {
		return Record{}, err
	}
	evidenceJSON, err := marshalJSON(evidence, map[string]any{})
	if err != nil {
		return Record{}, fmt.Errorf("marshal evidence: %w", err)
	}
	evidenceHash := hashOf(evidenceJSON)
	review.EvidenceHash = evidenceHash
	if review.RecipeID == "" {
		review.RecipeID = m.ID
	}
	if review.Version == "" {
		review.Version = m.Version
	}
	if review.RecipeID != m.ID || review.Version != m.Version {
		return Record{}, errors.New("review names a different recipe version")
	}
	if err := ValidateReview(review); err != nil {
		return Record{}, err
	}
	reviewJSON, err := json.Marshal(review)
	if err != nil {
		return Record{}, fmt.Errorf("marshal review: %w", err)
	}
	manifestJSON, err := json.Marshal(m)
	if err != nil {
		return Record{}, fmt.Errorf("marshal manifest: %w", err)
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return Record{}, fmt.Errorf("begin recipe propose: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := formatRecipeTime(time.Now())
	_, err = tx.ExecContext(ctx,
		`INSERT INTO recipe_versions
		   (id, version, technology, status, manifest_json, evidence_json, review_json,
		    evidence_hash, review_hash, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.Version, m.Technology, string(StatusProposed), string(manifestJSON),
		evidenceJSON, string(reviewJSON), evidenceHash, hashOf(string(reviewJSON)), now, now)
	if err != nil {
		return Record{}, fmt.Errorf("insert recipe: %w", err)
	}
	if err := appendEventTx(ctx, tx, m.ID, m.Version, "proposed", map[string]any{
		"technology": m.Technology, "evidence_hash": evidenceHash, "review_hash": hashOf(string(reviewJSON)),
	}); err != nil {
		return Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return Record{}, fmt.Errorf("commit recipe propose: %w", err)
	}
	return s.Get(ctx, m.ID, m.Version)
}

// Get loads one recipe version.
func (s *Store) Get(ctx context.Context, id, version string) (Record, error) {
	row := s.db.ReadDB().QueryRowContext(ctx,
		`SELECT `+recipeColumns+` FROM recipe_versions WHERE id = ? AND version = ?`, id, version)
	r, err := scanRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, fmt.Errorf("%w: %s@%s", ErrNotFound, id, version)
	}
	return r, err
}

// List returns recipes newest first. Empty status means every status.
func (s *Store) List(ctx context.Context, status Status, limit int) ([]Record, error) {
	q := `SELECT ` + recipeColumns + ` FROM recipe_versions`
	args := []any{}
	if status != "" {
		q += ` WHERE status = ?`
		args = append(args, string(status))
	}
	q += ` ORDER BY updated_at DESC, id DESC`
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.ReadDB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list recipes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Record
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Consents returns the consent history for a recipe version.
func (s *Store) Consents(ctx context.Context, id, version string) ([]Consent, error) {
	rows, err := s.db.ReadDB().QueryContext(ctx,
		`SELECT stage, decision, scope, COALESCE(project_id,''), evidence_hash,
		        review_hash, note, created_at
		 FROM recipe_consents WHERE recipe_id = ? AND version = ? ORDER BY created_at ASC, id ASC`,
		id, version)
	if err != nil {
		return nil, fmt.Errorf("list recipe consents: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Consent
	for rows.Next() {
		var c Consent
		var stage, decision, scope, created string
		if err := rows.Scan(&stage, &decision, &scope, &c.ProjectID,
			&c.EvidenceHash, &c.ReviewHash, &c.Note, &created); err != nil {
			return nil, err
		}
		c.RecipeID, c.Version = id, version
		c.Stage, c.Decision, c.Scope = Stage(stage), Decision(decision), ConsentScope(scope)
		c.At = parseRecipeTime(created)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Events returns a recipe version's append-only audit trail.
func (s *Store) Events(ctx context.Context, id, version string) ([]Event, error) {
	rows, err := s.db.ReadDB().QueryContext(ctx,
		`SELECT recipe_id, version, event, data_json, created_at
		 FROM recipe_events WHERE recipe_id = ? AND version = ? ORDER BY id ASC`, id, version)
	if err != nil {
		return nil, fmt.Errorf("list recipe events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Event
	for rows.Next() {
		var e Event
		var created string
		if err := rows.Scan(&e.RecipeID, &e.Version, &e.Event, &e.DataJSON, &created); err != nil {
			return nil, err
		}
		e.CreatedAt = parseRecipeTime(created)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ApproveBuild records the user's build consent. The recipe is not built yet.
func (s *Store) ApproveBuild(ctx context.Context, id, version string, c Consent) (Record, error) {
	return s.decide(ctx, id, version, StatusProposed, StatusBuildApproved, c)
}

// ApproveUse records the user's use consent after a successful build.
func (s *Store) ApproveUse(ctx context.Context, id, version string, c Consent) (Record, error) {
	rec, err := s.Get(ctx, id, version)
	if err != nil {
		return Record{}, err
	}
	if rec.Status != StatusBuilt {
		return Record{}, fmt.Errorf("recipe %s@%s is %s, not built", id, version, rec.Status)
	}
	if err := rec.Manifest.ValidateApproved(); err != nil {
		return Record{}, err
	}
	c.RecipeID, c.Version = id, version
	if c.At.IsZero() {
		c.At = time.Now().UTC()
	}
	if err := ValidateConsent(c); err != nil {
		return Record{}, err
	}
	if c.Stage != StageUse || c.Decision != DecisionApproved {
		return Record{}, errors.New("use approval requires stage=use decision=approved")
	}
	build, err := s.consentFor(ctx, id, version, StageBuild, DecisionApproved)
	if err != nil {
		return Record{}, err
	}
	if err := AllowUse(build, c); err != nil {
		return Record{}, err
	}
	if err := s.checkConsentHashes(rec, c); err != nil {
		return Record{}, err
	}
	return s.decide(ctx, id, version, StatusBuilt, StatusApproved, c)
}

// Reject records a rejection and closes the version.
func (s *Store) Reject(ctx context.Context, id, version string, c Consent) (Record, error) {
	c.Decision = DecisionRejected
	return s.decide(ctx, id, version, "", StatusRejected, c)
}

// Revoke disables a recipe version. It is a safety action; the user is
// notified and no new job may use the version.
func (s *Store) Revoke(ctx context.Context, id, version, reason string) (Record, error) {
	rec, err := s.Get(ctx, id, version)
	if err != nil {
		return Record{}, err
	}
	switch rec.Status {
	case StatusApproved, StatusBuilt, StatusBuildApproved, StatusProposed:
	default:
		return Record{}, fmt.Errorf("recipe %s@%s is %s and cannot be revoked", id, version, rec.Status)
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return Record{}, err
	}
	defer func() { _ = tx.Rollback() }()
	now := formatRecipeTime(time.Now())
	if _, err := tx.ExecContext(ctx,
		`UPDATE recipe_versions SET status = ?, updated_at = ? WHERE id = ? AND version = ?`,
		string(StatusRevoked), now, id, version); err != nil {
		return Record{}, err
	}
	if err := appendEventTx(ctx, tx, id, version, "revoked", map[string]any{"reason": reason}); err != nil {
		return Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return Record{}, err
	}
	return s.Get(ctx, id, version)
}

// RecordBuild stores the forge result and moves a build-approved version to
// built. The manifest's SBOM/digest are persisted with the approved form.
func (s *Store) RecordBuild(ctx context.Context, id, version, sbom, digest string) (Record, error) {
	rec, err := s.Get(ctx, id, version)
	if err != nil {
		return Record{}, err
	}
	if rec.Status != StatusBuildApproved {
		return Record{}, fmt.Errorf("recipe %s@%s is %s, not build_approved", id, version, rec.Status)
	}
	m := rec.Manifest
	m.SBOM = sbom
	m.Digest = digest
	if err := m.ValidateApproved(); err != nil {
		return Record{}, err
	}
	manifestJSON, err := json.Marshal(m)
	if err != nil {
		return Record{}, err
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return Record{}, err
	}
	defer func() { _ = tx.Rollback() }()
	now := formatRecipeTime(time.Now())
	if _, err := tx.ExecContext(ctx,
		`UPDATE recipe_versions SET status = ?, manifest_json = ?, sbom = ?, digest = ?, updated_at = ?
		 WHERE id = ? AND version = ?`,
		string(StatusBuilt), string(manifestJSON), sbom, digest, now, id, version); err != nil {
		return Record{}, err
	}
	if err := appendEventTx(ctx, tx, id, version, "built", map[string]any{
		"sbom_bytes": len(sbom), "digest": digest,
	}); err != nil {
		return Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return Record{}, err
	}
	return s.Get(ctx, id, version)
}

// Pin attaches an approved recipe version to a project. It is the only bridge
// from the ledger to execution: the status, SBOM, digest, and image reference
// must all be present.
func (s *Store) Pin(ctx context.Context, projectID, id, version string) (Pin, error) {
	if strings.TrimSpace(projectID) == "" {
		return Pin{}, errors.New("project id is required")
	}
	rec, err := s.Get(ctx, id, version)
	if err != nil {
		return Pin{}, err
	}
	if rec.Status != StatusApproved {
		return Pin{}, fmt.Errorf("recipe %s@%s is %s, not approved", id, version, rec.Status)
	}
	if err := rec.Manifest.ValidateApproved(); err != nil {
		return Pin{}, err
	}
	ref := rec.Manifest.Reference()
	if ref == "" {
		return Pin{}, errors.New("recipe has no digest-pinned image reference")
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return Pin{}, err
	}
	defer func() { _ = tx.Rollback() }()
	now := formatRecipeTime(time.Now())
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO project_recipes (project_id, recipe_id, version, image, digest, pinned_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(project_id) DO UPDATE SET
		   recipe_id = excluded.recipe_id, version = excluded.version,
		   image = excluded.image, digest = excluded.digest, pinned_at = excluded.pinned_at`,
		projectID, id, version, rec.Manifest.Image, rec.Manifest.Digest, now); err != nil {
		return Pin{}, fmt.Errorf("pinning recipe: %w", err)
	}
	if err := appendEventTx(ctx, tx, id, version, "pinned", map[string]any{"project_id": projectID}); err != nil {
		return Pin{}, err
	}
	if err := tx.Commit(); err != nil {
		return Pin{}, err
	}
	return Pin{ProjectID: projectID, RecipeID: id, Version: version,
		Image: rec.Manifest.Image, Digest: rec.Manifest.Digest, PinnedAt: parseRecipeTime(now)}, nil
}

// Unpin removes a project's recipe pin. It does not revoke the recipe.
func (s *Store) Unpin(ctx context.Context, projectID string) error {
	res, err := s.db.DB().ExecContext(ctx, `DELETE FROM project_recipes WHERE project_id = ?`, projectID)
	if err != nil {
		return fmt.Errorf("unpinning recipe: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: no recipe pinned to project %s", ErrNotFound, projectID)
	}
	return nil
}

// Pinned returns a project's recipe pin, if any.
func (s *Store) Pinned(ctx context.Context, projectID string) (Pin, bool, error) {
	row := s.db.ReadDB().QueryRowContext(ctx,
		`SELECT project_id, recipe_id, version, image, digest, pinned_at
		 FROM project_recipes WHERE project_id = ?`, projectID)
	var p Pin
	var pinned string
	if err := row.Scan(&p.ProjectID, &p.RecipeID, &p.Version, &p.Image, &p.Digest, &pinned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Pin{}, false, nil
		}
		return Pin{}, false, fmt.Errorf("reading recipe pin: %w", err)
	}
	p.PinnedAt = parseRecipeTime(pinned)
	return p, true, nil
}

// PinnedImage returns the digest-pinned image reference for a project, or an
// empty string when the project uses the configured default.
func (s *Store) PinnedImage(ctx context.Context, projectID string) (string, error) {
	p, ok, err := s.Pinned(ctx, projectID)
	if err != nil || !ok {
		return "", err
	}
	return p.Reference(), nil
}

func (s *Store) decide(ctx context.Context, id, version string, from, to Status, c Consent) (Record, error) {
	rec, err := s.Get(ctx, id, version)
	if err != nil {
		return Record{}, err
	}
	if from != "" && rec.Status != from {
		return Record{}, fmt.Errorf("recipe %s@%s is %s, not %s", id, version, rec.Status, from)
	}
	c.RecipeID, c.Version = id, version
	if c.At.IsZero() {
		c.At = time.Now().UTC()
	}
	if err := ValidateConsent(c); err != nil {
		return Record{}, err
	}
	if c.Decision == DecisionApproved {
		if err := s.checkConsentHashes(rec, c); err != nil {
			return Record{}, err
		}
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return Record{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertConsentTx(ctx, tx, c); err != nil {
		return Record{}, err
	}
	now := formatRecipeTime(time.Now())
	if _, err := tx.ExecContext(ctx,
		`UPDATE recipe_versions SET status = ?, updated_at = ? WHERE id = ? AND version = ?`,
		string(to), now, id, version); err != nil {
		return Record{}, err
	}
	if err := appendEventTx(ctx, tx, id, version, string(c.Stage)+"_"+string(c.Decision), map[string]any{
		"scope": c.Scope, "project_id": c.ProjectID, "note": c.Note,
	}); err != nil {
		return Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return Record{}, err
	}
	return s.Get(ctx, id, version)
}

func (s *Store) consentFor(ctx context.Context, id, version string, stage Stage, decision Decision) (Consent, error) {
	cs, err := s.Consents(ctx, id, version)
	if err != nil {
		return Consent{}, err
	}
	for i := len(cs) - 1; i >= 0; i-- {
		if cs[i].Stage == stage && cs[i].Decision == decision {
			return cs[i], nil
		}
	}
	return Consent{}, fmt.Errorf("no %s %s consent for %s@%s", stage, decision, id, version)
}

func (s *Store) checkConsentHashes(rec Record, c Consent) error {
	if c.EvidenceHash != rec.EvidenceHash {
		return errors.New("consent evidence hash does not match the stored evidence")
	}
	if c.ReviewHash != rec.ReviewHash {
		return errors.New("consent review hash does not match the stored review")
	}
	return nil
}

func insertConsentTx(ctx context.Context, tx *sql.Tx, c Consent) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO recipe_consents
		   (id, recipe_id, version, stage, decision, scope, project_id,
		    evidence_hash, review_hash, note, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ids.New(), c.RecipeID, c.Version, string(c.Stage), string(c.Decision),
		string(c.Scope), nullString(c.ProjectID), c.EvidenceHash, c.ReviewHash,
		c.Note, formatRecipeTime(c.At))
	if err != nil {
		return fmt.Errorf("insert recipe consent: %w", err)
	}
	return nil
}

func appendEventTx(ctx context.Context, tx *sql.Tx, id, version, event string, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO recipe_events (recipe_id, version, event, data_json, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		id, version, event, string(raw), formatRecipeTime(time.Now()))
	return err
}

func scanRecord(row interface{ Scan(...any) error }) (Record, error) {
	var r Record
	var status, manifestJSON, created, updated string
	if err := row.Scan(&r.ID, &r.Version, &r.Technology, &status, &manifestJSON,
		&r.EvidenceJSON, &r.ReviewJSON, &r.EvidenceHash, &r.ReviewHash,
		&r.SBOM, &r.Digest, &created, &updated); err != nil {
		return Record{}, err
	}
	r.Status = Status(status)
	if err := json.Unmarshal([]byte(manifestJSON), &r.Manifest); err != nil {
		return Record{}, fmt.Errorf("decode recipe manifest: %w", err)
	}
	r.CreatedAt = parseRecipeTime(created)
	r.UpdatedAt = parseRecipeTime(updated)
	return r, nil
}

func marshalJSON(v any, fallback any) (string, error) {
	if v == nil {
		v = fallback
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

const recipeTimeLayout = "2006-01-02T15:04:05.000000000Z"

func formatRecipeTime(t time.Time) string { return t.UTC().Format(recipeTimeLayout) }

func parseRecipeTime(s string) time.Time {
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
