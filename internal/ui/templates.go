package ui

// Server-rendered page bodies. Each is parsed together with document() at
// request time (small pages; the cost is negligible and avoids an embed
// step). html/template auto-escapes every interpolated value.

// document wraps a server-rendered body in the shared page shell. The page
// title is NOT folded into the template source: it is interpolated as
// {{.Title}} data so html/template escapes it. Folding a dynamic title (e.g.
// a project name the LLM generated) into the source would (a) inject it
// unescaped into <title>, and (b) let a name containing "{{" panic
// template.Must or evaluate as an action — both closed by keeping it in data.
func document(body string) string {
	return componentDefs + `<!doctype html>
<html lang="en" data-theme="{{.Theme}}" data-base-theme="{{.Theme}}" data-density="{{.Density}}"><head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} — Athanor</title>
<link rel="stylesheet" href="/ui/assets/app.css">
{{if .Canvas}}<link rel="stylesheet" href="/ui/assets/canvas.css">
<script src="/ui/assets/canvas.js" defer></script>{{end}}
<script src="/ui/assets/htmx.min.js" defer></script>
<script src="/ui/assets/app.js" defer></script>
</head>
<body>
{{if .Bare}}` + body + `{{else}}
<a class="skip" href="#main">Skip to content</a>
<div class="app">
  <aside class="rail">
    <a class="brand" href="/ui">
      <span class="brand-name">Athanor<span class="ember">.</span></span>
      <span class="brand-tag">the alchemical LLM furnace</span>
    </a>
    <nav aria-label="Work">
      <a href="/ui"><svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M3 11.5 12 4l9 7.5"/><path d="M5.5 10v9h13v-9"/></svg>Dashboard</a>
      <a href="/ui/chat"><svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M4 5h16v11H8l-4 3z"/></svg>Chat</a>
      <a href="/ui/workshop">Workshop</a>
      <a href="/ui/notifications"><svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M4 5h16v12H7l-3 3z"/></svg>Inbox <span class="badge" id="alert-count" hidden></span></a>
      <a href="/ui/projects"><svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M3 6h7l2 2h9v11H3z"/></svg>Projects</a>
      <a href="/ui/artifacts"><svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M5 3h10l4 4v14H5z"/><path d="M15 3v5h4"/></svg>Library</a>
      <a href="/ui/reviews">Reviews <span class="badge" id="review-count" hidden></span></a>
      <a href="/ui/jobs">Runs</a>
    </nav>
    <div class="group-label">Insights</div>
    <nav aria-label="Insights">
      <a href="/ui/digest">Digest</a>
      <a href="/ui/statistics">Statistics</a>
      <a href="/ui/memory">Memory</a>
      <a href="/ui/events?category=network">Network</a>
      <a href="/ui/events?category=security">Security</a>
      <a href="/ui/daydream">Daydream</a>
    </nav>
    <div class="group-label">System</div>
    <nav aria-label="System">
      <a href="/ui/setup">Setup</a>
      <a href="/ui/recipes">Recipes</a>
      <a href="/ui/runtime">Runtime</a>
      <a href="/ui/events">Events</a>
      <a href="/ui/corrections">Corrections</a>
      <a href="/ui/settings">Settings</a>
      <a href="/ui/sitemap">Sitemap</a>
    </nav>
    <div class="spacer"></div>
    <div class="rail-foot">
      {{if .Runtime}}<span><span class="dot"></span>{{.Runtime}}</span>{{end}}
      {{if .Version}}<span>{{.Version}}</span>{{end}}
    </div>
  </aside>
  <div class="work">
    <div class="topbar">
      <div class="crumbs"><a href="/ui">Athanor</a><span class="sep">/</span><span>{{.Title}}</span></div>
      <div class="status-strip" aria-label="System status">
        <span class="pill {{if .StatusFrozen}}bad{{else}}ok{{end}}">{{if .StatusFrozen}}Frozen{{else}}Live{{end}}</span>
        <span class="pill">{{.StatusActive}} active</span>
        <a class="pill {{if .StatusWaiting}}warn{{end}}" href="/ui/notifications">{{.StatusWaiting}} waiting</a>
      </div>
      <form class="search" method="get" action="/ui/search" role="search">
        <input type="search" name="q" placeholder="Search projects, artifacts, jobs…  (⌘K)" aria-label="Search" value="{{.Query}}">
      </form>
      <div class="top-actions">
        <button type="button" class="btn secondary small" data-palette-open>⌘K</button>
        <a class="btn primary small" href="/ui/projects/new">+ New project</a>
      </div>
    </div>
    {{if .DevRuntime}}<div class="banner">Development runtime: this is the unsupported host process. The supported runtime is the Core Pod — run <code>sh scripts/install.sh</code> for the real setup, or continue here for development.</div>{{end}}
    {{if .RestartRequired}}<div class="banner bad">Configuration saved — restart required: {{.RestartRequired}}. Run <code>{{.RestartHint}}</code> to load it; this process keeps the old values until then.</div>{{end}}
    <main id="main">` + body + `</main>
  </div>
</div>
<div class="palette" id="palette" role="dialog" aria-modal="true" aria-label="Command palette" aria-hidden="true">
  <div class="palette-box">
    <input id="palette-input" type="search" placeholder="Search or jump to…" autocomplete="off"
           role="combobox" aria-controls="palette-results" aria-expanded="true" aria-autocomplete="list" aria-label="Search or jump to">
    <div class="palette-results" id="palette-results" role="listbox" aria-label="Results"></div>
  </div>
</div>
<dialog id="confirm" class="dialog">
  <form method="dialog">
    <h2>Please confirm</h2>
    <p id="confirm-message" class="muted"></p>
    <div class="actions">
      <button value="cancel" class="secondary">Cancel</button>
      <button value="ok" class="danger">Confirm</button>
    </div>
  </form>
</dialog>
{{end}}
</body></html>`
}

// themeNames is the closed set of themes the Settings page may select. The
// CSS defines every one; an unknown value falls back to monokai.
var themeNames = []struct{ ID, Label string }{
	{"monokai", "Monokai (default)"},
	{"ember", "Ember Paper (warm light)"},
	{"monokai-light", "Monokai Light"},
	{"nord", "Nord"},
	{"solarized-light", "Solarized Light"},
	{"contrast", "High Contrast"},
}

func themeLabel(id string) string {
	for _, t := range themeNames {
		if t.ID == id {
			return t.Label
		}
	}
	return themeNames[0].Label
}

func validTheme(id string) bool {
	for _, t := range themeNames {
		if t.ID == id {
			return true
		}
	}
	return false
}

const reviewsBody = `
<h1>Review queue</h1>
<p class="sub">Accepted work with no human review. The queue is blinded: kind and project, no model or content.</p>
{{if .Queue}}
<div class="grid">
{{range .Queue}}
  <div class="card">
    <div><span class="pill">{{.Artifact.Kind}}</span> <span class="muted">v{{.Artifact.Version}}</span></div>
    <h3><a href="/ui/artifacts/{{.Artifact.ID}}">Review this {{.Artifact.Kind}}</a></h3>
    <div class="muted">{{.ProjectName}}</div>
    <div class="muted">{{.Artifact.CreatedAt | when}}</div>
  </div>
{{end}}
</div>
{{else}}<div class="empty">Nothing to review. Accepted artifacts appear here until a human rates them.</div>{{end}}

<h2>Recent reviews</h2>
{{if .Recent}}
<table><thead><tr><th>When</th><th>Artifact</th><th>Score</th><th>Accepted</th><th>Note</th></tr></thead><tbody>
{{range .Recent}}<tr>
  <td class="muted">{{.CreatedAt | when}}</td>
  <td><a href="/ui/artifacts/{{.ArtifactID}}" class="mono">{{.ArtifactID | short}}</a></td>
  <td>{{printf "%.2f" .Score}}</td>
  <td>{{if .Accepted}}<span class="pill ok">yes</span>{{else}}<span class="pill bad">no</span>{{end}}</td>
  <td class="muted">{{.Note}}</td>
</tr>{{end}}
</tbody></table>
{{else}}<div class="empty">No reviews recorded yet.</div>{{end}}
`

const recipesUnavailableBody = `
<h1>Recipes</h1>
<div class="empty">The recipe ledger is not wired on this daemon.</div>
`

const recipesBody = `
<h1>Recipes</h1>
<p class="sub">Capability recipes are pinned OCI images with a typed manifest. The engine validates, the model advises, and you record separate build and use consents. Nothing here installs a recipe.</p>
<div class="actions">
  <a class="btn secondary small" href="/ui/recipes">All</a>
  <a class="btn secondary small" href="/ui/recipes?status=proposed">Proposed</a>
  <a class="btn secondary small" href="/ui/recipes?status=built">Built</a>
  <a class="btn secondary small" href="/ui/recipes?status=approved">Approved</a>
  <a class="btn secondary small" href="/ui/recipes?status=revoked">Revoked</a>
</div>
{{if .Recipes}}
<table>
  <thead><tr><th>Recipe</th><th>Technology</th><th>Status</th><th>Digest</th><th>Updated</th></tr></thead>
  <tbody>
  {{range .Recipes}}
    <tr>
      <td><a class="mono" href="/ui/recipes/{{.ID}}/{{.Version}}">{{.ID}}@{{.Version}}</a></td>
      <td>{{.Technology}}</td>
      <td><span class="pill">{{.Status}}</span></td>
      <td class="mono wrap">{{if .Digest}}{{.Digest}}{{else}}—{{end}}</td>
      <td class="muted">{{.UpdatedAt | when}}</td>
    </tr>
  {{end}}
  </tbody>
</table>
{{else}}<div class="empty">No recipe versions recorded yet. A proposal is created by the forge pipeline or the <code>athanor recipe propose</code> CLI.</div>{{end}}
`

