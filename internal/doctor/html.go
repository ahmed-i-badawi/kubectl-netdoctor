package doctor

import (
	"bytes"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type htmlTemplateData struct {
	GeneratedAt string
	StatusLabel string
	StatusClass string
	Summary     Summary
	Issues      []htmlIssueView
}

type htmlIssueView struct {
	Kind      string
	Namespace string
	Name      string
	Severity  string
	Reason    string
	Message   string
	FixHint   string
}

var htmlReportTmpl = template.Must(template.New("netdoctor-report").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>kubectl-netdoctor Cluster Health Report</title>
<style>
  :root {
    --bg: #0b0f17;
    --surface: #131a26;
    --surface-2: #1a2333;
    --border: #263248;
    --text: #e6edf7;
    --muted: #93a4bd;
    --ok: #2ea043;
    --ok-bg: rgba(46, 160, 67, 0.14);
    --warn: #d29922;
    --warn-bg: rgba(210, 153, 34, 0.16);
    --err: #f85149;
    --err-bg: rgba(248, 81, 73, 0.16);
    --accent: #58a6ff;
    --code-bg: #090d14;
  }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    background: var(--bg);
    color: var(--text);
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Ubuntu, sans-serif;
    line-height: 1.5;
  }
  .container {
    max-width: 1180px;
    margin: 0 auto;
    padding: 28px 20px 56px;
  }
  .header {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: center;
    gap: 16px;
    padding-bottom: 20px;
    border-bottom: 1px solid var(--border);
    margin-bottom: 24px;
  }
  .title-wrap h1 {
    margin: 0 0 4px;
    font-size: 1.5rem;
    font-weight: 650;
    letter-spacing: -0.01em;
  }
  .meta {
    color: var(--muted);
    font-size: 0.875rem;
  }
  .status-pill {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 6px 14px;
    border-radius: 999px;
    font-size: 0.825rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    border: 1px solid transparent;
  }
  .status-ok { color: #7ee787; background: var(--ok-bg); border-color: rgba(46, 160, 67, 0.4); }
  .status-warn { color: #f2cc60; background: var(--warn-bg); border-color: rgba(210, 153, 34, 0.4); }
  .status-err { color: #ff7b72; background: var(--err-bg); border-color: rgba(248, 81, 73, 0.4); }

  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
    gap: 12px;
    margin-bottom: 24px;
  }
  .card {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 14px 16px;
  }
  .card-label {
    color: var(--muted);
    font-size: 0.78rem;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    margin-bottom: 6px;
  }
  .card-value {
    font-size: 1.65rem;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }
  .card-err .card-value { color: #ff7b72; }
  .card-warn .card-value { color: #f2cc60; }
  .card-ok .card-value { color: #7ee787; }

  .toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-bottom: 16px;
  }
  .filters {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .filter-btn {
    background: var(--surface);
    color: var(--muted);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 6px 12px;
    font-size: 0.85rem;
    cursor: pointer;
    font-weight: 500;
  }
  .filter-btn:hover { color: var(--text); border-color: #3c4e6e; }
  .filter-btn.active {
    background: rgba(88, 166, 255, 0.14);
    color: var(--accent);
    border-color: rgba(88, 166, 255, 0.5);
  }
  .search-input {
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 7px 12px;
    font-size: 0.875rem;
    min-width: 240px;
  }
  .search-input:focus {
    outline: none;
    border-color: var(--accent);
  }

  .issues {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .issue-card {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 16px;
  }
  .issue-top {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    margin-bottom: 8px;
  }
  .badge {
    display: inline-block;
    padding: 2px 9px;
    border-radius: 999px;
    font-size: 0.75rem;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .badge-error { color: #ff7b72; background: var(--err-bg); border: 1px solid rgba(248, 81, 73, 0.4); }
  .badge-warning { color: #f2cc60; background: var(--warn-bg); border: 1px solid rgba(210, 153, 34, 0.4); }
  .kind-tag {
    background: var(--surface-2);
    border: 1px solid var(--border);
    color: var(--accent);
    border-radius: 6px;
    padding: 2px 8px;
    font-size: 0.78rem;
    font-weight: 600;
  }
  .resource-name {
    font-weight: 650;
    font-size: 0.98rem;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  }
  .reason-tag {
    color: var(--muted);
    font-size: 0.85rem;
    margin-left: auto;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  }
  .issue-msg {
    color: var(--text);
    font-size: 0.92rem;
    margin: 0 0 12px;
  }
  .cmd-box {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 10px;
    background: var(--code-bg);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 10px 12px;
  }
  .cmd-text {
    margin: 0;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 0.82rem;
    color: #c9d1d9;
    white-space: pre-wrap;
    word-break: break-all;
    flex: 1;
  }
  .copy-btn {
    background: var(--surface-2);
    color: var(--text);
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 4px 10px;
    font-size: 0.76rem;
    font-weight: 600;
    cursor: pointer;
    flex-shrink: 0;
  }
  .copy-btn:hover { border-color: var(--accent); color: var(--accent); }
  .copy-btn.copied { color: #7ee787; border-color: rgba(46, 160, 67, 0.5); }

  .empty-state {
    background: var(--surface);
    border: 1px solid rgba(46, 160, 67, 0.35);
    border-radius: 10px;
    padding: 32px 20px;
    text-align: center;
    color: #7ee787;
    font-weight: 600;
  }
</style>
</head>
<body>
  <div class="container">
    <header class="header">
      <div class="title-wrap">
        <h1>kubectl-netdoctor Cluster Health Report</h1>
        <div class="meta">Generated at {{.GeneratedAt}}</div>
      </div>
      <span class="status-pill {{.StatusClass}}">{{.StatusLabel}}</span>
    </header>

    <section class="cards">
      <div class="card">
        <div class="card-label">Services Checked</div>
        <div class="card-value">{{.Summary.ServicesChecked}}</div>
      </div>
      <div class="card">
        <div class="card-label">Ingresses Checked</div>
        <div class="card-value">{{.Summary.IngressesChecked}}</div>
      </div>
      <div class="card">
        <div class="card-label">Pods Checked</div>
        <div class="card-value">{{.Summary.PodsChecked}}</div>
      </div>
      <div class="card">
        <div class="card-label">PVCs Checked</div>
        <div class="card-value">{{.Summary.PVCsChecked}}</div>
      </div>
      <div class="card {{if eq .Summary.TotalIssues 0}}card-ok{{end}}">
        <div class="card-label">Total Issues</div>
        <div class="card-value">{{.Summary.TotalIssues}}</div>
      </div>
      <div class="card {{if gt .Summary.Errors 0}}card-err{{end}}">
        <div class="card-label">Errors</div>
        <div class="card-value">{{.Summary.Errors}}</div>
      </div>
      <div class="card {{if gt .Summary.Warnings 0}}card-warn{{end}}">
        <div class="card-label">Warnings</div>
        <div class="card-value">{{.Summary.Warnings}}</div>
      </div>
    </section>

    {{if .Issues}}
    <div class="toolbar">
      <div class="filters">
        <button class="filter-btn active" data-filter="all" type="button">All ({{.Summary.TotalIssues}})</button>
        <button class="filter-btn" data-filter="error" type="button">Errors ({{.Summary.Errors}})</button>
        <button class="filter-btn" data-filter="warning" type="button">Warnings ({{.Summary.Warnings}})</button>
      </div>
      <input class="search-input" id="searchInput" type="search" placeholder="Filter by kind, namespace, name, reason...">
    </div>

    <section class="issues" id="issuesList">
      {{range .Issues}}
      <article class="issue-card" data-severity="{{.Severity}}">
        <div class="issue-top">
          <span class="badge badge-{{.Severity}}">{{.Severity}}</span>
          <span class="kind-tag">{{.Kind}}</span>
          <span class="resource-name">{{if .Namespace}}{{.Namespace}}/{{end}}{{.Name}}</span>
          <span class="reason-tag">{{.Reason}}</span>
        </div>
        <p class="issue-msg">{{.Message}}</p>
        <div class="cmd-box">
          <pre class="cmd-text"><code>{{.FixHint}}</code></pre>
          <button class="copy-btn" type="button" data-cmd="{{.FixHint}}">Copy</button>
        </div>
      </article>
      {{end}}
    </section>
    {{else}}
    <div class="empty-state">All checked resources are healthy. No issues detected.</div>
    {{end}}
  </div>

<script>
(function () {
  var activeSeverity = "all";
  var searchInput = document.getElementById("searchInput");
  var filterButtons = document.querySelectorAll(".filter-btn");
  var cards = document.querySelectorAll(".issue-card");

  function applyFilters() {
    var q = searchInput ? searchInput.value.trim().toLowerCase() : "";
    for (var i = 0; i < cards.length; i++) {
      var card = cards[i];
      var sev = card.getAttribute("data-severity");
      var matchesSev = activeSeverity === "all" || sev === activeSeverity;
      var matchesQuery = !q || card.textContent.toLowerCase().indexOf(q) !== -1;
      card.style.display = (matchesSev && matchesQuery) ? "" : "none";
    }
  }

  for (var i = 0; i < filterButtons.length; i++) {
    filterButtons[i].addEventListener("click", function () {
      activeSeverity = this.getAttribute("data-filter");
      for (var j = 0; j < filterButtons.length; j++) {
        filterButtons[j].classList.remove("active");
      }
      this.classList.add("active");
      applyFilters();
    });
  }

  if (searchInput) {
    searchInput.addEventListener("input", applyFilters);
  }

  var copyButtons = document.querySelectorAll(".copy-btn");
  for (var k = 0; k < copyButtons.length; k++) {
    copyButtons[k].addEventListener("click", function () {
      var btn = this;
      var cmd = btn.getAttribute("data-cmd") || "";
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(cmd).then(function () {
          markCopied(btn);
        }, function () {
          fallbackCopy(cmd, btn);
        });
      } else {
        fallbackCopy(cmd, btn);
      }
    });
  }

  function fallbackCopy(text, btn) {
    var ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand("copy"); } catch (e) {}
    document.body.removeChild(ta);
    markCopied(btn);
  }

  function markCopied(btn) {
    btn.textContent = "Copied";
    btn.classList.add("copied");
    setTimeout(function () {
      btn.textContent = "Copy";
      btn.classList.remove("copied");
    }, 1500);
  }
})();
</script>
</body>
</html>
`))

// RenderHTML renders a self-contained dark-mode HTML dashboard for the report.
func RenderHTML(report Report) (string, error) {
	statusLabel := "Healthy"
	statusClass := "status-ok"
	if report.Summary.Errors > 0 {
		statusLabel = fmt.Sprintf("%d Errors, %d Warnings", report.Summary.Errors, report.Summary.Warnings)
		statusClass = "status-err"
	} else if report.Summary.Warnings > 0 {
		statusLabel = fmt.Sprintf("%d Warnings", report.Summary.Warnings)
		statusClass = "status-warn"
	}

	views := make([]htmlIssueView, 0, len(report.Issues))
	for _, iss := range report.Issues {
		hint := iss.FixHint
		if strings.TrimSpace(hint) == "" {
			hint = FixHintForIssue(iss)
		}
		views = append(views, htmlIssueView{
			Kind:      iss.Kind,
			Namespace: iss.Namespace,
			Name:      iss.Name,
			Severity:  string(iss.Severity),
			Reason:    iss.Reason,
			Message:   iss.Message,
			FixHint:   hint,
		})
	}

	data := htmlTemplateData{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		StatusLabel: statusLabel,
		StatusClass: statusClass,
		Summary:     report.Summary,
		Issues:      views,
	}

	var buf bytes.Buffer
	if err := htmlReportTmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("render html report: %w", err)
	}
	return buf.String(), nil
}

// WriteHTMLReport renders and writes the HTML dashboard to path, creating parent directories if needed.
func WriteHTMLReport(path string, report Report) error {
	content, err := RenderHTML(report)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create html report directory: %w", err)
		}
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write html report %q: %w", path, err)
	}
	return nil
}
