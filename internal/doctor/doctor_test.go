package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAnalyzeServices(t *testing.T) {
	state := &ClusterState{
		Services: []Service{
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "web"},
				Spec:     ServiceSpec{Type: "ClusterIP", ClusterIP: "10.96.0.10"},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "api-np"},
				Spec:     ServiceSpec{Type: "NodePort", ClusterIP: "10.96.0.11"},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "edge-lb"},
				Spec:     ServiceSpec{Type: "LoadBalancer", ClusterIP: "10.96.0.12"},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "healthy"},
				Spec:     ServiceSpec{Type: "ClusterIP", ClusterIP: "10.96.0.13"},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "ext"},
				Spec:     ServiceSpec{Type: "ExternalName", ExternalName: "example.com"},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "headless"},
				Spec:     ServiceSpec{Type: "ClusterIP", ClusterIP: "None"},
			},
		},
		Endpoints: []Endpoints{
			// web has no Endpoints entry at all
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "api-np"},
				Subsets: []EndpointSubset{
					{NotReadyAddresses: []EndpointAddress{{IP: "10.0.0.2"}}},
				},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "edge-lb"},
				Subsets:  nil,
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "healthy"},
				Subsets: []EndpointSubset{
					{Addresses: []EndpointAddress{{IP: "10.0.0.3"}}},
				},
			},
		},
	}

	report := Analyze(state)
	if report.Summary.ServicesChecked != 4 {
		t.Fatalf("expected 4 services checked, got %d", report.Summary.ServicesChecked)
	}
	if len(report.Issues) != 3 {
		t.Fatalf("expected 3 service issues, got %d: %+v", len(report.Issues), report.Issues)
	}

	gotNames := []string{report.Issues[0].Name, report.Issues[1].Name, report.Issues[2].Name}
	wantNames := []string{"api-np", "edge-lb", "web"}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("expected failing services %v, got %v", wantNames, gotNames)
	}
}

