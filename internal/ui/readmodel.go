package ui

import "github.com/tcs76321/athanor/internal/readmodel"

// read returns the typed read path over the store. It is cheap to construct;
// callers that need several reads on one request can keep the value local.
func (u *UI) read() *readmodel.Model { return readmodel.New(u.deps.Store) }
