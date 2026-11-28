package planning

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Service ties a generator to the store.
type Service struct {
	gen   Generator
	store *Store
}

func NewService(gen Generator, st *Store) *Service { return &Service{gen: gen, store: st} }

const (
	seedCallTimeout   = 8 * time.Minute
	expandCallTimeout = 8 * time.Minute
)

func (s *Service) Generate(ctx context.Context, projectID, optionID string, req Request) (Session, error) {
	if s.gen == nil {
		return Session{}, fmt.Errorf("planning: no generator configured")
	}
	sess, err := s.store.Begin(ctx, projectID, optionID)
	if err != nil {
		return Session{}, err
	}
	fail := func(err error) (Session, error) {
		fctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.store.Fail(fctx, sess.ID, err.Error())
		return Session{}, err
	}

	// One observer wraps the caller's callback and persists the live stage so
	// a restart can show a truthful state.
	pinnedModel, pinnedTarget := "", 0
	report := func(ev ProgressEvent) {
		if ev.Model != "" {
			pinnedModel = ev.Model
		}
		if ev.ContextTarget > 0 {
			pinnedTarget = ev.ContextTarget
		}
		pctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		s.store.Progress(pctx, sess.ID, stageLabel(ev), ev.Model, ev.PromptBytes, ev.ResponseBytes, ev.Tail, ev.Tokens)
		cancel()
		if req.Progress != nil {
			req.Progress(ev)
		}
	}

	// Call 1: three seeds, one per stance. A model that returns only one or
	// two seeds gets bounded single-stance repair calls rather than failing
	// the whole run.
	seeds, seedErr := s.collectSeeds(ctx, req, report)
	if seedErr != nil {
		return fail(seedErr)
	}
	if err := s.store.SaveSeeds(ctx, sess.ID, seeds); err != nil {
		return fail(err)
	}
	report(ProgressEvent{Phase: "seed", Stage: "seeds", Detail: "three plan seeds ready"})

	// Calls 2–4: one expansion per seed, once each, with one contract repair.
	for i, seed := range seeds {
		s.store.MarkExpanding(ctx, sess.ID, i)
		others := make([]Seed, 0, len(seeds)-1)
		for j, other := range seeds {
			if j != i {
				others = append(others, other)
			}
		}
		expandReq := req
		expandReq.Phase = "expand"
		expandReq.Seed = &seed
		expandReq.OtherSeeds = others
		expandReq.Model = pinnedModel
		expandReq.ContextTarget = pinnedTarget
		expandReq.Progress = func(ev ProgressEvent) {
			ev.PlanIndex = i + 1
			report(ev)
		}
		report(ProgressEvent{Phase: "expand", Stage: "expand", Detail: "expanding " + seed.Stance, PlanIndex: i + 1})
		var expanded Candidate
		var expandErr error
		for attempt := 0; attempt < 2; attempt++ {
			if attempt > 0 {
				expandReq.Repair = expandErr.Error()
				report(ProgressEvent{Phase: "expand", Stage: "repair", Detail: "repairing plan " + seed.Stance, PlanIndex: i + 1})
			}
			callCtx, cancel := context.WithTimeout(ctx, expandCallTimeout)
			raw, genErr := s.gen.Generate(callCtx, expandReq)
			cancel()
			if genErr != nil {
				expandErr = genErr
				break
			}
			candidate, parseErr := ParseOne(raw)
			if parseErr == nil {
				candidate, parseErr = ValidateExpanded(candidate, seed)
			}
			if parseErr == nil {
				expanded = candidate
				expandErr = nil
				break
			}
			expandErr = parseErr
			report(ProgressEvent{Phase: "expand", Stage: "rejected", Detail: parseErr.Error(), PlanIndex: i + 1})
		}
		if expandErr != nil {
			s.store.FailCandidate(ctx, sess.ID, i, expandErr.Error())
			report(ProgressEvent{Phase: "expand", Stage: "failed", Detail: expandErr.Error(), PlanIndex: i + 1})
			continue
		}
		if err := s.store.SaveExpanded(ctx, sess.ID, i, expanded); err != nil {
			return fail(err)
		}
		report(ProgressEvent{Phase: "expand", Stage: "expanded", Detail: "plan " + seed.Stance + " ready", PlanIndex: i + 1, Candidates: i + 1})
	}
	if err := s.store.Finish(ctx, sess.ID); err != nil {
		return fail(err)
	}
	got, ok, err := s.store.getByID(ctx, sess.ID)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, fmt.Errorf("planning: session disappeared after completion")
	}
	return got, nil
}

