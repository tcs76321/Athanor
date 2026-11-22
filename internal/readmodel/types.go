package readmodel

// Run is one row of the global run history.
type Run struct {
	ID, ProjectID, ProjectName, TaskID, TaskTitle, State string
	Attempt                                              int
	Started, Finished, Created                           string
}

// Action is one persisted tool action for a job trace.
type Action struct {
	Seq                                                int
	Tool, Status, RequestJSON, ResponseJSON, CreatedAt string
}

// Alarm is one persisted alarm row.
type Alarm struct {
	ID, Category, Level, Message, Status, CreatedAt string
}

// FailedJob is one recently failed job row.
type FailedJob struct {
	ID, ProjectID, UpdatedAt string
}

// Decision is one HITL request row for the runtime inspector.
type Decision struct {
	ID, Type, Severity, Status, JobID, CreatedAt, Payload string
}

// Quarantine is one quarantined-file row.
type Quarantine struct {
	Relpath, Reason, Pipeline, IngestedAt string
	Size                                  int
}

// State is one system_state key/value row.
type State struct {
	Key, Value string
}

// Daydream is one daydream log row.
type Daydream struct {
	ID, Action, Persona, StartedAt, FinishedAt   string
	Chunks, TokensSaved, Dormant                 int
	ArtifactsJSON, CorrectionsJSON, InsightsJSON string
}

// Compacted is one compacted-memory row. Content is populated by Get.
type Compacted struct {
	ID, Kind, ProfileType, Persona, ProjectID, JobID, CreatedAt string
	SourceBytes, CompactedBytes                                 int
	Content                                                     string
}

// Chunk is one context-chunk row. Content is populated by Get.
type Chunk struct {
	ID, SourceRelpath, Kind, ProjectID, CreatedAt string
	LineStart, LineEnd, Bytes                     int
	Content                                       []byte
}

// Dormant is one dormant-index row.
type Dormant struct {
	ChunkID, Summary, Status, CreatedAt string
}

// Embedding is one memory-embedding row.
type Embedding struct {
	OwnerID, SourceKind, Model, ProjectID, JobID, CreatedAt string
	Dim                                                     int
}

// Source is one indexed-source row.
type Source struct {
	ProjectID, Relpath, Lang, Status, IndexedAt string
	Size, Chunks                                int
}

// Active is one active-chunk pointer row.
type Active struct {
	ScopeID, ChunkID, UpdatedAt string
}

// LatestJob is the newest job for a project.
type LatestJob struct {
	ID, State string
	Found     bool
}

// MemoryCounts is the memory inspector's header summary.
type MemoryCounts struct {
	Compacted, Chunks, Dormant, Embeddings int
}

// RuntimeCounts is the runtime inspector's header summary.
type RuntimeCounts struct {
	Jobs, Events, Artifacts, Corrections, Outcomes, State, Quarantined int
}

// SearchHit is one entity match. The UI owns URL construction.
type SearchHit struct {
	Kind, ID, Label, Detail, ProjectID string
}