const recipeBody = `
<h1>{{.Recipe.ID}}@{{.Recipe.Version}}</h1>
<p class="sub">{{.Recipe.Technology}} · <span class="pill">{{.Recipe.Status}}</span>{{if .Recipe.Digest}} · <span class="mono">{{.Recipe.Digest}}</span>{{end}}</p>
{{if .ActionError}}<div class="banner bad">{{.ActionError}}</div>{{end}}
<div class="actions">
  {{if eq .Recipe.Status "proposed"}}
  <form method="post" action="/ui/recipes/{{.Recipe.ID}}/{{.Recipe.Version}}/decision">
    <input type="hidden" name="stage" value="build">
    <input type="hidden" name="decision" value="approved">
    <input type="hidden" name="scope" value="global">
    <button class="primary" data-confirm="Approve building this recipe in the forge? This runs the declared install method in an isolated builder. It does not make the recipe available to projects yet.">Approve build</button>
  </form>
  {{end}}
  {{if eq .Recipe.Status "built"}}
  <form method="post" action="/ui/recipes/{{.Recipe.ID}}/{{.Recipe.Version}}/decision">
    <input type="hidden" name="stage" value="use">
    <input type="hidden" name="decision" value="approved">
    <input type="hidden" name="scope" value="global">
    <button class="primary" data-confirm="Make this built recipe available to projects? The SBOM and digest are recorded; this is the final use consent.">Approve use</button>
  </form>
  {{end}}
  {{if or (eq .Recipe.Status "proposed") (eq .Recipe.Status "built") (eq .Recipe.Status "build_approved")}}
  <form method="post" action="/ui/recipes/{{.Recipe.ID}}/{{.Recipe.Version}}/decision">
    <input type="hidden" name="stage" value="build">
    <input type="hidden" name="decision" value="rejected">
    <input type="hidden" name="scope" value="global">
    <input type="hidden" name="note" value="rejected from the Recipes page">
    <button class="secondary" data-confirm="Reject this recipe version? It will not be built or used.">Reject</button>
  </form>
  {{end}}
  {{if eq .Recipe.Status "approved"}}
  <form method="post" action="/ui/recipes/{{.Recipe.ID}}/{{.Recipe.Version}}/pin" class="inline-form">
    <input type="text" name="project_id" placeholder="Project id" required>
    <button class="primary" data-confirm="Pin this approved recipe to the project? Its next Job Pod uses the pinned image.">Pin to project</button>
  </form>
  {{end}}
  {{if or (eq .Recipe.Status "approved") (eq .Recipe.Status "built") (eq .Recipe.Status "build_approved")}}
  <form method="post" action="/ui/recipes/{{.Recipe.ID}}/{{.Recipe.Version}}/revoke" class="inline-form">
    <input type="text" name="reason" placeholder="Revoke reason" required>
    <button class="danger" data-confirm="Revoke this recipe version? New jobs using it are blocked.">Revoke</button>
  </form>
  {{end}}
</div>

<div class="grid cols-2">
  <div class="card">
    <h2>Manifest</h2>
    <pre class="mono wrap">{{tojson .Recipe.Manifest}}</pre>
  </div>
  <div class="card">
    <h2>Model review (advisory)</h2>
    <pre class="mono wrap">{{.Recipe.ReviewJSON}}</pre>
    <p class="muted small">The model advises; the engine gate and your consent decide. Evidence <span class="mono">{{.Recipe.EvidenceHash}}</span> · review <span class="mono">{{.Recipe.ReviewHash}}</span>.</p>
  </div>
</div>

<div class="card">
  <h2>Forge plan</h2>
  {{if .PlanError}}<div class="banner bad">{{.PlanError}}</div>{{else}}<pre class="mono wrap">{{.Plan.Containerfile}}</pre>{{end}}
  <p class="muted small">This is the generated Containerfile. It is not executed by the current binary; the forge builder is wired separately.</p>
</div>

<details class="card">
  <summary>Evidence bundle</summary>
  <pre class="mono wrap">{{.Recipe.EvidenceJSON}}</pre>
</details>

<h2>Consent history</h2>
{{if .Consents}}
<table>
  <thead><tr><th>When</th><th>Stage</th><th>Decision</th><th>Scope</th><th>Note</th></tr></thead>
  <tbody>
  {{range .Consents}}
    <tr><td class="muted">{{.At | when}}</td><td>{{.Stage}}</td><td>{{.Decision}}</td><td>{{.Scope}}{{if .ProjectID}} · {{.ProjectID}}{{end}}</td><td class="muted">{{.Note}}</td></tr>
  {{end}}
  </tbody>
</table>
{{else}}<div class="muted">No consent recorded yet.</div>{{end}}

<h2>Audit trail</h2>
{{if .Events}}
<table>
  <thead><tr><th>When</th><th>Event</th><th>Data</th></tr></thead>
  <tbody>
  {{range .Events}}
    <tr><td class="muted">{{.CreatedAt | when}}</td><td>{{.Event}}</td><td class="mono wrap">{{.DataJSON}}</td></tr>
  {{end}}
  </tbody>
</table>
{{else}}<div class="muted">No events recorded yet.</div>{{end}}
`

const chatUnavailableBody = `
<h1>Chat</h1>
<div class="empty">Chat is not wired on this daemon. Configure a model and restart the Core.</div>
`

const chatBody = `
<h1>{{if .Workshop}}Workshop{{else}}Chat{{if .ProjectChat}} — {{.Project.Name}}{{end}}{{end}}</h1>
<p class="sub">
  {{if .ProjectChat}}Project-scoped conversation. The engine routes each message and retrieves the evidence; the model writes the answer.
  {{else if .Workshop}}Limited-write global surface. The engine routes each message; <code>/new &lt;goal&gt;</code> creates a project from an explicit command. The model writes prose only.
  {{else}}Global read-only conversation across every project. The engine routes each message and retrieves the evidence; the model writes the answer.{{end}}
  The model cannot act.
</p>
{{if .ActionError}}<div class="banner bad">{{.ActionError}}</div>{{end}}
<div class="chat-layout">
  <section class="chat-thread" aria-label="Conversation">
    {{if .Conversation.ID}}
      <div class="muted">Thread: {{.Conversation.Title}} · {{.Conversation.CreatedAt | when}}</div>
    {{end}}
    {{if .Messages}}
      {{range .Messages}}
        <article class="chat-message {{.Role}}">
          <div class="chat-role">{{if eq .Role "assistant"}}Athanor{{else}}{{.Role}}{{end}}{{if .Intent}} <span class="muted">· {{.Intent}}</span>{{end}}</div>
          <div class="prose">{{markdown .Content}}</div>
          {{if .Sources}}
          <details class="chat-sources">
            <summary>{{len .Sources}} source{{if ne (len .Sources) 1}}s{{end}}</summary>
            <ul>
              {{range .Sources}}<li><span class="pill">{{.Kind}}</span> <span class="mono">{{.SourceID}}</span> {{.Label}}{{if .Ref}} <span class="muted">· {{.Ref}}</span>{{end}}</li>{{end}}
            </ul>
          </details>
          {{end}}
        </article>
      {{end}}
    {{else}}
      <div class="empty">
        Ask about {{if .ProjectChat}}this project{{else}}your projects, runs, and artifacts{{end}}.
        Try “What is this project trying to do?” or “What is the status?”
      </div>
    {{end}}
    <form class="chat-composer" method="post" action="{{if .ProjectChat}}/ui/projects/{{.Project.ID}}/chat{{else if .Workshop}}/ui/workshop{{else}}/ui/chat{{end}}">
      <input type="hidden" name="conversation_id" value="{{.Conversation.ID}}">
      <label for="chat-message" class="muted">Message</label>
      <textarea id="chat-message" name="message" rows="3" placeholder="{{if .ProjectChat}}Ask about this project, or use /read, /search, /run &lt;goal&gt;, /status, /artifact…{{else if .Workshop}}Create a project with /new &lt;goal&gt;, or ask across projects…{{else}}Ask across projects, or use /status, /jobs, /job, /artifact…{{end}}" required></textarea>
      <div class="actions">
        <button type="submit" class="primary">Send</button>
        {{if .ProjectChat}}<a class="btn secondary small" href="/ui/projects/{{.Project.ID}}">Back to project</a>{{end}}
      </div>
    </form>
  </section>
  <aside class="chat-side" aria-label="Chat context">
    <h2>Help</h2>
    <div class="prose">{{markdown .Help}}</div>
    <h2>Threads</h2>
    {{if .Threads}}
      <ul class="chat-threads">
      {{range .Threads}}
        <li><a href="{{if $.ProjectChat}}/ui/projects/{{$.Project.ID}}/chat{{else if $.Workshop}}/ui/workshop{{else}}/ui/chat{{end}}?conversation={{.ID}}">{{if .Title}}{{.Title}}{{else}}Untitled{{end}}</a>
        <span class="muted">{{.UpdatedAt | when}}</span></li>
      {{end}}
      </ul>
    {{else}}<div class="muted">No threads yet.</div>{{end}}
  </aside>
</div>
`