// GenerateSingle runs the direct on-ramp: one bounded model call, one plan,
// one repair retry. The session is durable and the candidate is immediately
// approvable.
func (s *Service) GenerateSingle(ctx context.Context, projectID, optionID string, req Request) (Session, error) {
	if s.gen == nil {
		return Session{}, fmt.Errorf("planning: no generator configured")
	}
	sess, err := s.store.Begin(ctx, projectID, optionID)
	if err != nil {
		return Session{}, err
	}
	fail := func(err error) (Session, error) {
		fctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.store.Fail(fctx, sess.ID, err.Error())
		return Session{}, err
	}
	req.Phase = "single"
	report := func(ev ProgressEvent) {
		pctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		s.store.Progress(pctx, sess.ID, stageLabel(ev), ev.Model, ev.PromptBytes, ev.ResponseBytes, ev.Tail, ev.Tokens)
		cancel()
		if req.Progress != nil {
			req.Progress(ev)
		}
	}
	var candidate Candidate
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			req.Repair = lastErr.Error()
			report(ProgressEvent{Phase: "single", Stage: "repair", Detail: "repairing the direct plan"})
		}
		callCtx, cancel := context.WithTimeout(ctx, expandCallTimeout)
		raw, genErr := s.gen.Generate(callCtx, req)
		cancel()
		if genErr != nil {
			return fail(genErr)
		}
		parsed, parseErr := ParseOne(raw)
		if parseErr == nil {
			parsed, parseErr = ValidateSingle(parsed)
		}
		if parseErr == nil {
			candidate = parsed
			lastErr = nil
			break
		}
		lastErr = parseErr
		report(ProgressEvent{Phase: "single", Stage: "rejected", Detail: parseErr.Error()})
	}
	if lastErr != nil {
		return fail(lastErr)
	}
	if err := s.store.Complete(ctx, sess.ID, []Candidate{candidate}); err != nil {
		return fail(err)
	}
	if err := s.store.Finish(ctx, sess.ID); err != nil {
		return fail(err)
	}
	report(ProgressEvent{Phase: "single", Stage: "done", Detail: "plan ready", Candidates: 1})
	got, ok, err := s.store.getByID(ctx, sess.ID)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, fmt.Errorf("planning: session disappeared after completion")
	}
	return got, nil
}

// collectSeeds gets one seed per stance. The combined call is tried twice;
// if the model still returns fewer than three valid seeds, each missing stance
// gets a bounded single-stance call. A malformed object never discards the
// usable seeds from the same response.
func (s *Service) collectSeeds(ctx context.Context, req Request, report func(ProgressEvent)) ([]Seed, error) {
	seedReq := req
	seedReq.Phase = "seed"
	seedReq.Progress = report
	set := map[string]Seed{}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			seedReq.Repair = lastErr.Error()
			report(ProgressEvent{Phase: "seed", Stage: "repair", Detail: "repairing the plan seeds"})
		}
		raw, err := s.generateSeed(ctx, seedReq)
		if err != nil {
			return nil, err
		}
		parsed, parseErr := ParseSeeds(raw)
		if parseErr != nil {
			lastErr = parseErr
			report(ProgressEvent{Phase: "seed", Stage: "rejected", Detail: parseErr.Error()})
			continue
		}
		for stance, seed := range seedSet(parsed) {
			if _, ok := set[stance]; !ok {
				set[stance] = seed
			}
		}
		if len(set) == len(allStances) {
			return orderedSeeds(set), nil
		}
		lastErr = fmt.Errorf("planning: the response is missing the %s stance(s)",
			strings.Join(missingStances(set), ", "))
		report(ProgressEvent{Phase: "seed", Stage: "rejected", Detail: lastErr.Error()})
	}
	for _, stance := range missingStances(set) {
		report(ProgressEvent{Phase: "seed", Stage: "seed_one", Detail: "requesting the " + stance + " seed"})
		if err := s.collectOneSeed(ctx, req, stance, report, set); err != nil {
			return nil, err
		}
	}
	if len(set) != len(allStances) {
		return nil, fmt.Errorf("planning: could not collect all three stances (missing %s)",
			strings.Join(missingStances(set), ", "))
	}
	return orderedSeeds(set), nil
}