func TestAnalyzeIngresses(t *testing.T) {
	state := &ClusterState{
		Services: []Service{
			{
				Metadata: ObjectMeta{Namespace: "prod", Name: "frontend"},
				Spec: ServiceSpec{
					Type:      "ClusterIP",
					ClusterIP: "10.96.1.10",
					Ports: []ServicePort{
						{Name: "http", Port: 80},
						{Name: "metrics", Port: 9090},
					},
				},
			},
		},
		Endpoints: []Endpoints{
			{
				Metadata: ObjectMeta{Namespace: "prod", Name: "frontend"},
				Subsets:  []EndpointSubset{{Addresses: []EndpointAddress{{IP: "10.1.0.5"}}}},
			},
		},
		Ingresses: []Ingress{
			{
				Metadata: ObjectMeta{Namespace: "prod", Name: "ok-ing"},
				Spec: IngressSpec{
					Rules: []IngressRule{
						{
							Host: "app.example.com",
							HTTP: &HTTPIngressRule{
								Paths: []HTTPIngressPath{
									{
										Path: "/",
										Backend: IngressBackend{
											Service: &IngressServiceBackend{
												Name: "frontend",
												Port: ServiceBackendPort{Number: 80},
											},
										},
									},
									{
										Path: "/metrics",
										Backend: IngressBackend{
											Service: &IngressServiceBackend{
												Name: "frontend",
												Port: ServiceBackendPort{Name: "metrics"},
											},
										},
									},
								},
							},
						},
					},
				},
			},
			{
				Metadata: ObjectMeta{Namespace: "prod", Name: "broken-ing"},
				Spec: IngressSpec{
					DefaultBackend: &IngressBackend{
						Service: &IngressServiceBackend{
							Name: "ghost-svc",
							Port: ServiceBackendPort{Number: 8080},
						},
					},
					Rules: []IngressRule{
						{
							Host: "bad.example.com",
							HTTP: &HTTPIngressRule{
								Paths: []HTTPIngressPath{
									{
										Path: "/bad-port",
										Backend: IngressBackend{
											Service: &IngressServiceBackend{
												Name: "frontend",
												Port: ServiceBackendPort{Number: 8443},
											},
										},
									},
									{
										Path: "/bad-port-name",
										Backend: IngressBackend{
											Service: &IngressServiceBackend{
												Name: "frontend",
												Port: ServiceBackendPort{Name: "grpc"},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	report := Analyze(state)
	if report.Summary.IngressesChecked != 2 {
		t.Fatalf("expected 2 ingresses checked, got %d", report.Summary.IngressesChecked)
	}
	if len(report.Issues) != 3 {
		t.Fatalf("expected 3 ingress issues, got %d: %+v", len(report.Issues), report.Issues)
	}

	reasons := map[string]int{}
	for _, iss := range report.Issues {
		if iss.Name != "broken-ing" {
			t.Fatalf("unexpected issue on %s: %+v", iss.Name, iss)
		}
		reasons[iss.Reason]++
	}
	if reasons["MissingBackendService"] != 1 || reasons["UnmatchedServicePort"] != 2 {
		t.Fatalf("unexpected ingress issue breakdown: %+v", reasons)
	}
}

func TestAnalyzePods(t *testing.T) {
	state := &ClusterState{
		Pods: []Pod{
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "crash-pod"},
				Status: PodStatus{
					Phase: "Running",
					Conditions: []PodCondition{
						{Type: "Ready", Status: "False", Reason: "ContainersNotReady"},
					},
					ContainerStatuses: []ContainerStatus{
						{
							Name:  "app",
							State: ContainerState{Waiting: &ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
						},
					},
				},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "pull-pod"},
				Status: PodStatus{
					Phase: "Pending",
					ContainerStatuses: []ContainerStatus{
						{
							Name:  "app",
							State: ContainerState{Waiting: &ContainerStateWaiting{Reason: "ImagePullBackOff"}},
						},
					},
				},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "errpull-init"},
				Status: PodStatus{
					Phase: "Pending",
					InitContainerStatuses: []ContainerStatus{
						{
							Name:  "init",
							State: ContainerState{Waiting: &ContainerStateWaiting{Reason: "ErrImagePull"}},
						},
					},
				},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "oom-pod"},
				Status: PodStatus{
					Phase: "Running",
					Conditions: []PodCondition{
						{Type: "Ready", Status: "True"},
					},
					ContainerStatuses: []ContainerStatus{
						{
							Name:         "worker",
							Ready:        true,
							RestartCount: 2,
							LastTerminationState: ContainerState{
								Terminated: &ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137},
							},
						},
					},
				},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "unready-pod"},
				Status: PodStatus{
					Phase: "Running",
					Conditions: []PodCondition{
						{Type: "Ready", Status: "False", Reason: "ContainersNotReady"},
					},
				},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "completed-job"},
				Status: PodStatus{
					Phase: "Succeeded",
					Conditions: []PodCondition{
						{Type: "Ready", Status: "False", Reason: "PodCompleted"},
					},
				},
			},
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "healthy-pod"},
				Status: PodStatus{
					Phase: "Running",
					Conditions: []PodCondition{
						{Type: "Ready", Status: "True"},
					},
				},
			},
		},
	}

	report := Analyze(state)
	if report.Summary.PodsChecked != 7 {
		t.Fatalf("expected 7 pods checked, got %d", report.Summary.PodsChecked)
	}
	if len(report.Issues) != 5 {
		t.Fatalf("expected 5 pod issues, got %d: %+v", len(report.Issues), report.Issues)
	}

	got := map[string]string{}
	for _, iss := range report.Issues {
		got[iss.Name] = iss.Reason
	}
	want := map[string]string{
		"crash-pod":    "CrashLoopBackOff",
		"pull-pod":     "ImagePullBackOff",
		"errpull-init": "ErrImagePull",
		"oom-pod":      "OOMKilled",
		"unready-pod":  "PodNotReady",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected pod issues %v, got %v", want, got)
	}
}

func TestAnalyzePVCs(t *testing.T) {
	state := &ClusterState{
		PersistentVolumeClaims: []PersistentVolumeClaim{
			{Metadata: ObjectMeta{Namespace: "data", Name: "pending-claim"}, Status: PVCStatus{Phase: "Pending"}},
			{Metadata: ObjectMeta{Namespace: "data", Name: "bound-claim"}, Status: PVCStatus{Phase: "Bound"}},
		},
	}

	report := Analyze(state)
	if report.Summary.PVCsChecked != 2 {
		t.Fatalf("expected 2 PVCs checked, got %d", report.Summary.PVCsChecked)
	}
	if len(report.Issues) != 1 {
		t.Fatalf("expected 1 PVC issue, got %d", len(report.Issues))
	}
	if report.Issues[0].Name != "pending-claim" || report.Issues[0].Reason != "PVCPending" {
		t.Fatalf("unexpected PVC issue: %+v", report.Issues[0])
	}
}

func TestLoadFromDirAndAnalyze(t *testing.T) {
	dir := t.TempDir()

	fixtures := map[string]string{
		"services.json":               `{"apiVersion":"v1","kind":"List","items":[{"metadata":{"namespace":"app","name":"svc-a"},"spec":{"type":"ClusterIP","clusterIP":"10.96.0.5"}}]}`,
		"endpoints.json":              `{"apiVersion":"v1","kind":"List","items":[{"metadata":{"namespace":"app","name":"svc-a"},"subsets":[]}]}`,
		"ingresses.json":              `{"apiVersion":"networking.k8s.io/v1","kind":"List","items":[]}`,
		"pods.json":                   `{"apiVersion":"v1","kind":"List","items":[]}`,
		"persistentvolumeclaims.json": `{"apiVersion":"v1","kind":"List","items":[{"metadata":{"namespace":"app","name":"pvc-a"},"status":{"phase":"Pending"}}]}`,
	}
	for name, body := range fixtures {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write fixture %s: %v", name, err)
		}
	}

	state, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	report := Analyze(state)
	if report.Summary.TotalIssues != 2 {
		t.Fatalf("expected 2 issues from fixtures, got %d: %+v", report.Summary.TotalIssues, report.Issues)
	}
	if report.Summary.Errors != 1 || report.Summary.Warnings != 1 {
		t.Fatalf("unexpected summary counts: %+v", report.Summary)
	}
}

func TestLoadFromDirMissing(t *testing.T) {
	if _, err := LoadFromDir(filepath.Join(t.TempDir(), "does-not-exist")); err == nil {
		t.Fatal("expected error for missing input dir")
	}
}

func TestLoadFromKubectlWithRunner(t *testing.T) {
	var calls [][]string
	runner := func(name string, args ...string) ([]byte, error) {
		if name != "kubectl" {
			return nil, fmt.Errorf("unexpected command %s", name)
		}
		calls = append(calls, args)
		return []byte(`{"items":[]}`), nil
	}

	state, err := LoadFromKubectlWithRunner("staging", false, runner)
	if err != nil {
		t.Fatalf("LoadFromKubectlWithRunner failed: %v", err)
	}
	if state == nil || len(calls) != 5 {
		t.Fatalf("expected 5 kubectl calls, got %d", len(calls))
	}

	expectedResources := []string{"services", "endpoints", "ingresses", "pods", "persistentvolumeclaims"}
	for i, res := range expectedResources {
		want := []string{"get", res, "-o", "json", "-n", "staging"}
		if !reflect.DeepEqual(calls[i], want) {
			t.Fatalf("call %d = %v, want %v", i, calls[i], want)
		}
	}

	calls = nil
	if _, err := LoadFromKubectlWithRunner("", true, runner); err != nil {
		t.Fatalf("LoadFromKubectlWithRunner -A failed: %v", err)
	}
	for i, res := range expectedResources {
		want := []string{"get", res, "-o", "json", "-A"}
		if !reflect.DeepEqual(calls[i], want) {
			t.Fatalf("all-namespaces call %d = %v, want %v", i, calls[i], want)
		}
	}
}

func TestFilterReportMinSeverity(t *testing.T) {
	state := &ClusterState{
		Services: []Service{
			{Metadata: ObjectMeta{Namespace: "default", Name: "web"}, Spec: ServiceSpec{Type: "ClusterIP"}},
		},
		PersistentVolumeClaims: []PersistentVolumeClaim{
			{Metadata: ObjectMeta{Namespace: "default", Name: "pvc-1"}, Status: PVCStatus{Phase: "Pending"}},
		},
	}

	full := Analyze(state)
	if full.Summary.TotalIssues != 2 || full.Summary.Errors != 1 || full.Summary.Warnings != 1 {
		t.Fatalf("unexpected initial report summary: %+v", full.Summary)
	}

	warnOrAbove := FilterReport(full, SeverityWarning)
	if warnOrAbove.Summary.TotalIssues != 2 || warnOrAbove.Summary.Errors != 1 || warnOrAbove.Summary.Warnings != 1 {
		t.Fatalf("expected warning filter to keep both issues, got %+v", warnOrAbove.Summary)
	}

	onlyErrors := FilterReport(full, SeverityError)
	if onlyErrors.Summary.TotalIssues != 1 || onlyErrors.Summary.Errors != 1 || onlyErrors.Summary.Warnings != 0 {
		t.Fatalf("expected error filter to keep 1 error and 0 warnings, got %+v", onlyErrors.Summary)
	}
	if len(onlyErrors.Issues) != 1 || onlyErrors.Issues[0].Severity != SeverityError {
		t.Fatalf("expected only error issue, got %+v", onlyErrors.Issues)
	}
	if onlyErrors.Summary.ServicesChecked != 1 || onlyErrors.Summary.PVCsChecked != 1 {
		t.Fatalf("expected checked resource counts preserved, got %+v", onlyErrors.Summary)
	}
}

func TestParseKindsAndAnalyzeWithOptions(t *testing.T) {
	kinds, err := ParseKinds(" service, POD , ingress,pvc,service ")
	if err != nil {
		t.Fatalf("ParseKinds failed: %v", err)
	}
	wantKinds := []Kind{KindService, KindPod, KindIngress, KindPVC}
	if !reflect.DeepEqual(kinds, wantKinds) {
		t.Fatalf("got kinds %v, want %v", kinds, wantKinds)
	}

	if empty, err := ParseKinds("   "); err != nil || empty != nil {
		t.Fatalf("expected nil, nil for empty kind filter, got %v, %v", empty, err)
	}

	if _, err := ParseKinds("deployment"); err == nil {
		t.Fatal("expected error for unsupported kind")
	}
	if _, err := ParseKinds(","); err == nil {
		t.Fatal("expected error for empty comma-only kind filter")
	}

	state := &ClusterState{
		Services: []Service{
			{Metadata: ObjectMeta{Namespace: "default", Name: "web"}, Spec: ServiceSpec{Type: "ClusterIP"}},
		},
		Ingresses: []Ingress{
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "web-ing"},
				Spec: IngressSpec{
					DefaultBackend: &IngressBackend{
						Service: &IngressServiceBackend{
							Name: "missing-svc",
							Port: ServiceBackendPort{Number: 80},
						},
					},
				},
			},
		},
		Pods: []Pod{
			{
				Metadata: ObjectMeta{Namespace: "default", Name: "bad-pod"},
				Status: PodStatus{
					Phase:      "Running",
					Conditions: []PodCondition{{Type: "Ready", Status: "False"}},
				},
			},
		},
		PersistentVolumeClaims: []PersistentVolumeClaim{
			{Metadata: ObjectMeta{Namespace: "default", Name: "pending-pvc"}, Status: PVCStatus{Phase: "Pending"}},
		},
	}

	report := AnalyzeWithOptions(state, AnalyzeOptions{Kinds: []Kind{KindIngress, KindPVC}})
	if report.Summary.ServicesChecked != 0 || report.Summary.PodsChecked != 0 {
		t.Fatalf("expected services and pods not checked, got %+v", report.Summary)
	}
	if report.Summary.IngressesChecked != 1 || report.Summary.PVCsChecked != 1 {
		t.Fatalf("expected 1 ingress and 1 pvc checked, got %+v", report.Summary)
	}
	if report.Summary.TotalIssues != 2 {
		t.Fatalf("expected 2 issues, got %d: %+v", report.Summary.TotalIssues, report.Issues)
	}
	if report.Issues[0].Kind != "Ingress" || report.Issues[1].Kind != "PersistentVolumeClaim" {
		t.Fatalf("unexpected filtered issue kinds: %+v", report.Issues)
	}
}

