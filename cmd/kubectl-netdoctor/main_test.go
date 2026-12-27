package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ahmed-i-badawi/kubectl-netdoctor/internal/doctor"
)

func TestRunOnlyKind(t *testing.T) {
	dir := t.TempDir()
	fixtures := map[string]string{
		"services.json":               `{"items":[{"metadata":{"namespace":"app","name":"svc-a"},"spec":{"type":"ClusterIP"}}]}`,
		"endpoints.json":              `{"items":[]}`,
		"ingresses.json":              `{"items":[]}`,
		"pods.json":                   `{"items":[{"metadata":{"namespace":"app","name":"pod-a"},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"False"}]}}]}`,
		"persistentvolumeclaims.json": `{"items":[{"metadata":{"namespace":"app","name":"pvc-a"},"status":{"phase":"Pending"}}]}`,
	}
	for name, body := range fixtures {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("filters to selected kinds", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := run([]string{"--input-dir", dir, "--only-kind", "pod,pvc", "--format", "json", "--fail-on-issues"}, &out, &errBuf)
		if code != 1 {
			t.Fatalf("got exit %d, stderr=%s", code, errBuf.String())
		}
		var rep doctor.Report
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal json: %v", err)
		}
		if rep.Summary.ServicesChecked != 0 || rep.Summary.PodsChecked != 1 || rep.Summary.PVCsChecked != 1 {
			t.Fatalf("unexpected summary: %+v", rep.Summary)
		}
		if rep.Summary.TotalIssues != 2 {
			t.Fatalf("expected 2 issues, got %d", rep.Summary.TotalIssues)
		}
	})

	t.Run("invalid kind returns exit 2", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := run([]string{"--input-dir", dir, "--only-kind", "configmap"}, &out, &errBuf)
		if code != 2 {
			t.Fatalf("got exit %d, want 2", code)
		}
	})
}

func TestRunFixHintsAndHTMLReport(t *testing.T) {
	dir := t.TempDir()
	fixtures := map[string]string{
		"services.json":  `{"items":[{"metadata":{"namespace":"app","name":"svc-a"},"spec":{"type":"ClusterIP"}}]}`,
		"endpoints.json": `{"items":[]}`,
		"ingresses.json": `{"items":[]}`,
		"pods.json":      `{"items":[{"metadata":{"namespace":"app","name":"pod-a"},"status":{"phase":"Running","containerStatuses":[{"name":"api","state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}}]}`,
	}
	for name, body := range fixtures {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("table output includes fix hints", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := run([]string{"--input-dir", dir, "--fix-hints"}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("got exit %d, stderr=%s", code, errBuf.String())
		}
		text := out.String()
		for _, want := range []string{
			"Fix hints:",
			"kubectl logs pod-a -n app -c api --previous --tail=100",
			"kubectl describe svc svc-a -n app",
			"kubectl get events -n app",
		} {
			if !strings.Contains(text, want) {
				t.Fatalf("expected output to contain %q, got:\n%s", want, text)
			}
		}
	})

	t.Run("json output and html report together", func(t *testing.T) {
		htmlPath := filepath.Join(t.TempDir(), "dashboard.html")
		var out, errBuf bytes.Buffer
		code := run([]string{"--input-dir", dir, "--format", "json", "--fix-hints", "--html-report", htmlPath}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("got exit %d, stderr=%s", code, errBuf.String())
		}
		var rep doctor.Report
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal json: %v\nstdout=%s", err, out.String())
		}
		if len(rep.Issues) != 2 {
			t.Fatalf("expected 2 issues, got %d", len(rep.Issues))
		}
		for _, iss := range rep.Issues {
			if iss.FixHint == "" {
				t.Fatalf("expected fix_hint in JSON for %+v", iss)
			}
		}
		htmlBytes, err := os.ReadFile(htmlPath)
		if err != nil {
			t.Fatalf("read html report: %v", err)
		}
		htmlStr := string(htmlBytes)
		if !strings.Contains(htmlStr, "kubectl-netdoctor Cluster Health Report") || !strings.Contains(htmlStr, "pod-a") {
			t.Fatalf("unexpected html report contents")
		}
	})
}
