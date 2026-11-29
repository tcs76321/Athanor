package browser

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeRunner struct {
	opened, closed int
	actions        []Action
	result         Result
	openErr        error
	actErr         error
	extractErr     error
}

func (f *fakeRunner) Open(ctx context.Context, target string) (Session, error) {
	f.opened++
	if f.openErr != nil {
		return Session{}, f.openErr
	}
	return Session{ID: "s1", URL: target}, nil
}
func (f *fakeRunner) Act(ctx context.Context, id string, a Action) error {
	f.actions = append(f.actions, a)
	return f.actErr
}
func (f *fakeRunner) Extract(ctx context.Context, id string) (Result, error) {
	return f.result, f.extractErr
}
func (f *fakeRunner) Close(ctx context.Context, id string) error {
	f.closed++
	return nil
}

func policy() Policy {
	p := DefaultPolicy()
	p.AllowedHostSuffixes = []string{"example.com", "docs.example.com"}
	return p
}

func TestPolicyURL(t *testing.T) {
	p := policy()
	for _, u := range []string{"https://example.com/a", "https://docs.example.com/x"} {
		if err := p.CheckURL(u); err != nil {
			t.Errorf("%s rejected: %v", u, err)
		}
	}
	for _, u := range []string{"http://example.com", "https://evilexample.com", "https://example.com.evil.test"} {
		if err := p.CheckURL(u); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
}

func TestActionAllowlist(t *testing.T) {
	p := policy()
	if err := p.ValidateAction(Action{Op: OpClick, Selector: "main a"}); err != nil {
		t.Fatal(err)
	}
	if err := p.ValidateAction(Action{Op: OpType, Selector: "input", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []Action{
		{Op: "eval", Text: "alert(1)"},
		{Op: OpClick, Selector: ""},
		{Op: OpClick, Selector: "a\nb"},
		{Op: OpType, Selector: "input", Text: strings.Repeat("x", 2000)},
	} {
		if err := p.ValidateAction(a); err == nil {
			t.Errorf("action %+v accepted", a)
		}
	}
}

func TestRunActionsAndCloses(t *testing.T) {
	f := &fakeRunner{result: Result{URL: "https://example.com", Title: "Example", Markdown: "hi", Status: 200}}
	s := New(f, policy())
	res, err := s.Run(context.Background(), Request{
		URL: "https://example.com",
		Actions: []Action{
			{Op: OpClick, Selector: "main a"},
			{Op: OpWait, TimeoutMS: 100},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Markdown != "hi" || f.opened != 1 || f.closed != 1 || len(f.actions) != 2 {
		t.Fatalf("res=%+v runner=%+v", res, f)
	}
}

func TestRunClosesAfterActionFailure(t *testing.T) {
	f := &fakeRunner{actErr: errors.New("no such selector")}
	s := New(f, policy())
	if _, err := s.Run(context.Background(), Request{
		URL: "https://example.com", Actions: []Action{{Op: OpClick, Selector: "a"}},
	}); err == nil {
		t.Fatal("action failure must surface")
	}
	if f.closed != 1 {
		t.Fatalf("closed = %d", f.closed)
	}
}

func TestRunFailsClosedWithoutRunner(t *testing.T) {
	if _, err := New(nil, policy()).Run(context.Background(), Request{URL: "https://example.com"}); err == nil {
		t.Fatal("nil runner must fail")
	}
}

func TestRunBoundsActionsAndOutput(t *testing.T) {
	p := policy()
	p.MaxActions = 1
	p.MaxBytes = 2
	f := &fakeRunner{result: Result{Markdown: "abcdef"}}
	s := New(f, p)
	if _, err := s.Run(context.Background(), Request{
		URL: "https://example.com", Actions: []Action{{Op: OpWait}, {Op: OpWait}},
	}); err == nil {
		t.Fatal("too many actions accepted")
	}
	res, err := s.Run(context.Background(), Request{URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Markdown != "ab" || !res.Truncated {
		t.Fatalf("result = %+v", res)
	}
}