const notificationsBody = `
<h1>Notifications</h1>
<p class="sub">What needs you, in one place. Desktop notifications are opt-in and stay local.</p>
<div class="actions">
  <button id="enable-notifications">Enable desktop notifications</button>
  <span id="notify-status" class="muted"></span>
</div>
<div class="grid">
  <a class="card stat" href="/ui"><div class="n">{{.Counts.Pending}}</div><div class="l">{{plural .Counts.Pending "pending approval" "pending approvals"}}</div></a>
  <a class="card stat" href="/ui/reviews"><div class="n">{{.Counts.Reviews}}</div><div class="l">{{plural .Counts.Reviews "artifact" "artifacts"}} to review</div></a>
  <a class="card stat" href="#alarms"><div class="n">{{.Counts.Alarms}}</div><div class="l">{{plural .Counts.Alarms "active alarm" "active alarms"}}</div></a>
  <a class="card stat" href="#failures"><div class="n">{{.Counts.Failures}}</div><div class="l">{{plural .Counts.Failures "failed job" "failed jobs"}} (24h)</div></a>
</div>

<h2>Pending approvals</h2>
{{if .Pending}}<div class="card">{{range .Pending}}<div class="ev"><a href="/ui">{{.}}</a></div>{{end}}
<div class="actions"><a class="btn" href="/ui">Decide on the dashboard</a></div></div>
{{else}}<div class="empty">Nothing waiting for approval.</div>{{end}}

<h2>Review queue</h2>
{{if .Reviews}}<div class="card">{{range .Reviews}}<div class="ev">{{.}}</div>{{end}}
<div class="actions"><a class="btn" href="/ui/reviews">Open review queue</a></div></div>
{{else}}<div class="empty">No accepted work waiting for a review.</div>{{end}}

<h2 id="alarms">Active alarms</h2>
{{if .Alarms}}
<table><thead><tr><th>Level</th><th>Category</th><th>Message</th><th>When</th><th></th></tr></thead><tbody>
{{range .Alarms}}<tr>
  <td><span class="pill {{if eq .Level "critical"}}bad{{else if eq .Level "alert"}}warn{{end}}">{{.Level}}</span></td>
  <td>{{.Category}}</td><td>{{.Message}}</td><td class="muted">{{.CreatedAt | when}}</td>
  <td>{{if $.CanResolveAlarms}}<form method="post" action="/ui/alarms/{{.ID}}/resolve"><button class="small secondary">Resolve</button></form>{{end}}</td>
</tr>{{end}}
</tbody></table>
{{else}}<div class="empty">No active alarms.</div>{{end}}

<h2 id="failures">Failed jobs (24h)</h2>
{{if .Failures}}
<table><thead><tr><th>Job</th><th>Project</th><th>When</th></tr></thead><tbody>
{{range .Failures}}<tr>
  <td><a href="/ui/jobs/{{.ID}}/trace" class="mono">{{.ID | short}}</a></td>
  <td><a href="/ui/projects/{{.ProjectID}}">{{.ProjectID | short}}</a></td>
  <td class="muted">{{.UpdatedAt | when}}</td>
</tr>{{end}}
</tbody></table>
{{else}}<div class="empty">No failed jobs in the last 24 hours.</div>{{end}}
`

const errorBody = `
<h1>Something went wrong</h1>
<div class="card">
  <p class="del">{{.Error}}</p>
  <p class="muted">The Core is still running. Some multi-step actions can commit earlier steps before a later one fails; check the project or run history before retrying, and open the event log if the cause is not clear.</p>
  <div class="actions">
    <a class="btn" href="/ui">Back to dashboard</a>
    <a class="btn secondary" href="/ui/events?level=error">Recent errors</a>
    <button type="button" class="secondary" data-back>Go back</button>
  </div>
</div>
`

const dashboardBody = `
{{if .OnboardingPending}}<div class="notice">Machine setup is not finished. The first-run wizard checks the environment, models, and preferences. <a href="/ui/welcome">Finish setup</a></div>{{end}}
<div class="hero card">
  <div>
    <div class="eyebrow">{{if .Frozen}}Frozen{{else}}Workshop{{end}}</div>
    <h1>{{if .Active}}Athanor is working.{{else}}Ready for the next thing.{{end}}</h1>
    <p class="lede">{{if .Active}}Watch the current work, or start the next project. Nothing external happens without your approval.{{else}}A project is a goal, its limits, and the work that follows. Athanor can explore directions first, then plan and execute with your approval.{{end}}</p>
  </div>
  <div class="actions">
    <a class="btn primary" href="/ui/projects/new">+ New project</a>
    <a class="btn secondary" href="/ui/artifacts">Library</a>
  </div>
</div>

{{if .Operator}}
<div class="card mode-card">
  <div class="row row-middle">
    <div>
      <div class="eyebrow">Household mode</div>
      <h2>{{.Operator.Mode}} {{if .Operator.Auto}}<span class="pill">auto</span>{{else}}<span class="pill">{{.Operator.Requested}}</span>{{end}}</h2>
      <p class="muted">{{.Operator.Reason}}{{if .Operator.HoldActive}} · until {{.Operator.HoldUntil | when}}{{end}}</p>
    </div>
    <div class="meta">
      <span class="pill">{{.Operator.Concurrency}} job{{if ne .Operator.Concurrency 1}}s{{end}}</span>
      <span class="pill">CPU {{printf "%.0f" (mul .Operator.CPUQuota 100)}}%</span>
      {{if .Operator.Daydream}}<span class="pill ok">daydream on</span>{{else}}<span class="pill">daydream off</span>{{end}}
    </div>
  </div>
  <div class="actions">
    <form method="post" action="/ui/mode"><button name="action" value="deep" class="secondary">Deep</button></form>
    <form method="post" action="/ui/mode"><button name="action" value="full" class="secondary">Full</button></form>
    <form method="post" action="/ui/mode"><button name="action" value="lite" class="secondary">Lite</button></form>
    <form method="post" action="/ui/mode"><button name="action" value="auto" class="secondary">Auto</button></form>
    {{if eq (printf "%s" .Operator.Mode) "stopped"}}
    <form method="post" action="/ui/mode"><button name="action" value="resume" class="primary">Resume</button></form>
    {{else}}
    <form method="post" action="/ui/mode"><button name="action" value="stop" class="danger" data-confirm="Stop Athanor now? Active work pauses, Job Pods stop, and models unload. Resume is explicit.">Stop Athanor</button></form>
    {{end}}
    <form method="post" action="/ui/mode"><input type="hidden" name="duration" value="30m"><button name="action" value="use" class="secondary">Use computer 30m</button></form>
    <form method="post" action="/ui/mode"><input type="hidden" name="duration" value="1h"><button name="action" value="use" class="secondary">1h</button></form>
  </div>
  <p class="muted small">Deep commits to unattended work. Full allows work and daydreaming when nothing better is queued. Lite is user work only and CPU-capped. Stopped cleans up and waits for an explicit resume.</p>
</div>
{{end}}

<h2>System health
  <span class="pill {{if eq .HealthStatus "ok"}}ok{{else if eq .HealthStatus "warn"}}warn{{else}}bad{{end}}">{{.HealthStatus}}</span>
</h2>
<div class="grid cols-4 tight">
  {{range .Health}}
  <div class="card stat">
    <div class="row row-middle"><span class="l">{{.Name}}</span><span class="pill {{if eq .Status "ok"}}ok{{else if eq .Status "warn"}}warn{{else}}bad{{end}}">{{.Status}}</span></div>
    <div class="muted small">{{.Detail}}</div>
  </div>
  {{end}}
</div>

<div class="split">
  <div>
    <h2>Projects</h2>
    {{if .Projects}}
    <div class="grid cols-2">
      {{range .Projects}}
      <div class="card card-hover project-card">
        <div class="eyebrow">{{join .Project.Capabilities}}</div>
        <h3><a href="/ui/projects/{{.Project.ID}}">{{.Project.Name}}</a></h3>
        <p class="muted">{{.Project.Goal}}</p>
        <div class="meta">
          <span class="pill {{priorityClass .Project.Priority}}">{{priorityLabel .Project.Priority}}</span>
          <span class="pill">{{.Onboarding}}</span>
          {{if .LastState}}<span class="pill {{stateClass .LastState}}">{{.LastState}}</span>{{end}}
          <span class="faint">{{.ArtifactCount}} artifact{{if ne .ArtifactCount 1}}s{{end}} · {{.TaskCount}} task{{if ne .TaskCount 1}}s{{end}}</span>
        </div>
        <div class="actions">
          <a class="btn small" href="/ui/projects/{{.Project.ID}}/onboarding">Onboarding</a>
          {{if .LastJobID}}<a class="btn small secondary" href="/ui/jobs/{{.LastJobID}}">Latest run</a>{{end}}
        </div>
      </div>
      {{end}}
    </div>
    {{else}}<div class="empty"><strong>No projects yet.</strong><br><a href="/ui/projects/new">Create the first one</a> and Athanor will ask what it needs to know.</div>{{end}}

    <h2>Work in progress</h2>
    {{if .Active}}
    <div class="card flush"><div class="table-wrap">
    <table><thead><tr><th>Run</th><th>Project</th><th>Phase</th><th></th></tr></thead><tbody>
    {{range .Active}}<tr>
      <td><a href="/ui/jobs/{{.ID}}" class="mono">{{.ID | short}}</a></td>
      <td><a href="/ui/projects/{{.ProjectID}}">{{index $.ProjectNames .ProjectID}}</a></td>
      <td><span class="pill {{stateClass .State}}" id="phase-{{.ID}}">{{.State}}</span></td>
      <td><a href="/ui/jobs/{{.ID}}">watch</a></td>
    </tr>{{end}}
    </tbody></table></div></div>
    {{else}}<div class="empty">No job is running.</div>{{end}}

    <h2>Recently finished work</h2>
    {{if .Terminal}}
    <div class="card flush"><div class="table-wrap">
    <table><thead><tr><th>Run</th><th>Project</th><th>State</th><th>Finished</th></tr></thead><tbody>
    {{range .Terminal}}<tr>
      <td><a href="/ui/jobs/{{.ID}}" class="mono">{{.ID | short}}</a></td>
      <td><a href="/ui/projects/{{.ProjectID}}">{{index $.ProjectNames .ProjectID}}</a></td>
      <td><span class="pill {{stateClass .State}}">{{.State}}</span></td>
      <td class="muted">{{if .FinishedAt}}{{.FinishedAt | when}}{{end}}</td>
    </tr>{{end}}
    </tbody></table></div></div>
    {{else}}<div class="empty">Nothing finished yet.</div>{{end}}
  </div>

  <aside>
    <h2>Needs you</h2>
    {{if .Pending}}
    <div class="card">
    {{range .Pending}}
    <form method="post" action="/ui/approvals/{{.ID}}" class="ev approval-card">
      <div class="row row-middle">
        <b>{{hitlLabel .Type}}</b>
        <span class="pill {{if eq .Severity "critical"}}bad{{else if eq .Severity "high"}}warn{{end}}">{{.Severity}}</span>
        {{if .ExpiresAt}}<span class="pill warn right">{{expiresIn .ExpiresAt}}</span>{{end}}
      </div>
      {{if .JobID}}<div class="muted small">job <a href="/ui/jobs/{{.JobID}}" class="mono">{{.JobID | short}}</a></div>{{end}}
      {{if .ProjectID}}<div class="muted small">project <a href="/ui/projects/{{.ProjectID}}">{{.ProjectID | short}}</a></div>{{end}}
      {{$fields := hitlFields .PayloadJSON}}
      {{if $fields}}
      <dl class="kv hitl-fields">
        {{range $fields}}<dt>{{.Key}}</dt><dd class="wrap">{{.Value}}</dd>{{end}}
      </dl>
      {{end}}
      <div class="actions">
        <button name="action" value="approve">Approve</button>
        <button name="action" value="reject" class="secondary">Reject</button>
        <button name="action" value="defer" class="secondary">Defer 1h</button>
        <input type="text" name="note" placeholder="note (optional)" class="grow" data-refine-field="job.note">
      </div>
    </form>
    {{end}}
    </div>
    {{end}}
    {{if .ReviewCount}}
    <div class="card">
      <b>{{.ReviewCount}} accepted {{plural .ReviewCount "artifact" "artifacts"}} waiting for a review.</b>
      <p class="muted">The queue is blinded: kind and project only.</p>
      <div class="actions"><a class="btn small" href="/ui/reviews">Open review queue</a></div>
    </div>
    {{end}}
    {{if and (not .Pending) (not .ReviewCount)}}<div class="empty">Nothing needs you right now.</div>{{end}}

    <h2>Today</h2>
    <p class="muted">Last 24 hours</p>
    <div class="grid cols-2 tight">
      <div class="card stat"><div class="n">{{.Digest.JobsCompleted}}</div><div class="l">jobs completed</div></div>
      <div class="card stat"><div class="n">{{.Digest.JobsFailed}}</div><div class="l">jobs failed</div></div>
      <div class="card stat"><div class="n">{{.Digest.Artifacts.Accepted}}</div><div class="l">artifacts accepted</div></div>
      <div class="card stat"><div class="n">{{.Digest.Tokens}}</div><div class="l">tokens spent</div></div>
    </div>
    <div class="card">
      <div class="row row-middle">
        <span class="pill {{if .Frozen}}bad{{else}}ok{{end}}">{{if .Frozen}}Frozen{{else}}Not frozen{{end}}</span>
        <span class="pill {{if .Active}}run{{end}}">{{len .Active}} active</span>
        <span class="muted right">{{len .Projects}} projects</span>
      </div>
    </div>

    {{if .Digest.Failures}}
    <h2>Failures worth a look</h2>
    <div class="card">
      {{range .Digest.Failures}}<div class="ev"><a href="/ui/jobs/{{.JobID}}" class="mono">{{.JobID | short}}</a> — {{.Reason}}</div>{{end}}
    </div>
    {{end}}

    <h2>Recently accepted</h2>
    {{if .RecentArtifacts}}
    <div class="card">
      {{range .RecentArtifacts}}<div class="ev"><a href="/ui/artifacts/{{.ID}}">{{.Kind}} v{{.Version}}</a> <span class="muted">· {{index $.ProjectNames .ProjectID}}</span></div>{{end}}
    </div>
    {{else}}<div class="empty">No accepted artifacts yet.</div>{{end}}
  </aside>
</div>
`

