package ui

// listEditorView is the data for the shared list editor. Every value is a
// discrete row; the blank draft row is the no-JS add path.
type listEditorView struct {
	Name        string
	Label       string
	Help        string
	Placeholder string
	RefineField string
	Values      []string
	Max         int
}

// sourceEditorView is the URL-row editor. Statuses are computed server-side
// from the global allowlist and active project grants.
type sourceEditorView struct {
	ProjectID string
	Sources   []sourceStatus
}

func limitsEditor(raw string) listEditorView {
	values := splitCriteria(raw)
	return listEditorView{
		Name:        "limits",
		Label:       "Limits",
		Help:        "Hard constraints only. Each limit must be concrete and possible to honor.",
		Placeholder: "Add a limit, e.g. “No external publishing without review”",
		RefineField: "project.limit",
		Values:      values,
		Max:         20,
	}
}

// componentDefs is prepended to every rendered body. Keeping the shared
// partials here means a page can invoke them without duplicating markup.
const componentDefs = `{{define "list-editor"}}
<fieldset class="list-editor" data-list-editor data-list-name="{{.Name}}" data-refine-field="{{.RefineField}}" data-max="{{.Max}}">
  <legend>{{.Label}}</legend>
  {{if .Help}}<p class="field-help">{{.Help}}</p>{{end}}
  <div class="list-rows" data-list-rows>
    {{range .Values}}
    <div class="list-row">
      <input type="text" name="{{$.Name}}" value="{{.}}" data-refine-field="{{$.RefineField}}" aria-label="{{$.Label}} item">
      <button type="button" class="icon-btn" data-list-delete aria-label="Remove {{$.Label}} item">×</button>
    </div>
    {{end}}
  </div>
  <div class="list-add">
    <input type="text" name="{{.Name}}" data-list-draft placeholder="{{.Placeholder}}" aria-label="New {{.Label}} item">
    <button type="button" class="secondary" data-list-check>Check &amp; add</button>
    <button type="button" class="secondary" data-list-add-anyway hidden>Add without check</button>
  </div>
  <div class="list-status" data-list-status aria-live="polite"></div>
</fieldset>
{{end}}
{{define "sources-editor"}}
<fieldset class="list-editor" data-source-editor data-project="{{.ProjectID}}">
  <legend>Sources Athanor may read</legend>
  <p class="field-help">One URL per row. Only http and https are accepted. A valid URL that is not allowed stays visible and can request access.</p>
  <div class="list-rows" data-source-rows>
    {{range .Sources}}
    <div class="list-row source-row">
      <input type="text" name="sources" value="{{.URL}}" aria-label="Source URL">
      <span class="pill {{if not .Valid}}bad{{else if .Allowed}}ok{{else}}warn{{end}}">{{if not .Valid}}invalid{{else if .Allowed}}allowed{{else}}needs access{{end}}</span>
      {{if and .Valid (not .Allowed) $.ProjectID}}
      <button type="submit" class="small secondary" formaction="/ui/projects/{{$.ProjectID}}/access" name="source" value="{{.URL}}">Request access</button>
      {{end}}
      <button type="button" class="icon-btn" data-source-delete aria-label="Remove source">×</button>
      {{if .AllowedBy}}<span class="muted small">{{.AllowedBy}}{{if .ExpiresAt}} · until {{.ExpiresAt}}{{end}}</span>{{end}}
      {{if .Error}}<span class="muted small">{{.Error}}</span>{{end}}
    </div>
    {{end}}
  </div>
  <div class="list-add">
    <input type="text" data-source-draft placeholder="https://example.com/feed" aria-label="New source URL">
    <button type="button" class="secondary" data-source-add>Check &amp; add</button>
  </div>
  <div class="list-status" data-source-status aria-live="polite"></div>
</fieldset>
{{end}}`
