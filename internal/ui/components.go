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
{{end}}`