const projectsBody = `
<h1>Projects</h1>
<p class="sub">Each project is one goal, its criteria, and the work history behind it.</p>
<div class="actions"><a class="btn" href="/ui/projects/new">+ New project</a></div>
{{if .Projects}}
<table><thead><tr><th>Name</th><th>Capabilities</th><th>Status</th><th>Priority</th><th>Goal</th><th>Created</th></tr></thead><tbody>
{{range .Projects}}<tr>
  <td><a href="/ui/projects/{{.ID}}">{{.Name}}</a></td>
  <td><span class="pill">{{join .Capabilities}}</span></td>
  <td><span class="pill">{{.Status}}</span></td>
  <td><span class="pill {{priorityClass .Priority}}">{{priorityLabel .Priority}}</span></td>
  <td class="muted">{{.Goal}}</td>
  <td class="muted">{{.CreatedAt | when}}</td>
</tr>{{end}}
</tbody></table>
{{else}}<div class="empty">No projects yet. <a href="/ui/projects/new">Create the first one.</a></div>{{end}}
`

const newProjectBody = `
<h1>New project</h1>
<p class="sub">A project starts with one required field: the goal. Athanor infers what it can produce and how to verify it from the goal and any repository you add.</p>
<div class="actions"><a class="btn secondary" href="/ui/projects">All projects</a></div>
{{if .Error}}<div class="card"><p class="del">{{.Error}}</p></div>{{end}}
<div class="card">
<form method="post" action="/ui/projects">
  <label>Goal <textarea name="goal" rows="3" minlength="3" maxlength="500" required data-refine-field="project.goal" autofocus>{{.Goal}}</textarea></label>
  <div class="field-help">One sentence is enough. Athanor will infer whether to plan directly or explore directions, then ask for limits only if you have them.</div>
  <details {{if or .Name .RepositoryPath .Boundaries .Sources}}open{{end}}>
    <summary>Add a name, repository, limits, or sources (optional)</summary>
    <label>Name <input name="name" value="{{.Name}}" placeholder="derived from the goal"></label>
    <label>Repository path <input name="repository_path" value="{{.RepositoryPath}}" placeholder="/absolute/path/to/repo"></label>
    <div class="field-help">Core Pod: the repository must be visible inside the Core. The installer mounts <code>~/athanor/repos</code> at the same host path.</div>
    {{template "list-editor" .LimitsEditor}}
    {{template "sources-editor" .SourcesEditor}}
  </details>
  <label>Path
    <select name="onramp">
      <option value="" {{if eq .OnRamp ""}}selected{{end}}>Infer from the goal</option>
      <option value="direct" {{if eq .OnRamp "direct"}}selected{{end}}>Direct plan — I know what to build</option>
      <option value="explore" {{if eq .OnRamp "explore"}}selected{{end}}>Explore directions — help me choose</option>
    </select>
  </label>
  <div class="actions">
    <button class="primary">Create project</button>
  </div>
</form>
</div>
<p class="muted">Work starts only after you approve a plan. A repository-backed project is indexed once before the first job. Priority is edited later in project settings.</p>
<p class="muted">Prefer to describe the goal in a conversation? <a href="/ui/new">Use the guided conversation</a>.</p>
`