func (s *Service) collectOneSeed(ctx context.Context, req Request, stance string, report func(ProgressEvent), set map[string]Seed) error {
	oneReq := req
	oneReq.Phase = "seed_one"
	oneReq.SeedStance = stance
	oneReq.Progress = report
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			oneReq.Repair = lastErr.Error()
			report(ProgressEvent{Phase: "seed", Stage: "repair", Detail: "repairing the " + stance + " seed"})
		}
		raw, err := s.generateSeed(ctx, oneReq)
		if err != nil {
			return err
		}
		parsed, parseErr := ParseSeeds(raw)
		if parseErr != nil {
			lastErr = parseErr
			report(ProgressEvent{Phase: "seed", Stage: "rejected", Detail: parseErr.Error()})
			continue
		}
		for _, seed := range parsed {
			if strings.TrimSpace(seed.Stance) == "" {
				seed.Stance = stance
			}
			if v, verr := ValidateSeed(seed); verr == nil {
				if _, ok := set[v.Stance]; !ok {
					set[v.Stance] = v
				}
			}
		}
		if _, ok := set[stance]; ok {
			return nil
		}
		lastErr = fmt.Errorf("planning: the response did not contain a %q seed", stance)
		report(ProgressEvent{Phase: "seed", Stage: "rejected", Detail: lastErr.Error()})
	}
	return fmt.Errorf("planning: the model did not produce the %q seed after repair: %w", stance, lastErr)
}

func (s *Service) generateSeed(ctx context.Context, req Request) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, seedCallTimeout)
	defer cancel()
	return s.gen.Generate(callCtx, req)
}

func stageLabel(ev ProgressEvent) string {
	if ev.Phase == "" {
		return ev.Stage
	}
	if ev.PlanIndex > 0 {
		return fmt.Sprintf("%s:%d:%s", ev.Phase, ev.PlanIndex, ev.Stage)
	}
	return ev.Phase + ":" + ev.Stage
}

// InterruptStale marks plan runs whose process died as interrupted. The UI
// calls this on boot; a stale run is immediately retryable.
func (s *Service) InterruptStale(ctx context.Context, olderThan time.Duration) error {
	return s.store.InterruptStale(ctx, olderThan)
}

func (s *Service) Get(ctx context.Context, projectID string) (Session, bool, error) {
	return s.store.Get(ctx, projectID)
}

// Reset discards the project's planning history.
func (s *Service) Reset(ctx context.Context, projectID string) error {
	return s.store.Reset(ctx, projectID)
}

