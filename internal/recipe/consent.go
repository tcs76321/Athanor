package recipe

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Stage is the consent gate a decision applies to. Building runs install code
// in the forge; use makes the image available to projects. They are separate
// human decisions (ADR-0157).
type Stage string

const (
	StageBuild Stage = "build"
	StageUse   Stage = "use"
)

// Valid reports whether s is a known consent stage.
func (s Stage) Valid() bool { return s == StageBuild || s == StageUse }

// Decision is the user's final answer.
type Decision string

const (
	DecisionApproved Decision = "approved"
	DecisionRejected Decision = "rejected"
)

// Valid reports whether d is a decision.
func (d Decision) Valid() bool { return d == DecisionApproved || d == DecisionRejected }

// ConsentScope is where a consent applies.
type ConsentScope string

const (
	// ScopeGlobal makes the recipe available to every project.
	ScopeGlobal ConsentScope = "global"
	// ScopeProject limits it to one project.
	ScopeProject ConsentScope = "project"
)

// Consent is one recorded human decision. It is the final key in the
// three-key gate: engine pass, model advice, user consent.
type Consent struct {
	RecipeID     string       `json:"recipe_id"`
	Version      string       `json:"version"`
	Stage        Stage        `json:"stage"`
	Decision     Decision     `json:"decision"`
	Scope        ConsentScope `json:"scope"`
	ProjectID    string       `json:"project_id,omitempty"`
	EvidenceHash string       `json:"evidence_hash,omitempty"`
	ReviewHash   string       `json:"review_hash,omitempty"`
	Note         string       `json:"note,omitempty"`
	At           time.Time    `json:"at"`
}

// ValidateConsent checks the decision's shape. The caller enforces ordering:
// a use consent requires an approved build consent and an approved manifest.
func ValidateConsent(c Consent) error {
	var errs []error
	if strings.TrimSpace(c.RecipeID) == "" || strings.TrimSpace(c.Version) == "" {
		errs = append(errs, errors.New("recipe id and version are required"))
	}
	if !c.Stage.Valid() {
		errs = append(errs, fmt.Errorf("stage %q must be build or use", c.Stage))
	}
	if !c.Decision.Valid() {
		errs = append(errs, fmt.Errorf("decision %q must be approved or rejected", c.Decision))
	}
	switch c.Scope {
	case ScopeGlobal:
		if strings.TrimSpace(c.ProjectID) != "" {
			errs = append(errs, errors.New("a global consent cannot name a project"))
		}
	case ScopeProject:
		if strings.TrimSpace(c.ProjectID) == "" {
			errs = append(errs, errors.New("a project consent needs a project id"))
		}
	default:
		errs = append(errs, fmt.Errorf("scope %q must be global or project", c.Scope))
	}
	if c.Decision == DecisionApproved {
		if strings.TrimSpace(c.EvidenceHash) == "" {
			errs = append(errs, errors.New("an approval needs the evidence hash it was based on"))
		}
		if strings.TrimSpace(c.ReviewHash) == "" {
			errs = append(errs, errors.New("an approval needs the model-review hash it was based on"))
		}
	}
	return errors.Join(errs...)
}

// AllowUse is the ordering rule: a use consent is valid only after an approved
// build consent. The caller also verifies Manifest.ValidateApproved.
func AllowUse(build, use Consent) error {
	if build.RecipeID != use.RecipeID || build.Version != use.Version {
		return errors.New("build and use consents must name the same recipe version")
	}
	if build.Stage != StageBuild || build.Decision != DecisionApproved {
		return errors.New("no approved build consent for this recipe version")
	}
	if use.Stage != StageUse || use.Decision != DecisionApproved {
		return errors.New("the use consent is not an approval")
	}
	return nil
}