const projectBody = `
<h1>{{.Project.Name}} <span class="pill">{{join .Project.Capabilities}}</span></h1>
<p class="sub">{{.Project.Goal}}</p>
<div class="actions">
  <a class="btn primary" href="/ui/projects/{{.Project.ID}}/chat">Chat</a>
  <a class="btn secondary" href="/ui/projects/{{.Project.ID}}/workbench">Workbench</a>
  <a class="btn secondary" href="/ui/projects/{{.Project.ID}}/canvas">Canvas</a>
  <a class="btn secondary" href="/ui/projects/{{.Project.ID}}/cycles/new">New cycle</a>
  <a class="btn" href="/ui/projects/{{.Project.ID}}/onboarding">Onboarding / explore</a>
  {{if .Project.RepositoryPath}}<form method="post" action="/ui/projects/{{.Project.ID}}/setup" class="inline-form"><button class="secondary" data-confirm="Install this project's dependencies in the isolated setup pod? This requires an approved task contract.">Prepare environment</button></form>{{end}}
  <a class="btn secondary" href="#submit-goal">Submit a goal</a>
  {{if .Contract}}<a class="btn secondary" href="/ui/contracts/{{.Contract.ID}}">Contract · {{len .Contract.PendingScopes}} pending</a>{{else}}<a class="btn secondary" href="/ui/contracts">No contract</a>{{end}}
  {{if and .Project.RepositoryPath .CanPush}}
  <form method="post" action="/ui/projects/{{.Project.ID}}/push">
    <button class="secondary" data-confirm="Request a push of the agent branch? This only files a HITL request; nothing leaves the machine until you approve it in the Inbox.">Request push</button>
  </form>
  {{end}}
  <a class="btn secondary" href="/ui/projects">All projects</a>
</div>
{{if .PushRequested}}<div class="notice">Push request queued in the Inbox. Nothing is pushed until you approve it there.</div>{{end}}

{{if .Scheduled}}
<h2 id="scheduled">Scheduled cycles</h2>
<div class="card">
  <table>
    <thead><tr><th>Template</th><th>Schedule</th><th>Timezone</th><th>Next run</th><th>State</th><th></th></tr></thead>
    <tbody>
    {{range .Scheduled}}
      <tr>
        <td class="mono">{{.TemplateID}}</td>
        <td class="mono">{{if .Spec}}{{.Spec}}{{else}}manual{{end}}</td>
        <td class="mono muted">{{.Timezone}}</td>
        <td class="mono muted">{{if .NextRunAt}}{{.NextRunAt}}{{else}}—{{end}}</td>
        <td><span class="pill">{{if .Enabled}}enabled{{else}}paused{{end}}</span></td>
        <td>
          <form method="post" action="/ui/projects/{{$.Project.ID}}/triggers/{{.ID}}/toggle">
            <button class="secondary small">{{if .Enabled}}Pause{{else}}Enable{{end}}</button>
          </form>
        </td>
      </tr>
    {{end}}
    </tbody>
  </table>
  <p class="muted small">A scheduled cycle starts on its own. Pause it here; no new run starts until you enable it again.</p>
</div>
{{end}}

<div class="tabs" role="tablist">
  <a href="#overview" aria-current="page">Overview</a>
  <a href="#work">Work</a>
  <a href="#artifacts">Artifacts</a>
  <a href="#corrections">Corrections</a>
  <a href="#settings">Settings</a>
</div>

<h2 id="overview">Overview</h2>
<div class="card">
  <div class="grid">
    <div><div class="l muted">Status</div><div><span class="pill">{{.Project.Status}}</span></div></div>
    <div><div class="l muted">Priority</div><div><span class="pill {{priorityClass .Project.Priority}}">{{priorityLabel .Project.Priority}}</span></div></div>
    <div><div class="l muted">Capabilities</div><div>{{join .Project.Capabilities}}</div></div>
    <div><div class="l muted">Repository</div><div class="mono wrap">{{if .Project.RepositoryPath}}{{.Project.RepositoryPath}}{{else}}—{{end}}</div></div>
    <div><div class="l muted">Verification</div><div class="mono wrap">{{if .Project.TestCommand}}{{.Project.TestCommand}}{{else}}No test command detected; the judge decides{{end}}</div></div>
    <div><div class="l muted">Recipe</div><div>{{if .PinnedRecipe}}<a class="mono" href="/ui/recipes/{{.PinnedRecipe.RecipeID}}/{{.PinnedRecipe.Version}}">{{.PinnedRecipe.RecipeID}}@{{.PinnedRecipe.Version}}</a>{{else}}Base pod{{end}}</div></div>
    <div><div class="l muted">Created</div><div>{{.Project.CreatedAt | when}}</div></div>
  </div>
</div>

{{if .Project.RepositoryPath}}
<div class="card" {{if and .IndexRun (not .IndexRun.Done)}}data-live-card="index" data-live-interval="3000"{{end}}>
  <div class="row row-middle">
    <div>
      <div class="eyebrow">Repository index</div>
      {{if .IndexRun}}
        <p class="muted">{{if .IndexRun.Done}}{{if eq .IndexRun.Status "failed"}}The last index pass failed.{{else}}The last index pass finished.{{end}}{{else}}Indexing the repository now; this runs in the background and feeds the Dormant Index.{{end}}
        {{if .IndexRun.Error}}<span class="del">{{.IndexRun.Error}}</span>{{end}}</p>
      {{else}}
        <p class="muted">No index pass has run in this session. Indexing gives code jobs ranked repository context before their first call.</p>
      {{end}}
    </div>
    <span class="pill {{if and .IndexRun (eq .IndexRun.Status "failed")}}bad{{else if and .IndexRun .IndexRun.Done}}ok{{else if .IndexRun}}run{{end}}">{{if .IndexRun}}{{.IndexRun.Status}}{{else}}not indexed{{end}}</span>
  </div>
  {{if .HasIndexer}}<div class="actions"><form method="post" action="/ui/projects/{{.Project.ID}}/index"><button class="secondary small">{{if .IndexRun}}Re-index repository{{else}}Index repository{{end}}</button></form></div>{{end}}
</div>
{{end}}

<h2 id="work">Work</h2>
{{range .Work}}
<div class="card">
  <h3>{{if .Task.Title}}{{.Task.Title}}{{else}}{{.Task.Description}}{{end}}
    <span class="pill">{{.Task.Status}}</span></h3>
  {{if .Task.Criteria}}<p class="muted">Criteria: {{join .Task.Criteria}}</p>{{end}}
  {{if .Task.DependsOn}}<p class="muted">Depends on: {{range .Task.DependsOn}}<span class="pill mono">{{short .}}</span> {{end}}</p>{{end}}
  {{if eq .Task.Status "blocked"}}
  <form method="post" action="/ui/tasks/{{.Task.ID}}/reset" class="actions">
    <button class="secondary small" data-confirm="Reset this blocked task and its blocked dependents to pending?">Reset blocked task</button>
  </form>
  {{end}}
  {{if .Jobs}}
  <table><thead><tr><th>Job</th><th>State</th><th>Attempt</th><th>Started</th></tr></thead><tbody>
  {{range .Jobs}}<tr>
    <td><a href="/ui/jobs/{{.ID}}" class="mono">{{.ID | short}}</a></td>
    <td><span class="pill {{stateClass .State}}">{{.State}}</span></td>
    <td>{{.Attempt}}</td>
    <td class="muted">{{if .StartedAt}}{{.StartedAt | when}}{{end}}</td>
  </tr>{{end}}
  </tbody></table>
  {{if gt .TotalJobs (len .Jobs)}}<p class="muted">Showing the latest {{len .Jobs}} of {{.TotalJobs}} runs. Open <a href="/ui/jobs?project={{.Task.ProjectID}}">Runs</a> for the full history.</p>{{end}}
  {{else}}<p class="muted">No job yet. Approve the plan or submit a goal.</p>{{end}}
</div>
{{else}}<div class="empty">No tasks yet.</div>{{end}}

<h2 id="submit-goal">Submit a goal</h2>
<div class="card">
<form method="post" action="/ui/projects/{{.Project.ID}}/goals">
  <label>goal <textarea name="goal" rows="3" minlength="3" maxlength="500" required data-refine-field="goal.submit"></textarea></label>
  <label>acceptance criteria (one per line) <textarea name="criteria" rows="3" data-refine-field="goal.criteria"></textarea></label>
  <button>Submit goal</button>
</form>
</div>

<h2 id="artifacts">Artifacts</h2>
<div class="actions">
  {{if eq .ArtifactFilter "deliverables"}}<a class="btn secondary small" href="?artifacts=all">Show candidate and rejected output</a>
  {{else}}<a class="btn secondary small" href="?artifacts=deliverables">Show accepted deliverables</a>{{end}}
</div>
{{if .Artifacts}}
<table><thead><tr><th>Kind</th><th>Version</th><th>Status</th><th>Commit</th><th></th></tr></thead><tbody>
{{range .Artifacts}}<tr>
  <td><a href="/ui/artifacts/{{.ID}}">{{.Kind}}</a></td>
  <td><a href="/ui/artifacts/{{.ID}}">v{{.Version}}</a></td>
  <td><span class="pill {{stateClass .Status}}">{{.Status}}</span></td>
  <td class="mono muted">{{.GitCommit | short}}</td>
  <td>{{if .SupersedesID}}<a href="/ui/artifacts/{{.ID}}/diff">diff</a>{{end}}</td>
</tr>{{end}}
</tbody></table>
{{if gt .ArtifactsTotal (len .Artifacts)}}<p class="muted">Showing the latest {{len .Artifacts}} of {{.ArtifactsTotal}} artifacts.</p>{{end}}
{{else}}<div class="empty">No artifacts yet.</div>{{end}}

<h2 id="corrections">Corrections</h2>
{{if .Corrections}}
<table><thead><tr><th>Category</th><th>Severity</th><th>Scope</th><th>Status</th><th>Rule</th></tr></thead><tbody>
{{range .Corrections}}<tr><td>{{.Category}}</td><td>{{.Severity}}</td><td>{{.Scope}}</td><td>{{.Status}}</td><td class="muted">{{.DerivedRule}}</td></tr>
{{end}}
</tbody></table>
{{if gt .CorrectionsTotal (len .Corrections)}}<p class="muted">Showing the latest {{len .Corrections}} of {{.CorrectionsTotal}} corrections.</p>{{end}}
{{else}}<div class="empty">No corrections for this project.</div>{{end}}

<h2>Reject / correct an artifact</h2>
<div class="card">
<form method="post" action="/ui/projects/{{.Project.ID}}/corrections">
  <label>artifact <select name="artifact_id" required>
    <option value="">Choose an artifact</option>
    {{range .Artifacts}}<option value="{{.ID}}">{{.Kind}} v{{.Version}} — {{.Status}}</option>{{end}}
  </select></label>
  <div class="row">
    <label>category <select name="category" required>
      <option value="architecture">architecture</option><option value="style">style</option>
      <option value="testing">testing</option><option value="security">security</option>
      <option value="performance">performance</option><option value="tooling">tooling</option>
      <option value="documentation">documentation</option><option value="other">other</option></select></label>
    <label>severity <select name="severity" required>
      <option value="low">low</option><option value="medium" selected>medium</option>
      <option value="high">high</option><option value="critical">critical</option></select></label>
    <label>scope <select name="scope" required>
      <option value="project" selected>project</option><option value="global">global</option></select></label>
  </div>
  <label>reason <input name="reason" required data-refine-field="correction.reason"></label>
  <label>desired behavior <input name="desired_behavior" required data-refine-field="correction.desired"></label>
  <input type="hidden" name="source" value="user_rejection">
  <button>Record rejection</button>
</form>
</div>

<h2 id="settings">Project settings</h2>
<div class="card">
  <dl class="kv">
    <dt>status</dt><dd><span class="pill">{{.Project.Status}}</span></dd>
    <dt>capabilities</dt><dd>{{join .Project.Capabilities}}</dd>
    <dt>on-ramp</dt><dd>{{.Project.OnRamp}}</dd>
    <dt>repository</dt><dd class="mono wrap">{{if .Project.RepositoryPath}}{{.Project.RepositoryPath}}{{else}}—{{end}}</dd>
    <dt>verification</dt><dd class="mono wrap">{{if .Project.TestCommand}}{{.Project.TestCommand}}{{else}}No test command detected; the judge decides{{end}}</dd>
    <dt>created</dt><dd>{{.Project.CreatedAt | when}}</dd>
  </dl>
  <form method="post" action="/ui/projects/{{.Project.ID}}/intent">
    <div class="grid cols-2">
      <label>Name <input name="name" value="{{.Project.Name}}"></label>
      <label>Repository path <input name="repository_path" value="{{.Project.RepositoryPath}}" placeholder="/absolute/path/to/repo"></label>
    </div>
    <label>Goal <textarea name="goal" rows="3" data-refine-field="project.goal">{{.Project.Goal}}</textarea></label>
    {{template "list-editor" .LimitsEditor}}
    {{template "sources-editor" .SourcesEditor}}
    <div class="actions"><button class="primary">Save project intent</button></div>
  </form>
  <form method="post" action="/ui/projects/{{.Project.ID}}/priority">
    <label>Priority
      <select name="priority">
        <option value="critical" {{if eq .Project.Priority "critical"}}selected{{end}}>Critical (one project at a time)</option>
        <option value="high" {{if eq .Project.Priority "high"}}selected{{end}}>High</option>
        <option value="medium" {{if eq .Project.Priority "medium"}}selected{{end}}>Medium</option>
        <option value="low" {{if eq .Project.Priority "low"}}selected{{end}}>Low</option>
      </select>
    </label>
    <div class="field-help">Priority orders projects on the dashboard and project list. Setting a new Critical project demotes the previous Critical project to High. It does not preempt an already running job.</div>
    <div class="actions"><button class="secondary">Save priority</button></div>
  </form>
  <p class="muted">Verification is inferred from the repository. These advanced overrides are stored on the project, not in <code>config.yaml</code>.</p>
  <form method="post" action="/ui/projects/{{.Project.ID}}/execution">
    <div class="grid cols-2">
      <label>Test command <input name="test_command" value="{{.Project.Execution.TestCommand}}" placeholder="detected from the repository"></label>
      <label>Build command <input name="build_command" value="{{.Project.Execution.BuildCommand}}" placeholder="optional"></label>
      <label>Linters (one per line) <textarea name="linters" rows="2">{{join .Project.Execution.Linters}}</textarea></label>
      <label>Fixture path <input name="fixture_path" value="{{.Project.Execution.FixturePath}}" placeholder="optional starter tree"></label>
      <label>Fixture root <input name="fixture_root" value="{{.Project.Execution.FixtureRoot}}" placeholder="defaults to the repository"></label>
    </div>
    <label>Data schema (JSON Schema) <textarea name="data_schema" rows="4" class="mono">{{.Project.Execution.DataSchema}}</textarea></label>
    <label>Declared text/document checks (JSON) <textarea name="checks_json" rows="4" class="mono">{{if .Project.Execution.Checks}}{{tojson .Project.Execution.Checks}}{{end}}</textarea></label>
    <div class="actions"><button class="primary">Save execution configuration</button></div>
  </form>
  <div class="actions">
    <a class="btn secondary" href="/ui/runtime">Inspect runtime</a>
    <a class="btn secondary" href="/ui/projects/{{.Project.ID}}/onboarding">Edit onboarding</a>
  </div>
</div>
`