func TestFixHintForIssueAndAnalyzeOption(t *testing.T) {
	cases := []struct {
		name     string
		issue    Issue
		contains []string
	}{
		{
			name: "service",
			issue: Issue{
				Kind:      "Service",
				Namespace: "payments",
				Name:      "checkout-api",
				Severity:  SeverityError,
				Reason:    "NoReadyEndpoints",
			},
			contains: []string{
				"kubectl describe svc checkout-api -n payments",
				"kubectl get endpoints checkout-api -n payments",
				"kubectl get events -n payments --field-selector involvedObject.name=checkout-api",
			},
		},
		{
			name: "ingress",
			issue: Issue{
				Kind:      "Ingress",
				Namespace: "edge",
				Name:      "public-ing",
				Severity:  SeverityError,
				Reason:    "MissingBackendService",
			},
			contains: []string{
				"kubectl describe ingress public-ing -n edge",
				"kubectl get svc -n edge",
				"kubectl get events -n edge --field-selector involvedObject.name=public-ing",
			},
		},
		{
			name: "pod crashloop with container",
			issue: Issue{
				Kind:      "Pod",
				Namespace: "prod",
				Name:      "api-7c9",
				Severity:  SeverityError,
				Reason:    "CrashLoopBackOff",
				Message:   `container "server" is in CrashLoopBackOff`,
			},
			contains: []string{
				"kubectl logs api-7c9 -n prod -c server --previous --tail=100",
				"kubectl describe pod api-7c9 -n prod",
				"kubectl get events -n prod --field-selector involvedObject.name=api-7c9",
			},
		},
		{
			name: "pod image pull",
			issue: Issue{
				Kind:      "Pod",
				Namespace: "prod",
				Name:      "img-pod",
				Severity:  SeverityError,
				Reason:    "ImagePullBackOff",
			},
			contains: []string{
				"kubectl describe pod img-pod -n prod",
				"kubectl get events -n prod --field-selector involvedObject.name=img-pod",
			},
		},
		{
			name: "pvc pending",
			issue: Issue{
				Kind:      "PersistentVolumeClaim",
				Namespace: "data",
				Name:      "wal-pvc",
				Severity:  SeverityWarning,
				Reason:    "PVCPending",
			},
			contains: []string{
				"kubectl describe pvc wal-pvc -n data",
				"kubectl get events -n data --field-selector involvedObject.name=wal-pvc",
				"kubectl get storageclass",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hint := FixHintForIssue(tc.issue)
			for _, sub := range tc.contains {
				if !strings.Contains(hint, sub) {
					t.Fatalf("expected hint %q to contain %q", hint, sub)
				}
			}
		})
	}

	state := &ClusterState{
		Pods: []Pod{
			{
				Metadata: ObjectMeta{Namespace: "app", Name: "worker-1"},
				Status: PodStatus{
					Phase: "Running",
					ContainerStatuses: []ContainerStatus{
						{
							Name:  "worker",
							State: ContainerState{Waiting: &ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
						},
					},
				},
			},
		},
	}
	report := AnalyzeWithOptions(state, AnalyzeOptions{IncludeFixHints: true})
	if len(report.Issues) != 1 || report.Issues[0].FixHint == "" {
		t.Fatalf("expected FixHint to be populated, got %+v", report.Issues)
	}
	if !strings.Contains(report.Issues[0].FixHint, "-c worker") {
		t.Fatalf("expected container-specific hint, got %q", report.Issues[0].FixHint)
	}
}

func TestRenderAndWriteHTMLReport(t *testing.T) {
	report := Report{
		Issues: []Issue{
			{
				Kind:      "Service",
				Namespace: "payments",
				Name:      "checkout-api",
				Severity:  SeverityError,
				Reason:    "NoReadyEndpoints",
				Message:   "ClusterIP service has 0 ready addresses",
			},
			{
				Kind:      "PersistentVolumeClaim",
				Namespace: "payments",
				Name:      "wal-<script>alert(1)</script>",
				Severity:  SeverityWarning,
				Reason:    "PVCPending",
				Message:   "PersistentVolumeClaim is stuck in Pending phase",
			},
		},
		Summary: Summary{
			ServicesChecked:  3,
			IngressesChecked: 1,
			PodsChecked:      5,
			PVCsChecked:      2,
			TotalIssues:      2,
			Errors:           1,
			Warnings:         1,
		},
	}

	htmlOut, err := RenderHTML(report)
	if err != nil {
		t.Fatalf("RenderHTML failed: %v", err)
	}

	checks := []string{
		"kubectl-netdoctor Cluster Health Report",
		"Services Checked",
		"badge-error",
		"badge-warning",
		"payments/checkout-api",
		"kubectl describe svc checkout-api -n payments",
		"kubectl describe pvc",
		"navigator.clipboard",
		"--bg: #0b0f17",
		"&lt;script&gt;alert(1)&lt;/script&gt;",
	}
	for _, want := range checks {
		if !strings.Contains(htmlOut, want) {
			t.Fatalf("expected HTML output to contain %q", want)
		}
	}
	if strings.Contains(htmlOut, "<script>alert(1)</script>") {
		t.Fatal("unescaped script tag found in HTML output")
	}
	if strings.Contains(htmlOut, "http://") || strings.Contains(htmlOut, "https://") {
		t.Fatal("HTML report must not contain external URLs or CDN links")
	}

	emptyHTML, err := RenderHTML(Report{})
	if err != nil {
		t.Fatalf("RenderHTML empty failed: %v", err)
	}
	if !strings.Contains(emptyHTML, "All checked resources are healthy. No issues detected.") {
		t.Fatal("expected healthy empty state in HTML report")
	}

	outPath := filepath.Join(t.TempDir(), "reports", "health.html")
	if err := WriteHTMLReport(outPath, report); err != nil {
		t.Fatalf("WriteHTMLReport failed: %v", err)
	}
	diskBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read written HTML report: %v", err)
	}
	if !strings.Contains(string(diskBytes), "checkout-api") {
		t.Fatal("written HTML report missing expected content")
	}
}
