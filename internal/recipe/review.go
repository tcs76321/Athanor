package recipe

import (
	"errors"
	"fmt"
	"strings"
)

// Verdict is the model's advisory opinion. It is never approval: the engine
// gates and the user consent, and neither may be replaced by a verdict.
type Verdict string

const (
	VerdictRecommend Verdict = "recommend"
	VerdictCaution   Verdict = "caution"
	VerdictReject    Verdict = "reject"
)

// Valid reports whether v is a known verdict.
func (v Verdict) Valid() bool {
	return v == VerdictRecommend || v == VerdictCaution || v == VerdictReject
}

// Review is the structured, cited model opinion shown beside the evidence.
type Review struct {
	RecipeID     string
	Version      string
	Verdict      Verdict
	Confidence   float64
	Concerns     []string
	Citations    []string
	EvidenceHash string
	Model        string
}

// ValidateReview rejects an unsupported or uncited opinion. The concerns may
// be empty only for a recommend verdict.
func ValidateReview(r Review) error {
	var errs []error
	if strings.TrimSpace(r.RecipeID) == "" || strings.TrimSpace(r.Version) == "" {
		errs = append(errs, errors.New("review needs a recipe id and version"))
	}
	if !r.Verdict.Valid() {
		errs = append(errs, fmt.Errorf("verdict %q must be recommend, caution, or reject", r.Verdict))
	}
	if r.Confidence < 0 || r.Confidence > 1 {
		errs = append(errs, errors.New("confidence must be between 0 and 1"))
	}
	if len(r.Citations) == 0 {
		errs = append(errs, errors.New("a review must cite the evidence it used"))
	}
	if r.Verdict != VerdictRecommend && len(r.Concerns) == 0 {
		errs = append(errs, errors.New("caution/reject needs at least one concern"))
	}
	if strings.TrimSpace(r.EvidenceHash) == "" {
		errs = append(errs, errors.New("review must bind to the evidence hash"))
	}
	return errors.Join(errs...)
}