const correctionsBody = `
<h1>Corrections</h1>
<p class="sub">Prescriptive lessons captured from rejections and failures. Active rows are ranked into future prompts.</p>
{{if .Corrections}}
<div class="card">
<table><thead><tr><th>Category</th><th>Severity</th><th>Scope</th><th>Status</th><th>Applied</th><th>Rule</th><th></th></tr></thead><tbody>
{{range .Corrections}}<tr>
<td>{{.Category}}</td><td><span class="pill {{if eq .Severity "critical"}}bad{{else if eq .Severity "high"}}warn{{end}}">{{.Severity}}</span></td>
<td>{{.Scope}}</td><td>{{.Status}}</td><td>{{.AppliedCount}}</td>
<td class="muted">{{.DerivedRule}}</td>
<td>
<form method="post" action="/ui/corrections/{{.ID}}">
<button name="status" value="muted" class="secondary">Mute</button>
<button name="status" value="active">Promote</button>
<input name="severity" placeholder="severity" class="w-90">
<input name="derived_rule" placeholder="rule" class="w-160">
<button name="edit" value="1" class="secondary">Edit</button>
</form>
</td></tr>
{{end}}
</tbody></table>
</div>
{{else}}<div class="empty">No active corrections. Reject an artifact from its project page to record one.</div>{{end}}
`

const watchBody = `
<div class="page-head">
  <div>
    <div class="eyebrow">Job · {{.ProjectName}}</div>
    <h1>{{.Job.State}} <span class="mono faint">{{.Job.ID | short}}</span></h1>
    <p class="sub">Task <span class="mono">{{.Job.TaskID | short}}</span>{{if .Job.PausedFrom}} · paused from {{.Job.PausedFrom}}{{end}}{{if .Job.AwaitingFrom}} · awaiting from {{.Job.AwaitingFrom}}{{end}}</p>
  </div>
  <div class="page-actions">
    <span class="pill {{if eq .Job.State "failed"}}bad{{else if eq .Job.State "completed"}}ok{{else}}run{{end}}">{{.Job.State}}</span>
    <span id="stream-state" class="pill">connecting…</span>
  </div>
</div>

{{if .Failure}}
<div class="card failure-card">
  <div class="row row-middle">
    <div>
      <div class="eyebrow">This run did not finish</div>
      <h2>{{if eq .FailureEvent "job_cancelled"}}Cancelled{{else}}Failed{{end}}</h2>
    </div>
    <span class="pill bad">{{.FailureEvent}}</span>
  </div>
  <p class="del wrap">{{.Failure}}</p>
  <p class="muted">The event log below keeps the full record. Retry creates a fresh run for the same task; reset a blocked task from the project page if its dependents are stuck.</p>
  <div class="actions">
    {{if .Job.State.Terminal}}<form method="post" action="/ui/jobs/{{.Job.ID}}/control"><button name="action" value="retry">Retry this task</button></form>{{end}}
    <a class="btn secondary" href="/ui/jobs/{{.Job.ID}}/trace">Open the full trace</a>
    <a class="btn secondary" href="/ui/projects/{{.Job.ProjectID}}#work">Project work</a>
  </div>
</div>
{{end}}

<div class="card">
  <div class="eyebrow">Phase</div>
  <div class="phase-track">
    {{range $i, $p := .Phases}}
    <span class="phase-node {{if lt $i $.PhaseIndex}}done{{end}} {{if eq (printf "%s" $p) $.Phase}}current{{end}}">{{$p}}</span>
    {{end}}
  </div>
  {{if .LastEvent}}<p class="muted">Last event: {{.LastEvent}}</p>{{end}}
  <div class="actions">
  <form method="post" action="/ui/jobs/{{.Job.ID}}/control">
    {{if eq .Job.State "paused"}}<button name="action" value="resume">Resume</button>
    {{else if .CanPause}}<button name="action" value="pause" class="secondary">Pause</button>{{end}}
    {{if not .Job.State.Terminal}}<button name="action" value="cancel" class="danger" data-confirm="Cancel this job? The phase stops and the job is recorded as cancelled.">Cancel</button>{{end}}
    {{if .Job.State.Terminal}}<button name="action" value="retry">Retry</button>{{end}}
  </form>
  <a class="btn secondary" href="/ui/jobs/{{.Job.ID}}/trace">Full trace</a>
  </div>
</div>

{{if .Timeline}}
<h2>Phase timeline</h2>
<div class="card flush">
  <div class="table-wrap">
    <table><thead><tr><th>Phase</th><th>Started</th><th>Duration</th><th>Model calls</th><th>Tokens</th></tr></thead><tbody>
    {{range .Timeline}}<tr>
      <td><span class="pill">{{.Phase}}</span></td>
      <td class="muted">{{.Started | ts}}</td>
      <td>{{.Duration}}</td>
      <td>{{.Calls}}</td>
      <td>{{.Tokens}}</td>
    </tr>{{end}}
    </tbody></table>
  </div>
</div>
<p class="muted small">Durations are derived from the transition timestamps; token counts are the recorded call usage. A running phase counts up to now.</p>
{{end}}

<div class="split">
  <div>
    <h2>Candidates and artifacts</h2>
    {{if .Artifacts}}
    <div class="grid cols-2">
      {{range .Artifacts}}
      <div class="card">
        <div class="row row-middle">
          <span class="pill">{{.Kind}}</span>
          <span class="pill {{stateClass .Status}}">{{.Status}}</span>
          <span class="muted right">v{{.Version}}</span>
        </div>
        <div class="actions">
          <a class="btn small" href="/ui/artifacts/{{.ID}}">Open</a>
          {{if .SupersedesID}}<a class="btn small secondary" href="/ui/artifacts/{{.ID}}/diff">Diff</a>{{end}}
        </div>
      </div>
      {{end}}
    </div>
    {{else}}<div class="empty">No candidates yet. They appear as the divergence phase produces them.</div>{{end}}
    {{if gt (len .Artifacts) 1}}
    <div class="card">
      <div class="eyebrow">Compare</div>
      <form method="get" action="/ui/compare" class="row row-middle">
        <select name="a" aria-label="Left artifact">{{range .Artifacts}}<option value="{{.ID}}">{{.Kind}} v{{.Version}} · {{.ID | short}}</option>{{end}}</select>
        <span class="muted">→</span>
        <select name="b" aria-label="Right artifact">{{range .Artifacts}}<option value="{{.ID}}">{{.Kind}} v{{.Version}} · {{.ID | short}}</option>{{end}}</select>
        <button class="secondary">Diff</button>
      </form>
      <p class="muted small">Pick two candidates to see exactly where they diverge.</p>
    </div>
    {{end}}

    <h2>Evaluations</h2>
    {{if .Evaluations}}
    <div class="grid cols-2">
      {{range .Evaluations}}
      <div class="card">
        <div class="row row-middle">
          <span class="pill {{if .PassedTests}}ok{{else}}bad{{end}}">{{if .PassedTests}}passed{{else}}failed{{end}}</span>
          <span class="muted right">score {{printf "%.2f" .Score}} · confidence {{printf "%.2f" .Confidence}}</span>
        </div>
        <div class="mono small">{{.ArtifactID | short}}</div>
        {{if .Summary}}<p class="muted">{{.Summary}}</p>{{end}}
        {{if .MissingCriteria}}<div class="field-help">Missing: {{join .MissingCriteria}}</div>{{end}}
        {{if .FailedTests}}<div class="field-help">Failed tests: {{join .FailedTests}}</div>{{end}}
      </div>
      {{end}}
    </div>
    {{else}}<div class="empty">No evaluation records yet.</div>{{end}}

    <h2>Interruptions</h2>
    <div class="card">
      <form method="post" action="/ui/jobs/{{.Job.ID}}/note">
        <label>note <input name="note" placeholder="injected at the next safe point" data-refine-field="interruption.note"></label>
        <button>Queue note</button>
      </form>
      {{range .Notes}}<div class="ev">{{.Status}}: {{.Text}}</div>{{end}}
    </div>
  </div>

  <div>
    <h2>Live activity</h2>
    <div class="card">
      <div id="events" aria-live="polite">
      {{range .Events}}<div class="ev"><span class="muted">{{.TS | ts}}</span> {{prettyEvent .DataJSON}}</div>
      {{else}}<div class="empty">No events yet.</div>{{end}}
      </div>
    </div>
    <details id="watch" data-job="{{.Job.ID}}" data-last-event="{{.LastEventID}}">
      <summary>Raw model output</summary>
      {{if .Job.State.Terminal}}
      <div class="empty">This job is finished. Live token output is not retained; open the artifact or the full trace.</div>
      {{else}}
      <pre id="tokens"></pre>
      {{end}}
    </details>
  </div>
</div>
`

