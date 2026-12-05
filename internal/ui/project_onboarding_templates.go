package ui

const projectOnboardingBody = `
<h1>{{.Project.Name}} <span class="pill">{{.Project.OnRamp}}</span></h1>
<p class="sub">{{.Project.Goal}}</p>
<div class="actions">
  <a class="btn secondary" href="/ui/projects/{{.Project.ID}}">Back to project</a>
</div>
{{if .Requested}}<div class="notice">Access request queued in the Inbox. The host stays unused until the allowlist is updated in config.yaml.</div>{{end}}

{{if eq .Stage "intent"}}
  <div class="grid onboard-grid">
    <aside class="onboard-rail">
      <div class="eyebrow">Project intake</div>
      <div class="stepper">
        <div class="step current"><span class="num">1</span><span><span class="t">Goal</span><span class="d">One sentence, plus optional limits</span></span></div>
        {{if eq .Project.OnRamp "explore"}}
        <div class="step"><span class="num">2</span><span><span class="t">Directions</span><span class="d">Choose one approach</span></span></div>
        {{end}}
        <div class="step"><span class="num">{{if eq .Project.OnRamp "explore"}}3{{else}}2{{end}}</span><span><span class="t">Plan</span><span class="d">Approve and start</span></span></div>
      </div>
      <p class="muted">{{if eq .Project.OnRamp "explore"}}This goal is ambiguous enough to explore. Athanor will propose a small portfolio of directions; you choose one.{{else}}This goal is precise enough to plan directly. Athanor will draft one plan for you to approve.{{end}}</p>
      {{if .ModelIssue}}
      <div class="notice bad small" id="model-issue">
        {{.ModelIssue}}
        <a href="{{.ModelSetupURL}}">Set up models</a>
      </div>
      {{end}}
      <div class="rail-note">
        <b>What happens next</b>
        <p class="muted">{{if eq .Project.OnRamp "explore"}}Athanor proposes a few directions, you choose one, then you approve a plan. Nothing starts before approval.{{else}}Athanor drafts one concrete plan. Nothing starts before you approve it.{{end}}</p>
      </div>
    </aside>

    <section class="onboard-main">
      <div class="card intake-card">
        <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding" data-submit-once>
          <div class="form-section">
            <label for="goal">Goal</label>
            <textarea id="goal" name="goal" rows="4" required data-refine-field="project.goal">{{.Project.Goal}}</textarea>
            <div class="field-help">One sentence is enough. Refine it if you want a sharper outcome.</div>
          </div>

          <details class="form-section" {{if or .Project.Boundaries .Project.Sources .Project.RepositoryPath}}open{{end}}>
            <summary>Add limits, sources, or a repository (optional)</summary>
            <div class="form-section">
              <label for="name">Name <input id="name" name="name" value="{{.Project.Name}}" placeholder="derived from the goal"></label>
              <label for="repository_path">Repository path (optional) <input id="repository_path" name="repository_path" value="{{.Project.RepositoryPath}}" placeholder="/absolute/path/to/repo"></label>
              <div class="field-help">Core Pod: the repository must be visible inside the Core. The installer mounts <code>~/athanor/repos</code> at the same host path.</div>
            </div>

            <div class="form-section">
              {{template "list-editor" .LimitsEditor}}
            </div>

            <div class="form-section">
              {{template "sources-editor" .SourcesEditor}}
            </div>
          </details>

          <div class="form-section">
            <label for="onramp">Path</label>
            <select id="onramp" name="onramp">
              <option value="" {{if eq .Project.OnRamp ""}}selected{{end}}>Infer from the goal ({{.Project.OnRamp}})</option>
              <option value="direct" {{if eq .Project.OnRamp "direct"}}selected{{end}}>Direct plan — I know what to build</option>
              <option value="explore" {{if eq .Project.OnRamp "explore"}}selected{{end}}>Explore directions — help me choose</option>
            </select>
          </div>

          <div class="actions form-actions">
            <button type="submit" name="action" value="save_intent" class="secondary" data-busy-label="Saving…">Save</button>
            {{if eq .Project.OnRamp "explore"}}
            <button type="submit" name="action" value="discover" class="primary" data-busy-label="Starting directions…" {{if not .ModelReady}}disabled aria-describedby="model-issue"{{end}}>Generate directions</button>
            {{else}}
            <button type="submit" name="action" value="save_and_plan" class="primary" data-busy-label="Drafting the plan…" {{if not .ModelReady}}disabled aria-describedby="model-issue"{{end}}>Draft the plan</button>
            {{end}}
          </div>
        </form>
        {{if .ActionError}}<div class="notice bad">{{.ActionError}}</div>{{end}}
        {{if .State.DirectionError}}<div class="notice bad">{{.State.DirectionError}}</div>{{end}}
        {{if .State.PlanError}}<div class="notice bad">{{.State.PlanError}}</div>{{end}}
      </div>
    </section>
  </div>
{{else if eq .Stage "directions"}}
  <div class="card" data-live-card="intake" data-live-interval="2000">
    <div class="eyebrow">Directions in progress</div>
    <h2>Athanor is exploring directions inside your goal.</h2>
    <p class="muted">One bounded model pass. The result is saved when it finishes.</p>
    {{with .State.DirectionRun}}
    <dl class="kv">
      <dt>stage</dt><dd><code>{{.Stage}}</code> — {{.Detail}}</dd>
      <dt>model</dt><dd><code>{{.Model}}</code></dd>
      <dt>response</dt><dd>{{.ResponseBytes}} chars received{{if .Options}} · {{.Options}} options parsed{{end}}</dd>
    </dl>
    {{if .Tail}}<details><summary>Raw model output (last 1200 chars, display only)</summary><pre class="wrap">{{.Tail}}</pre></details>{{end}}
    {{if .Steps}}<details open><summary>What Athanor is doing</summary><ol class="stack">{{range .Steps}}<li><span class="mono">{{ts .At}}</span> <b>{{.Stage}}</b> — {{.Detail}}</li>{{end}}</ol></details>{{end}}
    {{else}}
    <p class="muted">This pass was started before a Core restart, so live progress is unavailable. Its durable status is <b>{{.State.Directions.Status}}</b>.</p>
    {{end}}
    <div class="actions">
      <a class="btn secondary" href="/ui/projects/{{.Project.ID}}/onboarding">Refresh</a>
      <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
        <button class="danger" name="action" value="cancel_discovery">Cancel</button>
      </form>
    </div>
  </div>
{{else if eq .Stage "choose"}}
  <div class="card">
    <h2>{{len .State.Directions.Options}} directions</h2>
    <p class="muted">Pick one lead direction. You may check up to two companions to compose one MVP plan. Directions marked <b>Later bet</b> belong in the backlog, not the first plan.</p>
    {{if .State.DirectionError}}<div class="notice bad">{{.State.DirectionError}}</div>{{end}}
  </div>
  <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding" data-submit-once>
    <input type="hidden" name="mode" value="compose">
    <div class="grid cols-2">
      {{range .State.Directions.Options}}{{if eq .Horizon "initial"}}
      <label class="option direction-card">
        <div class="top"><div><div class="eyebrow">Start here</div><div class="title">{{.Title}}</div></div><input type="checkbox" name="option" value="{{.ID}}" aria-label="Select {{.Title}}"></div>
        <div class="stack">
          <div><b>First slice</b> <span class="muted">{{if .FirstSlice}}{{.FirstSlice}}{{else}}{{.Outcome}}{{end}}</span></div>
          <div><b>Outcome</b> <span class="muted">{{.Outcome}}</span></div>
          <div><b>Method</b> <span class="muted">{{.Method}}</span></div>
          <div><b>Check</b> <span class="muted">{{.Check}}</span></div>
        </div>
        {{if or .Scope .Risks .Assumptions}}
        <details><summary>Details</summary>
          {{if .Scope}}<div class="ev">Scope: {{.Scope}}</div>{{end}}
          {{range .Risks}}<div class="ev">{{.}}</div>{{end}}
          {{range .Assumptions}}<div class="ev">Assumption: {{.}}</div>{{end}}
        </details>
        {{end}}
      </label>
      {{end}}{{end}}
    </div>
    <div class="actions">
      <button class="primary" name="action" value="select_directions">Develop selected direction(s)</button>
    </div>
  </form>
  {{if .State.Backlog}}
  <h2>Queued for later</h2>
  <div class="grid cols-2">
    {{range .State.Backlog}}
    <div class="card muted-card">
      <div class="eyebrow">Later bet</div>
      <div class="title">{{.Title}}</div>
      <p class="muted">{{.FirstSlice}}{{if not .FirstSlice}}{{.Outcome}}{{end}}</p>
    </div>
    {{end}}
  </div>
  {{end}}
  <div class="actions">
    <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
      <button class="secondary" name="action" value="discover">Regenerate directions</button>
    </form>
    <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
      <button class="secondary" name="action" value="save_intent">Back to the goal</button>
    </form>
  </div>
  <h2>Later bets</h2>
  <div class="grid cols-2">
    {{range .State.Directions.Options}}{{if ne .Horizon "initial"}}
    <div class="option direction-card">
      <div class="eyebrow">Later bet</div>
      <div class="title">{{.Title}}</div>
      <p class="muted">{{.FirstSlice}}{{if not .FirstSlice}}{{.Outcome}}{{end}}</p>
      <form method="post" action="/ui/projects/{{$.Project.ID}}/onboarding" class="actions">
        <input type="hidden" name="option" value="{{.ID}}">
        <button class="secondary" name="action" value="queue_direction">Queue for later</button>
      </form>
    </div>
    {{end}}{{end}}
  </div>
{{else if eq .Stage "plan"}}
  {{if .Selected}}
  <div class="card">
    <div class="eyebrow">Selected direction</div>
    <h2>{{.Selected.Title}}</h2>
    <div class="stack">
      <div><b>Outcome</b> <span class="muted">{{.Selected.Outcome}}</span></div>
      <div><b>Method</b> <span class="muted">{{.Selected.Method}}</span></div>
      <div><b>Check</b> <span class="muted">{{.Selected.Check}}</span></div>
    </div>
  </div>
  {{end}}

  {{if .State.PlanRun}}
  {{if eq .State.PlanRun.Status "running"}}
  <div class="card" data-live-card="intake" data-live-interval="3000">
    <div class="eyebrow">Plan in progress</div>
    <h2>{{if eq .Project.OnRamp "direct"}}Drafting one plan.{{else}}Drafting plan candidates.{{end}}</h2>
    <dl class="kv">
      <dt>stage</dt><dd><code>{{.State.PlanRun.Stage}}</code>{{if .State.PlanRun.Detail}} — {{.State.PlanRun.Detail}}{{end}}</dd>
      <dt>model</dt><dd><code>{{if .State.PlanRun.Model}}{{.State.PlanRun.Model}}{{else}}selecting…{{end}}</code></dd>
      <dt>response</dt><dd>{{.State.PlanRun.ResponseBytes}} chars received</dd>
      {{if .State.PlanRun.PlanIndex}}<dt>plan</dt><dd>{{.State.PlanRun.PlanIndex}} of 3 · {{.State.PlanRun.Expanded}} ready</dd>{{end}}
    </dl>
    {{if .State.PlanRun.Steps}}<details open><summary>What Athanor is doing</summary><ol class="stack">{{range .State.PlanRun.Steps}}<li><span class="mono">{{ts .At}}</span> <b>{{.Stage}}</b> — {{.Detail}}</li>{{end}}</ol></details>{{end}}
    {{if .State.PlanRun.Tail}}<details><summary>Raw model output (last 1200 chars, display only)</summary><pre class="wrap">{{.State.PlanRun.Tail}}</pre></details>{{end}}
    <div class="actions">
      <a class="btn secondary" href="/ui/projects/{{.Project.ID}}/onboarding">Refresh</a>
      <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
        <button class="secondary" name="action" value="cancel_planning">Cancel</button>
      </form>
    </div>
  </div>
  {{else if eq .State.PlanRun.Status "failed"}}
  <div class="notice bad">Plan generation failed: {{.State.PlanRun.Error}}</div>
  {{end}}
  {{end}}
  {{if .State.PlanError}}
  <div class="notice bad">Plan generation failed: {{.State.PlanError}}</div>
  {{end}}
  {{if .State.Plan.Tail}}
  <details class="card"><summary>Most recent raw model output (display only)</summary><pre class="wrap">{{.State.Plan.Tail}}</pre></details>
  {{end}}

  {{if .SelectedPlan}}
  {{if gt (len .State.Plan.Candidates) 1}}
  <div class="card">
    <div class="eyebrow">All plans</div>
    <h2>Compare and switch</h2>
    <p class="muted">The other plans stay available. Selecting one opens its editor; it does not discard the others.</p>
    <div class="grid cols-3">
      {{range .State.Plan.Candidates}}
      <div class="option {{if eq .ID $.SelectedPlan.ID}}selected{{end}}">
        <div class="top">
          <div><div class="eyebrow">{{if .Stance}}{{.Stance}}{{else}}Plan{{end}}</div><div class="title">{{.Title}}</div></div>
          <span class="pill {{if eq .Status "ready"}}ok{{else if eq .Status "failed"}}bad{{else}}run{{end}}">{{if .Status}}{{.Status}}{{else}}seed{{end}}</span>
        </div>
        <p class="muted">{{.Summary}}</p>
        <div class="meta"><span class="pill">{{len .Tasks}} tasks</span></div>
        {{if .Error}}<div class="del small">{{.Error}}</div>{{end}}
        {{if eq .Status "ready"}}
        <form method="post" action="/ui/projects/{{$.Project.ID}}/onboarding" class="actions">
          <input type="hidden" name="candidate" value="{{.ID}}">
          <button class="secondary" name="action" value="select_plan">{{if eq .ID $.SelectedPlan.ID}}Editing{{else}}Review this plan{{end}}</button>
        </form>
        {{end}}
      </div>
      {{end}}
    </div>
  </div>
  {{end}}
  <div class="card">
    <div class="eyebrow">Project intent</div>
    <h2>Refine the whole project</h2>
    <p class="muted">These fields feed every plan. Changing the goal, limits, or sources invalidates the current directions and plans, so save first and regenerate after.</p>
    <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
      <label>Goal <textarea name="goal" rows="3" data-refine-field="project.goal">{{.Project.Goal}}</textarea></label>
      <label>Name <input name="name" value="{{.Project.Name}}"></label>
      <label>Repository path <input name="repository_path" value="{{.Project.RepositoryPath}}"></label>
      {{template "list-editor" .LimitsEditor}}
      {{template "sources-editor" .SourcesEditor}}
      <div class="actions"><button class="primary" name="action" value="save_intent" data-confirm="Save the project intent? Directions and plans will be regenerated for the new goal.">Save project intent</button></div>
    </form>
  </div>
  <div class="card">
    <div class="eyebrow">Chosen plan</div>
    <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
      <input type="hidden" name="candidate" value="{{.SelectedPlan.ID}}">
      <label>Plan title
        <input name="plan_title" value="{{.SelectedPlan.Title}}" data-refine-field="plan.title" required>
      </label>
      <label>Plan summary
        <textarea name="plan_summary" rows="2" data-refine-field="plan.summary">{{.SelectedPlan.Summary}}</textarea>
      </label>
      <p class="field-help">Edit the plan directly, then save a revision. Approval uses the last saved revision.</p>
      {{range .PlanTasks}}
      <fieldset class="form-section plan-task">
        <legend>Task</legend>
        <div class="grid cols-2">
          <label>Key <input name="task_key" value="{{.Key}}" placeholder="task-1"></label>
          <label>Capability
            <select name="task_capability">
              {{$selected := .Capability}}
              {{range $.Capabilities}}<option value="{{.}}" {{if eq . $selected}}selected{{end}}>{{.}}</option>{{end}}
            </select>
          </label>
        </div>
        <label>Title <input name="task_title" value="{{.Title}}" data-refine-field="plan.task.title" placeholder="What this task produces"></label>
        <label>Description <textarea name="task_description" rows="2" data-refine-field="plan.task.description">{{.Description}}</textarea></label>
        <label>Acceptance criteria (one per line) <textarea name="task_criteria" rows="2" data-refine-field="plan.task.criteria">{{join .Criteria}}</textarea></label>
        <label>Depends on (comma-separated keys) <input name="task_depends" value="{{join .DependsOn}}" placeholder="task-1"></label>
      </fieldset>
      {{end}}
      <div class="actions">
        <button class="primary" name="action" value="save_revision">Save plan revision</button>
      </div>
    </form>
    <div class="actions">
      <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
        <input type="hidden" name="candidate" value="{{.SelectedPlan.ID}}">
        <button class="primary" name="action" value="approve">Approve plan and start</button>
      </form>
      {{if ne .Project.OnRamp "direct"}}
      <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
        <button class="secondary" name="action" value="generate_plans">Generate three again</button>
      </form>
      {{end}}
    </div>
  </div>

  <div class="card">
    <div class="eyebrow">Athanor plan editor</div>
    <h2>Refine this plan</h2>
    <p class="muted">Ask for a smaller MVP, a missing verification task, a merge of another plan's checks, or a clearer task split. Each turn creates a revision; the previous revisions stay below.</p>
    {{if .PlanMessages}}
    <div class="stack">
      {{range .PlanMessages}}<div class="ev"><b>{{.Role}}</b> <span class="muted">{{.Content}}</span></div>{{end}}
    </div>
    {{end}}
    <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
      <input type="hidden" name="candidate" value="{{.SelectedPlan.ID}}">
      <label>Instruction
        <textarea name="message" rows="3" required placeholder="e.g. Trim this to the smallest verifiable MVP and add a test task."></textarea>
      </label>
      <div class="actions"><button class="primary" name="action" value="plan_chat" data-busy-label="Revising…">Ask Athanor to revise</button></div>
    </form>
    {{if .PlanRevisions}}
    <details><summary>Revision history ({{len .PlanRevisions}})</summary>
      <div class="stack">
      {{range .PlanRevisions}}
        <div class="ev">
          <b>{{if eq .Author "assistant"}}Athanor{{else}}{{.Author}}{{end}}</b>
          <span class="muted">{{.Title}}</span>
          {{if .Instruction}}<div class="muted small">{{.Instruction}}</div>{{end}}
          <form method="post" action="/ui/projects/{{$.Project.ID}}/onboarding">
            <input type="hidden" name="revision" value="{{.ID}}">
            <button class="secondary small" name="action" value="apply_revision">Restore this revision</button>
          </form>
        </div>
      {{end}}
      </div>
    </details>
    {{end}}
  </div>
  {{else if .State.Plan.Candidates}}
  <h2>{{if eq .Project.OnRamp "direct"}}The plan{{else}}Plans{{end}}</h2>
  <p class="muted">Choose the plan you want to execute. A plan is usable only after its expansion finishes.</p>
  <div class="grid {{if eq .Project.OnRamp "direct"}}cols-2{{else}}cols-3{{end}}">
    {{range .State.Plan.Candidates}}
    <div class="option">
      <div class="top">
        <div><div class="eyebrow">{{if .Stance}}{{.Stance}}{{else}}Plan{{end}}</div><div class="title">{{.Title}}</div></div>
        <span class="pill {{if eq .Status "ready"}}ok{{else if eq .Status "failed"}}bad{{else}}run{{end}}">{{if .Status}}{{.Status}}{{else}}seed{{end}}</span>
      </div>
      <p class="muted">{{.Summary}}</p>
      <div class="meta"><span class="pill">{{len .Tasks}} tasks</span></div>
      <div class="stack">{{range .Tasks}}<div class="ev"><b>{{.Title}}</b>{{if .Capability}} <span class="muted">· {{.Capability}}</span>{{end}}</div>{{end}}</div>
      {{if .Error}}<div class="del small">{{.Error}}</div>{{end}}
      {{if eq .Status "ready"}}
      <form method="post" action="/ui/projects/{{$.Project.ID}}/onboarding" class="actions">
        <input type="hidden" name="candidate" value="{{.ID}}">
        <button class="primary" name="action" value="select_plan">Review this plan</button>
      </form>
      {{end}}
    </div>
    {{end}}
  </div>
  <div class="actions">
    <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
      <button class="secondary" name="action" value="generate_plans">{{if eq .Project.OnRamp "direct"}}Generate again{{else}}Generate three again{{end}}</button>
    </form>
  </div>
  {{else}}
  <div class="card">
    <div class="eyebrow">Plan</div>
    <h2>{{if eq .Project.OnRamp "direct"}}Draft one plan.{{else}}Draft the plans.{{end}}</h2>
    <p class="muted">{{if eq .Project.OnRamp "direct"}}One concrete plan, one approval. No work starts until you approve it.{{else}}Three plans across the stances; you choose before work starts.{{end}}</p>
    <div class="actions">
      <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
        {{if eq .Project.OnRamp "direct"}}<input type="hidden" name="mode" value="single">{{end}}
        <button class="primary" name="action" value="generate_plans">{{if eq .Project.OnRamp "direct"}}Draft the plan{{else}}Generate three plans{{end}}</button>
      </form>
      {{if .PlanPreview}}
      <form method="post" action="/ui/projects/{{.Project.ID}}/onboarding">
        <input type="hidden" name="candidate" value="deterministic">
        <button class="secondary" name="action" value="approve">Approve the simple plan</button>
      </form>
      {{end}}
    </div>
    {{if .PlanPreview}}<details><summary>Simple plan preview</summary><div class="prose">{{markdown .PlanPreview}}</div></details>{{end}}
  </div>
  {{end}}
{{else}}
  <div class="card">
    <div class="eyebrow">Approved</div>
    <h2>Work has started.</h2>
    <p class="muted">The plan created a dependency-ordered set of tasks. Watch the first job, or return to the project to see the graph.</p>
    <div class="actions">
      <a class="btn primary" href="/ui/projects/{{.Project.ID}}">Open project</a>
    </div>
  </div>
{{end}}
`