// Revise runs one bounded plan-editor call against a candidate and stores the
// resulting immutable revision. It never approves or starts work.
func (s *Service) Revise(ctx context.Context, projectID, candidateID, instruction string, req Request) (Revision, error) {
	if s.gen == nil {
		return Revision{}, fmt.Errorf("planning: no generator configured")
	}
	sess, ok, err := s.store.Get(ctx, projectID)
	if err != nil {
		return Revision{}, err
	}
	if !ok {
		return Revision{}, fmt.Errorf("planning: no session for project")
	}
	var current *Candidate
	for i := range sess.Candidates {
		if sess.Candidates[i].ID == candidateID {
			c := sess.Candidates[i]
			current = &c
			break
		}
	}
	if current == nil {
		return Revision{}, fmt.Errorf("planning: candidate %s is not in this session", candidateID)
	}
	req.Phase = "revise"
	req.Current = current
	req.Instruction = instruction
	req.Model = sess.Model
	if req.Goal == "" {
		req.Goal = current.Title
	}
	var revised Candidate
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			req.Repair = lastErr.Error()
		}
		callCtx, cancel := context.WithTimeout(ctx, expandCallTimeout)
		raw, genErr := s.gen.Generate(callCtx, req)
		cancel()
		if genErr != nil {
			return Revision{}, genErr
		}
		parsed, parseErr := ParseOne(raw)
		if parseErr == nil {
			parsed, parseErr = ValidateRevision(parsed)
		}
		if parseErr == nil {
			revised = parsed
			lastErr = nil
			break
		}
		lastErr = parseErr
	}
	if lastErr != nil {
		return Revision{}, lastErr
	}
	rev, err := s.store.SaveRevision(ctx, sess.ID, candidateID, sess.SelectedRevisionID,
		"assistant", instruction, sess.Model, revised)
	if err != nil {
		return Revision{}, err
	}
	_ = s.store.AddMessage(ctx, sess.ID, candidateID, "user", instruction, "")
	_ = s.store.AddMessage(ctx, sess.ID, candidateID, "assistant",
		"Proposed a revised plan. Review the diff before applying it.", rev.ID)
	return rev, nil
}

// Revisions lists a candidate's revision history.
func (s *Service) Revisions(ctx context.Context, candidateID string) ([]Revision, error) {
	return s.store.ListRevisions(ctx, candidateID)
}

// SaveRevision stores a manual edit as a new immutable revision.
func (s *Service) SaveRevision(ctx context.Context, projectID, candidateID string, c Candidate) (Revision, error) {
	sess, ok, err := s.store.Get(ctx, projectID)
	if err != nil {
		return Revision{}, err
	}
	if !ok {
		return Revision{}, fmt.Errorf("planning: no session for project")
	}
	if !candidateInSession(sess, candidateID) {
		return Revision{}, fmt.Errorf("planning: candidate %s is not in this session", candidateID)
	}
	c, err = ValidateRevision(c)
	if err != nil {
		return Revision{}, err
	}
	return s.store.SaveRevision(ctx, sess.ID, candidateID, sess.SelectedRevisionID, "user", "", "", c)
}

// Messages lists the candidate's editor conversation.
func (s *Service) Messages(ctx context.Context, candidateID string) ([]EditMessage, error) {
	return s.store.Messages(ctx, candidateID)
}

// ApplyRevision promotes an existing revision to the candidate's working copy
// without creating another revision.
func (s *Service) ApplyRevision(ctx context.Context, projectID, revisionID string) (Revision, error) {
	rev, err := s.store.Revision(ctx, revisionID)
	if err != nil {
		return Revision{}, err
	}
	sess, ok, err := s.store.Get(ctx, projectID)
	if err != nil {
		return Revision{}, err
	}
	if !ok || sess.ID != rev.SessionID {
		return Revision{}, fmt.Errorf("planning: revision %s is not in this project", revisionID)
	}
	if !candidateInSession(sess, rev.CandidateID) {
		return Revision{}, fmt.Errorf("planning: revision %s targets a candidate outside this project", revisionID)
	}
	if err := s.store.SetWorkingRevision(ctx, sess.ID, rev.CandidateID, rev); err != nil {
		return Revision{}, err
	}
	return rev, nil
}

// candidateInSession reports whether candidateID is one of the session's
// candidates. It is the scope check that keeps a crafted form value from
// attaching a revision to another project's candidate.
func candidateInSession(sess Session, candidateID string) bool {
	for i := range sess.Candidates {
		if sess.Candidates[i].ID == candidateID {
			return true
		}
	}
	return false
}

func (s *Service) Select(ctx context.Context, projectID string, index int) error {
	return s.store.Select(ctx, projectID, index)
}

func (s *Service) SelectByID(ctx context.Context, projectID, candidateID string) error {
	return s.store.SelectByID(ctx, projectID, candidateID)
}