const artifactBody = `
<h1>Artifact <span class="mono">{{.Artifact.ID | short}}</span></h1>
<p class="sub">
  <span class="pill">{{.Artifact.Kind}}</span> v{{.Artifact.Version}}
  <span class="pill {{stateClass .Artifact.Status}}">{{.Artifact.Status}}</span>
  {{if .Project}}· <a href="/ui/projects/{{.Project.ID}}">{{.Project.Name}}</a>{{end}}
  · job <a href="/ui/jobs/{{.Artifact.JobID}}" class="mono">{{.Artifact.JobID | short}}</a>
</p>
{{if .ExternalDerived}}<div class="notice">External-derived: this artifact used {{.ExternalSources}} fetched source(s). Treat its claims as grounded in those sources; review them before relying on the output.</div>{{end}}
{{if .Candidate}}<div class="notice bad"><b>Candidate, not a deliverable.</b> This is a divergence proposal{{if eq .JobState "failed"}} from a failed job{{end}}. It was never accepted. Open the <a href="/ui/jobs/{{.Artifact.JobID}}/trace">job trace</a> to see the evaluation and the failure.</div>{{end}}
{{if .Rejected}}<div class="notice bad"><b>Rejected, not a deliverable.</b> This artifact was rejected during evaluation. Open the <a href="/ui/jobs/{{.Artifact.JobID}}/trace">job trace</a> for the reason.</div>{{end}}
{{if .FormatNotice}}<div class="notice bad">{{.FormatNotice}}</div>{{end}}
{{if .Failure}}<div class="notice bad"><b>{{if eq .FailureEvent "job_cancelled"}}Job cancelled{{else}}Job failed{{end}}:</b> {{.Failure}}</div>{{end}}
{{if .Exported}}<div class="notice">Export written to the workspace <code>exports/</code> directory.</div>{{end}}
<div class="actions">
  <a class="btn" href="/ui/artifacts/{{.Artifact.ID}}/download" download="{{.DownloadName}}">Download the exact bytes</a>
  {{if .CanExport}}<form method="post" action="/ui/artifacts/{{.Artifact.ID}}/export"><button class="secondary">Export through the airlock</button></form>{{end}}
</div>

<div class="split">
  <div class="card artifact-reader">
    <div class="row row-middle">
      <h2>{{if .Candidate}}Candidate content{{else}}What was built{{end}}</h2>
      <span class="pill right">{{if eq .Mode "code"}}source{{else if eq .Mode "dataset"}}dataset{{else if eq .Mode "config"}}configuration{{else if eq .Mode "media"}}media{{else}}document{{end}}</span>
    </div>
    {{if eq .Mode "prose"}}
      <div class="prose">{{markdown .Content}}</div>
    {{else if eq .Mode "media"}}
      <p class="muted">This is a binary media artifact ({{.Size}} bytes). It is not rendered in the page; download it to open it with a local tool.</p>
      <p class="muted">Media verification is structural only in 0.0.x; the semantic quality is judge-advisory.</p>
    {{else if .Files}}
      {{range .Files}}
      <div class="file-block">
        <div class="file-head">
          <span class="mono">{{.Path}}</span>
          <span class="muted small">{{.Lang}}</span>
          <button type="button" class="small secondary" data-copy-pre>Copy</button>
        </div>
        <div class="code-wrap">
          <div class="gutter" aria-hidden="true">{{.Gutter}}</div>
          <pre><code>{{.HTML}}</code></pre>
        </div>
      </div>
      {{end}}
    {{else}}
      <pre><code>{{.Content}}</code></pre>
    {{end}}
  </div>
  <div>
    {{if or .Candidate .Rejected}}
    <div class="card">
      <h2>Why this exists</h2>
      <p class="muted">The engine stores every candidate and rejected artifact, even when the job fails, so the decision is auditable. This one is diagnostic only. It cannot be accepted, exported, or reviewed from here.</p>
      <div class="actions"><a class="btn secondary" href="/ui/jobs/{{.Artifact.JobID}}/trace">Open the job trace</a></div>
    </div>
    {{else}}
    <div class="card">
      <h2>How to use it</h2>
      {{if .Project}}
        {{if .Branch}}
        <p><b>Branch</b> <code class="wrap">{{.Branch}}</code></p>
        <p><b>Commit</b> <code class="wrap">{{.Artifact.GitCommit}}</code></p>
        <p class="muted">The accepted change was committed on an agent-created branch in an ephemeral worktree. The project's checked-out branch was not touched.</p>
        <div class="actions">
          <button type="button" class="small secondary" data-copy="{{.Branch}}">Copy branch</button>
          <button type="button" class="small secondary" data-copy="{{.Artifact.GitCommit}}">Copy commit</button>
        </div>
        {{else if .Project.RepositoryPath}}
        <p class="muted">This artifact has no recorded commit yet. Accepted code artifacts are committed on <code>athanor/&lt;project&gt;</code> when Git-as-undo runs.</p>
        {{end}}
        {{if .Project.TestCommand}}<p><b>Verification</b> <code class="wrap">{{.Project.TestCommand}}</code></p>
        {{else}}<p class="muted">No test command is configured for this project; acceptance came from declared checks or the advisory judge.</p>{{end}}
        {{if .Project.RepositoryPath}}<p><b>Repository</b> <code class="wrap">{{.Project.RepositoryPath}}</code></p>{{end}}
      {{else}}<p class="muted">Project metadata is unavailable.</p>{{end}}
    </div>
    {{end}}

    <div class="card">
      <h2>What it cost</h2>
      {{if .HasOutcome}}
        <p><b>{{.Outcome.TokenCost}}</b> tokens · {{.Outcome.WallTime}} · {{resultLabel .Outcome.Result}}</p>
        {{if .Outcome.ThinkArm}}<p class="muted">reasoning arm: {{.Outcome.ThinkArm}} · {{.Outcome.ReasoningTokens}} estimated reasoning tokens</p>{{end}}
      {{else}}<p class="muted">No captured outcome for this job.</p>{{end}}
    </div>

    {{if .Evaluations}}
    <div class="card">
      <h2>Evaluation</h2>
      {{range .Evaluations}}
      <div class="ev">
        <div class="row row-middle">
          <span class="pill {{if .PassedTests}}ok{{else}}bad{{end}}">{{if .PassedTests}}passed{{else}}failed{{end}}</span>
          <span class="muted right">score {{printf "%.2f" .Score}}</span>
        </div>
        {{if .Summary}}<p class="muted">{{.Summary}}</p>{{end}}
        {{if .MissingCriteria}}<div class="field-help">Missing: {{join .MissingCriteria}}</div>{{end}}
        {{if .FailedTests}}<div class="field-help">Failed checks: {{join .FailedTests}}</div>{{end}}
      </div>
      {{end}}
    </div>
    {{end}}

    <div class="card">
      <h2>Known issues</h2>
      {{range .Issues}}<div class="ev"><b>{{.Category}}</b> <span class="pill warn">{{.Severity}}</span><br>{{.UserFeedback}}</div>
      {{else}}<p class="muted">None recorded against this artifact.</p>{{end}}
    </div>

    <div class="card">
      <h2>Human review</h2>
      {{if .Reviewable}}
      <form method="post" action="/ui/artifacts/{{.Artifact.ID}}/review">
        <label>score (0–1)
          <input type="number" name="score" min="0" max="1" step="0.05" value="1" required>
        </label>
        <label><input type="checkbox" name="accepted" value="1" checked> accepted</label>
        <label>note
          <input name="note" placeholder="what worked, what is missing" data-refine-field="review.note">
        </label>
        <button>Record review</button>
      </form>
      {{else}}<p class="muted">Only accepted deliverables can be reviewed. This artifact is {{.Artifact.Status}}.</p>{{end}}
      <h3>Previous reviews</h3>
      {{if .Reviews}}
      <table><thead><tr><th>When</th><th>By</th><th>Score</th><th></th></tr></thead><tbody>
      {{range .Reviews}}<tr><td class="muted">{{.CreatedAt}}</td><td>{{.Reviewer}}</td><td>{{printf "%.2f" .Score}}</td>
      <td>{{if .Accepted}}<span class="pill ok">accepted</span>{{else}}<span class="pill bad">rejected</span>{{end}}</td></tr>
      {{if .Note}}<tr><td colspan="4" class="muted">{{.Note}}</td></tr>{{end}}{{end}}
      </tbody></table>
      {{else}}<p class="muted">No reviews yet.</p>{{end}}
      {{if and .Reviews (not .Reviewable)}}<p class="muted small">Legacy review: this artifact was not accepted when the review was recorded. It is excluded from acceptance statistics.</p>{{end}}
    </div>
  </div>
</div>
`

