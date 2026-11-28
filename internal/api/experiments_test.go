package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/tcs76321/athanor/internal/experiment"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

func TestExperimentsRoute(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "experiments.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := store.Migrate(st.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := experiment.NewRepo(st).Record(ctx, experiment.Run{
		Kind: experiment.KindShadow, Arm: "single", Tokens: 120, Accepted: true, Score: 0.9,
	}); err != nil {
		t.Fatal(err)
	}

	a := New(nil, nil, nil, nil, nil, st)
	mux := http.NewServeMux()
	a.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/experiments?limit=10", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Runs []experiment.Run        `json:"runs"`
		Arms []experiment.ArmSummary `json:"arms"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Runs) != 1 || body.Runs[0].Arm != "single" {
		t.Fatalf("runs = %+v", body.Runs)
	}
	if len(body.Arms) != 1 || body.Arms[0].Accepted != 1 || body.Arms[0].Tokens != 120 {
		t.Fatalf("arms = %+v", body.Arms)
	}
}
