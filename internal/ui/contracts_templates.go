package ui

const contractsUnavailableBody = `
<h1>Task contracts</h1>
<div class="empty">The task contract store is not wired on this daemon.</div>
`

const contractsBody = `
<h1>Task contracts</h1>
<p class="sub">A contract is the complete, approved statement of what a task will do: workspace, deliverables, hosts, packages, commands, external actions, budget, and acceptance checks.</p>
{{if .ProjectID}}<p class="muted">Project <span class="mono">{{.ProjectID}}</span> · <a href="/ui/contracts">all contracts</a></p>{{end}}
{{if .Contracts}}
<table class="table">
<thead><tr><th>Contract</th><th>Goal</th><th>Workspace</th><th>Pending</th></tr></thead>
<tbody>
{{range .Contracts}}
<tr>
  <td><a class="mono" href="/ui/contracts/{{.ID}}">{{.ID | short}}</a></td>
  <td>{{.Goal}}</td>
  <td><span class="pill">{{.Workspace.Mode}}</span> <span class="mono small">{{.Workspace.Language}}</span></td>
  <td>{{len .PendingScopes}}</td>
</tr>
{{end}}
</tbody>
</table>
{{else}}<div class="empty">No task contracts recorded. Create one with <code>athanor contract create -file contract.yaml</code>.</div>{{end}}
`

const contractBody = `
<h1>Task contract</h1>
<p class="sub">{{.Contract.Goal}}</p>
<p class="muted mono small">{{.Contract.ID}} · hash {{.Contract.Hash}}</p>

<div class="grid cols-2">
  <div class="card">
    <h2>Workspace</h2>
    <dl class="kv">
      <dt>Mode</dt><dd>{{.Contract.Workspace.Mode}}</dd>
      <dt>Path</dt><dd class="mono wrap">{{.Contract.Workspace.Path}}</dd>
      <dt>Language</dt><dd>{{.Contract.Workspace.Language}}</dd>
      <dt>Test</dt><dd class="mono wrap">{{.Contract.Workspace.TestCommand}}</dd>
      <dt>Build</dt><dd class="mono wrap">{{.Contract.Workspace.BuildCommand}}</dd>
    </dl>
  </div>
  <div class="card">
    <h2>Approval</h2>
    <p><strong>{{len .Approved}}</strong> approved · <strong>{{len .Pending}}</strong> pending</p>
    {{if .Pending}}
    <form method="post" action="/ui/contracts/{{.Contract.ID}}/decision" class="card inset">
      <label>Scope <select name="scope">{{range .Pending}}<option value="{{.}}">{{.}}</option>{{end}}</select></label>
      <label>Note <input name="note" placeholder="why this is safe"></label>
      <div class="actions">
        <button class="primary" name="action" value="approve">Approve scope</button>
        <button class="secondary" name="action" value="reject">Reject scope</button>
      </div>
    </form>
    {{else}}<div class="banner ok">All required scopes are approved. Jobs may start.</div>{{end}}
    <p class="muted small">Approvals bind to the contract hash. Any content change invalidates them and asks again.</p>
  </div>
</div>

<div class="grid cols-2">
  <div class="card">
    <h2>Deliverables</h2>
    {{range .Contract.Deliverables}}<div><span class="mono">{{.Path}}</span> <span class="pill">{{.Kind}}</span></div>{{else}}<p class="muted">None declared.</p>{{end}}
  </div>
  <div class="card">
    <h2>Environment</h2>
    <p class="muted">Toolchains: {{join .Contract.Environment.Toolchains}}</p>
    {{range .Contract.Environment.Packages}}<div><span class="mono">{{.Name}}@{{.Version}}</span> <span class="pill">{{.Registry}}</span></div>{{else}}<p class="muted">No packages declared.</p>{{end}}
  </div>
</div>

<div class="grid cols-2">
  <div class="card">
    <h2>Network</h2>
    {{range .Contract.Network.Hosts}}<div><span class="mono">{{.Host}}</span> · {{join .Methods}} · {{.Purpose}}</div>{{else}}<p class="muted">No hosts declared.</p>{{end}}
    <p class="muted small">Credentials: {{if .Contract.Network.Credentials}}{{.Contract.Network.Credentials}}{{else}}none{{end}}</p>
  </div>
  <div class="card">
    <h2>Commands and actions</h2>
    {{range .Contract.Commands}}<div class="mono small">{{join .Argv}}</div>{{else}}<p class="muted">No commands declared.</p>{{end}}
    {{range .Contract.Actions}}<div><span class="pill">{{.Type}}</span> approval {{.Approval}}</div>{{end}}
  </div>
</div>

<div class="card">
  <h2>Budget and acceptance</h2>
  <p class="muted">Tokens {{.Contract.Budget.Tokens}} · wall {{.Contract.Budget.Wall}} · max steps {{.Contract.Budget.MaxSteps}}</p>
  {{range .Contract.Acceptance}}<div>✓ {{.}}</div>{{else}}<p class="muted">No acceptance checks declared.</p>{{end}}
</div>

<h2>Audit trail</h2>
{{if .Events}}
<table class="table">
<thead><tr><th>When</th><th>Event</th><th>Data</th></tr></thead>
<tbody>{{range .Events}}<tr><td class="muted">{{.CreatedAt | when}}</td><td>{{.Event}}</td><td class="mono small wrap">{{.DataJSON}}</td></tr>{{end}}</tbody>
</table>
{{else}}<div class="empty">No contract events yet.</div>{{end}}

<p><a href="/ui/contracts">All contracts</a></p>
`