const compareBody = `
<h1>Compare artifacts</h1>
<p class="sub">
  <a href="/ui/artifacts/{{.Left.ID}}">{{.Left.Kind}} v{{.Left.Version}}</a>
  <span class="muted">{{.Left.ID | short}}</span>
  <span class="muted">→</span>
  <a href="/ui/artifacts/{{.Right.ID}}">{{.Right.Kind}} v{{.Right.Version}}</a>
  <span class="muted">{{.Right.ID | short}}</span>
</p>
{{range .FileDiffs}}
<div class="card file-block">
  {{if .Path}}<div class="file-head"><span class="mono">{{.Path}}</span></div>{{end}}
  <pre>{{range .Lines}}<span{{if eq .Kind "-"}} class="del"{{else if eq .Kind "+"}} class="add"{{end}}>{{.Kind}} {{.Text}}</span>
{{end}}</pre>
</div>
{{else}}<div class="empty">The two artifacts have no differences.</div>{{end}}
<div class="actions">
  <a class="btn secondary" href="/ui/artifacts/{{.Left.ID}}">Open left</a>
  <a class="btn secondary" href="/ui/artifacts/{{.Right.ID}}">Open right</a>
</div>
`

const diffBody = `
<h1>Diff: {{.Artifact.Kind}} v{{.Artifact.Version}}</h1>
<p class="sub">Compared with the version it superseded. <span class="mono">{{.Artifact.ID | short}}</span></p>
{{range .FileDiffs}}
<div class="card file-block">
  {{if .Path}}<div class="file-head"><span class="mono">{{.Path}}</span></div>{{end}}
  <pre>{{range .Lines}}<span{{if eq .Kind "-"}} class="del"{{else if eq .Kind "+"}} class="add"{{end}}>{{.Kind}} {{.Text}}</span>
{{end}}</pre>
</div>
{{else}}<div class="empty">There is no previous version to compare against.</div>{{end}}
<div class="actions"><a class="btn secondary" href="/ui/artifacts/{{.Artifact.ID}}">Back to artifact</a></div>
`

const statisticsBody = `
<h1>Statistics</h1>
<p class="sub">Captured outcomes, cost/quality telemetry, and the strategy insights mined from them.</p>
<div class="grid">
  <div class="card stat"><div class="n">{{.Jobs}}</div><div class="l">captured outcomes</div></div>
  <div class="card stat"><div class="n">{{.Accepted}}</div><div class="l">accepted</div></div>
  <div class="card stat"><div class="n">{{.Tokens}}</div><div class="l">tokens spent</div></div>
</div>

{{if .TelemetryEnabled}}
<h2>Cost and quality — last {{.Hours}}h</h2>
<div class="grid">
  <div class="card stat"><div class="n">{{.Report.AcceptedNew}}</div><div class="l">accepted new</div></div>
  <div class="card stat"><div class="n">{{printf "%.0f" .Report.TokensPerAccepted}}</div><div class="l">tokens / accepted</div></div>
  <div class="card stat"><div class="n">{{printf "%.2f" .Report.AcceptedPer1MTokens}}</div><div class="l">accepted / 1M tokens</div></div>
  <div class="card stat"><div class="n">{{printf "%.2f" .Report.QualityPer1MTokens}}</div><div class="l">quality / 1M tokens</div></div>
  <div class="card stat"><div class="n">{{printf "%.2f" .Report.AvgAcceptedScore}}</div><div class="l">avg accepted score</div></div>
</div>
{{if .Report.Phases}}
<h3>Spend by phase</h3>
<table><thead><tr><th>Phase</th><th>Calls</th><th>Tokens</th><th>Prompt</th><th>Completion</th><th>Reasoning</th></tr></thead><tbody>
{{range $phase, $cost := .Report.Phases}}<tr>
  <td>{{$phase}}</td><td>{{$cost.Calls}}</td><td>{{$cost.Tokens}}</td>
  <td>{{$cost.PromptTokens}}</td><td>{{$cost.CompletionTokens}}</td><td>{{$cost.ReasoningTokens}}</td>
</tr>{{end}}
</tbody></table>
{{end}}
{{if .Report.Models}}
<h3>Spend by model</h3>
<table><thead><tr><th>Model</th><th>Calls</th><th>Tokens</th></tr></thead><tbody>
{{range $model, $cost := .Report.Models}}<tr><td>{{$model}}</td><td>{{$cost.Calls}}</td><td>{{$cost.Tokens}}</td></tr>{{end}}
</tbody></table>
{{end}}
<p class="muted">Telemetry is read-only and derived from terminal jobs in the window. Missing scores are zero, not inferred. <code>athanor metrics -hours {{.Hours}}</code></p>
{{else}}
<p class="muted">Telemetry is disabled (<code>telemetry.enabled=false</code>). The event log and token accounting continue; only this report is hidden.</p>
{{end}}

<h2>Strategy insights</h2>
{{if .Insights}}
<table><thead><tr><th>Polarity</th><th>Status</th><th>Feature</th><th>Cohort</th><th>Accept / baseline</th><th>Statement</th><th></th></tr></thead><tbody>
{{range .Insights}}<tr>
<td><span class="pill {{if eq .Polarity "winning"}}ok{{else}}bad{{end}}">{{.Polarity}}</span></td>
<td>{{.Status}}</td><td>{{.Pattern.Feature}}={{.Pattern.Value}}</td>
<td>{{.Evidence.CohortJobs}}</td><td>{{printf "%.2f" .Evidence.AcceptRate}} / {{printf "%.2f" .Evidence.BaselineAcceptRate}}</td>
<td>{{.Statement}}</td>
<td><form method="post" action="/ui/strategy/insights/{{.ID}}" class="inline-form">
  {{if eq .Status "active"}}<button name="action" value="mute" class="small secondary">Mute</button>
  {{else}}<button name="action" value="promote" class="small">Promote</button>{{end}}
</form></td>
</tr>{{end}}
</tbody></table>
{{else}}<div class="empty">No strategy insights yet. They appear after enough outcomes accumulate.</div>{{end}}
<p class="muted">Proposed insights are inert; promotion is the HITL gate. The CLI remains available as <code>athanor strategy promote|mute -id &lt;id&gt;</code>.</p>

<h2>Outcomes</h2>
{{if .Outcomes}}
<table><thead><tr><th>Job</th><th>Result</th><th>Score</th><th>Tokens</th><th>Wall</th><th>Arm</th><th>Reasoning</th><th>Refine / reframe</th></tr></thead><tbody>
{{range .Outcomes}}<tr>
  <td><a href="/ui/jobs/{{.JobID}}/trace" class="mono">{{.JobID | short}}</a></td>
  <td><span class="pill {{if eq .Result "accepted_new"}}ok{{else if eq .Result "failed"}}bad{{end}}">{{.Result}}</span></td>
  <td>{{printf "%.2f" .Score}}</td><td>{{.TokenCost}}</td><td>{{.WallTime}}</td>
  <td>{{if .ThinkArm}}<span class="pill">{{.ThinkArm}}</span>{{end}}</td>
  <td>{{.ReasoningTokens}}</td><td>{{.Refines}} / {{.Reframes}}</td>
</tr>{{end}}
</tbody></table>
{{else}}<div class="empty">No captured outcomes yet.</div>{{end}}
`
