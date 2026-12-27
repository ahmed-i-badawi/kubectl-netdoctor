package doctor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

type Kind string

const (
	KindService Kind = "service"
	KindIngress Kind = "ingress"
	KindPod     Kind = "pod"
	KindPVC     Kind = "pvc"
)

type AnalyzeOptions struct {
	Kinds           []Kind
	IncludeFixHints bool
}

type Issue struct {
	Kind      string   `json:"kind"`
	Namespace string   `json:"namespace"`
	Name      string   `json:"name"`
	Severity  Severity `json:"severity"`
	Reason    string   `json:"reason"`
	Message   string   `json:"message"`
	FixHint   string   `json:"fix_hint,omitempty"`
}

type Summary struct {
	ServicesChecked  int `json:"services_checked"`
	IngressesChecked int `json:"ingresses_checked"`
	PodsChecked      int `json:"pods_checked"`
	PVCsChecked      int `json:"pvcs_checked"`
	TotalIssues      int `json:"total_issues"`
	Errors           int `json:"errors"`
	Warnings         int `json:"warnings"`
}

type Report struct {
	Issues  []Issue `json:"issues"`
	Summary Summary `json:"summary"`
}

type ClusterState struct {
	Services               []Service               `json:"services"`
	Endpoints              []Endpoints             `json:"endpoints"`
	Ingresses              []Ingress               `json:"ingresses"`
	Pods                   []Pod                   `json:"pods"`
	PersistentVolumeClaims []PersistentVolumeClaim `json:"persistentVolumeClaims"`
}

type ObjectMeta struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

type Service struct {
	Metadata ObjectMeta  `json:"metadata"`
	Spec     ServiceSpec `json:"spec"`
}

type ServiceSpec struct {
	Type         string            `json:"type"`
	ClusterIP    string            `json:"clusterIP"`
	ExternalName string            `json:"externalName"`
	Selector     map[string]string `json:"selector"`
	Ports        []ServicePort     `json:"ports"`
}

type ServicePort struct {
	Name       string `json:"name"`
	Port       int32  `json:"port"`
	Protocol   string `json:"protocol"`
	TargetPort any    `json:"targetPort"`
}

type Endpoints struct {
	Metadata ObjectMeta       `json:"metadata"`
	Subsets  []EndpointSubset `json:"subsets"`
}

type EndpointSubset struct {
	Addresses         []EndpointAddress `json:"addresses"`
	NotReadyAddresses []EndpointAddress `json:"notReadyAddresses"`
	Ports             []EndpointPort    `json:"ports"`
}

type EndpointAddress struct {
	IP string `json:"ip"`
}

type EndpointPort struct {
	Name     string `json:"name"`
	Port     int32  `json:"port"`
	Protocol string `json:"protocol"`
}

type Ingress struct {
	Metadata ObjectMeta  `json:"metadata"`
	Spec     IngressSpec `json:"spec"`
}

type IngressSpec struct {
	DefaultBackend *IngressBackend `json:"defaultBackend"`
	Rules          []IngressRule   `json:"rules"`
}

type IngressRule struct {
	Host string           `json:"host"`
	HTTP *HTTPIngressRule `json:"http"`
}

type HTTPIngressRule struct {
	Paths []HTTPIngressPath `json:"paths"`
}

type HTTPIngressPath struct {
	Path    string         `json:"path"`
	Backend IngressBackend `json:"backend"`
}

// Supports networking.k8s.io/v1 (service) and legacy v1beta1 (serviceName/servicePort) fields.
type IngressBackend struct {
	Service     *IngressServiceBackend `json:"service"`
	ServiceName string                 `json:"serviceName"`
	ServicePort any                    `json:"servicePort"`
}

type IngressServiceBackend struct {
	Name string             `json:"name"`
	Port ServiceBackendPort `json:"port"`
}

type ServiceBackendPort struct {
	Name   string `json:"name"`
	Number int32  `json:"number"`
}

type Pod struct {
	Metadata ObjectMeta `json:"metadata"`
	Status   PodStatus  `json:"status"`
}

type PodStatus struct {
	Phase                 string            `json:"phase"`
	Reason                string            `json:"reason"`
	Conditions            []PodCondition    `json:"conditions"`
	InitContainerStatuses []ContainerStatus `json:"initContainerStatuses"`
	ContainerStatuses     []ContainerStatus `json:"containerStatuses"`
}

type PodCondition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type ContainerStatus struct {
	Name                 string         `json:"name"`
	Ready                bool           `json:"ready"`
	RestartCount         int32          `json:"restartCount"`
	State                ContainerState `json:"state"`
	LastTerminationState ContainerState `json:"lastState"`
}

type ContainerState struct {
	Waiting    *ContainerStateWaiting    `json:"waiting"`
	Terminated *ContainerStateTerminated `json:"terminated"`
}

type ContainerStateWaiting struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type ContainerStateTerminated struct {
	Reason   string `json:"reason"`
	ExitCode int32  `json:"exitCode"`
	Message  string `json:"message"`
}

type PersistentVolumeClaim struct {
	Metadata ObjectMeta `json:"metadata"`
	Status   PVCStatus  `json:"status"`
}

type PVCStatus struct {
	Phase string `json:"phase"`
}

type CommandRunner func(name string, args ...string) ([]byte, error)

type resourceKey struct {
	Namespace string
	Name      string
}

type listEnvelope[T any] struct {
	Items []T `json:"items"`
}

func DefaultCommandRunner(name string, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, msg)
		}
		return nil, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

func LoadFromKubectl(namespace string, allNamespaces bool) (*ClusterState, error) {
	return LoadFromKubectlWithRunner(namespace, allNamespaces, DefaultCommandRunner)
}

func LoadFromKubectlWithRunner(namespace string, allNamespaces bool, runner CommandRunner) (*ClusterState, error) {
	if runner == nil {
		runner = DefaultCommandRunner
	}

	buildArgs := func(resource string) []string {
		args := []string{"get", resource, "-o", "json"}
		if allNamespaces {
			args = append(args, "-A")
		} else if namespace != "" {
			args = append(args, "-n", namespace)
		}
		return args
	}

	state := &ClusterState{}

	if data, err := runner("kubectl", buildArgs("services")...); err != nil {
		return nil, err
	} else if items, err := decodeList[Service](data); err != nil {
		return nil, fmt.Errorf("decode services: %w", err)
	} else {
		state.Services = items
	}

	if data, err := runner("kubectl", buildArgs("endpoints")...); err != nil {
		return nil, err
	} else if items, err := decodeList[Endpoints](data); err != nil {
		return nil, fmt.Errorf("decode endpoints: %w", err)
	} else {
		state.Endpoints = items
	}

	if data, err := runner("kubectl", buildArgs("ingresses")...); err != nil {
		return nil, err
	} else if items, err := decodeList[Ingress](data); err != nil {
		return nil, fmt.Errorf("decode ingresses: %w", err)
	} else {
		state.Ingresses = items
	}

	if data, err := runner("kubectl", buildArgs("pods")...); err != nil {
		return nil, err
	} else if items, err := decodeList[Pod](data); err != nil {
		return nil, fmt.Errorf("decode pods: %w", err)
	} else {
		state.Pods = items
	}

	if data, err := runner("kubectl", buildArgs("persistentvolumeclaims")...); err != nil {
		return nil, err
	} else if items, err := decodeList[PersistentVolumeClaim](data); err != nil {
		return nil, fmt.Errorf("decode persistentvolumeclaims: %w", err)
	} else {
		state.PersistentVolumeClaims = items
	}

	return state, nil
}

// LoadFromDir accepts either Kubernetes List JSON ("items") or a bare JSON array per file.
func LoadFromDir(dir string) (*ClusterState, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("stat input dir %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("input path %q is not a directory", dir)
	}

	state := &ClusterState{}

	if err := loadFixture(dir, []string{"services.json", "svc.json"}, &state.Services); err != nil {
		return nil, err
	}
	if err := loadFixture(dir, []string{"endpoints.json", "ep.json"}, &state.Endpoints); err != nil {
		return nil, err
	}
	if err := loadFixture(dir, []string{"ingresses.json", "ing.json"}, &state.Ingresses); err != nil {
		return nil, err
	}
	if err := loadFixture(dir, []string{"pods.json", "po.json"}, &state.Pods); err != nil {
		return nil, err
	}
	if err := loadFixture(dir, []string{"persistentvolumeclaims.json", "pvcs.json", "pvc.json"}, &state.PersistentVolumeClaims); err != nil {
		return nil, err
	}

	return state, nil
}

func (s *ClusterState) FilterNamespace(namespace string) *ClusterState {
	if s == nil || namespace == "" {
		return s
	}
	filtered := &ClusterState{}
	for _, item := range s.Services {
		if item.Metadata.Namespace == namespace {
			filtered.Services = append(filtered.Services, item)
		}
	}
	for _, item := range s.Endpoints {
		if item.Metadata.Namespace == namespace {
			filtered.Endpoints = append(filtered.Endpoints, item)
		}
	}
	for _, item := range s.Ingresses {
		if item.Metadata.Namespace == namespace {
			filtered.Ingresses = append(filtered.Ingresses, item)
		}
	}
	for _, item := range s.Pods {
		if item.Metadata.Namespace == namespace {
			filtered.Pods = append(filtered.Pods, item)
		}
	}
	for _, item := range s.PersistentVolumeClaims {
		if item.Metadata.Namespace == namespace {
			filtered.PersistentVolumeClaims = append(filtered.PersistentVolumeClaims, item)
		}
	}
	return filtered
}

func loadFixture[T any](dir string, candidates []string, dst *[]T) error {
	for _, name := range candidates {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("read %s: %w", path, err)
		}
		items, err := decodeList[T](data)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		*dst = items
		return nil
	}
	return nil
}

func decodeList[T any](data []byte) ([]T, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var items []T
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, err
		}
		return items, nil
	}
	var env listEnvelope[T]
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, err
	}
	return env.Items, nil
}

// ParseKinds parses a comma-separated list of resource kinds (service, ingress, pod, pvc).
func ParseKinds(raw string) ([]Kind, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}

	var kinds []Kind
	seen := make(map[Kind]struct{})
	for _, part := range strings.Split(raw, ",") {
		token := strings.ToLower(strings.TrimSpace(part))
		if token == "" {
			continue
		}
		var kind Kind
		switch token {
		case "service", "services", "svc":
			kind = KindService
		case "ingress", "ingresses", "ing":
			kind = KindIngress
		case "pod", "pods", "po":
			kind = KindPod
		case "pvc", "pvcs", "persistentvolumeclaim", "persistentvolumeclaims":
			kind = KindPVC
		default:
			return nil, fmt.Errorf("invalid kind %q (must be service, ingress, pod, or pvc)", strings.TrimSpace(part))
		}
		if _, ok := seen[kind]; ok {
			continue
		}
		seen[kind] = struct{}{}
		kinds = append(kinds, kind)
	}

	if len(kinds) == 0 {
		return nil, fmt.Errorf("invalid kind filter %q (must include at least one of service, ingress, pod, pvc)", raw)
	}
	return kinds, nil
}

func Analyze(state *ClusterState) Report {
	return AnalyzeWithOptions(state, AnalyzeOptions{})
}

func AnalyzeWithOptions(state *ClusterState, opts AnalyzeOptions) Report {
	report := Report{
		Issues: []Issue{},
	}
	if state == nil {
		return report
	}

	runAll := len(opts.Kinds) == 0
	enabled := make(map[Kind]bool, len(opts.Kinds))
	for _, k := range opts.Kinds {
		enabled[k] = true
	}

	svcMap := make(map[resourceKey]Service, len(state.Services))
	for _, svc := range state.Services {
		svcMap[resourceKey{Namespace: svc.Metadata.Namespace, Name: svc.Metadata.Name}] = svc
	}

	epMap := make(map[resourceKey]Endpoints, len(state.Endpoints))
	for _, ep := range state.Endpoints {
		epMap[resourceKey{Namespace: ep.Metadata.Namespace, Name: ep.Metadata.Name}] = ep
	}

	if runAll || enabled[KindService] {
		checkServices(state.Services, epMap, &report)
	}
	if runAll || enabled[KindIngress] {
		checkIngresses(state.Ingresses, svcMap, &report)
	}
	if runAll || enabled[KindPod] {
		checkPods(state.Pods, &report)
	}
	if runAll || enabled[KindPVC] {
		checkPVCs(state.PersistentVolumeClaims, &report)
	}

	sort.Slice(report.Issues, func(i, j int) bool {
		a, b := report.Issues[i], report.Issues[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Reason != b.Reason {
			return a.Reason < b.Reason
		}
		return a.Message < b.Message
	})

	report.Summary.TotalIssues = len(report.Issues)
	for i := range report.Issues {
		if opts.IncludeFixHints && report.Issues[i].FixHint == "" {
			report.Issues[i].FixHint = FixHintForIssue(report.Issues[i])
		}
		switch report.Issues[i].Severity {
		case SeverityError:
			report.Summary.Errors++
		case SeverityWarning:
			report.Summary.Warnings++
		}
	}

	return report
}

// FixHintForIssue returns a concrete kubectl command sequence to diagnose and remediate an issue.
func FixHintForIssue(iss Issue) string {
	name := shellArg(iss.Name)
	ns := nsFlag(iss.Namespace)

	switch iss.Kind {
	case "Service":
		return fmt.Sprintf(
			"kubectl describe svc %s%s && kubectl get endpoints %s%s && kubectl get events%s --field-selector involvedObject.name=%s",
			name, ns, name, ns, ns, name,
		)
	case "Ingress":
		return fmt.Sprintf(
			"kubectl describe ingress %s%s && kubectl get svc%s && kubectl get events%s --field-selector involvedObject.name=%s",
			name, ns, ns, ns, name,
		)
	case "Pod":
		switch iss.Reason {
		case "CrashLoopBackOff", "OOMKilled":
			containerFlag := " --all-containers"
			if c := extractContainerName(iss.Message); c != "" {
				containerFlag = " -c " + shellArg(c)
			}
			return fmt.Sprintf(
				"kubectl logs %s%s%s --previous --tail=100 && kubectl describe pod %s%s && kubectl get events%s --field-selector involvedObject.name=%s",
				name, ns, containerFlag, name, ns, ns, name,
			)
		case "ImagePullBackOff", "ErrImagePull":
			return fmt.Sprintf(
				"kubectl describe pod %s%s && kubectl get events%s --field-selector involvedObject.name=%s",
				name, ns, ns, name,
			)
		default:
			return fmt.Sprintf(
				"kubectl describe pod %s%s && kubectl logs %s%s --all-containers --tail=50 && kubectl get events%s --field-selector involvedObject.name=%s",
				name, ns, name, ns, ns, name,
			)
		}
	case "PersistentVolumeClaim":
		return fmt.Sprintf(
			"kubectl describe pvc %s%s && kubectl get events%s --field-selector involvedObject.name=%s && kubectl get storageclass",
			name, ns, ns, name,
		)
	default:
		kind := strings.ToLower(strings.TrimSpace(iss.Kind))
		if kind == "" {
			kind = "all"
		}
		return fmt.Sprintf(
			"kubectl describe %s %s%s && kubectl get events%s --field-selector involvedObject.name=%s",
			kind, name, ns, ns, name,
		)
	}
}

func nsFlag(ns string) string {
	trimmed := strings.TrimSpace(ns)
	if trimmed == "" {
		return ""
	}
	return " -n " + shellArg(trimmed)
}

func shellArg(val string) string {
	if val == "" {
		return "''"
	}
	for i := 0; i < len(val); i++ {
		c := val[i]
		isSafe := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '-' || c == ':' || c == '/'
		if !isSafe {
			return "'" + strings.ReplaceAll(val, "'", "'\\''") + "'"
		}
	}
	return val
}

func extractContainerName(msg string) string {
	const prefix = `container "`
	idx := strings.Index(msg, prefix)
	if idx < 0 {
		return ""
	}
	rest := msg[idx+len(prefix):]
	end := strings.IndexByte(rest, '"')
	if end <= 0 {
		return ""
	}
	return rest[:end]
}

func severityRank(s Severity) int {
	switch s {
	case SeverityError:
		return 2
	case SeverityWarning:
		return 1
	default:
		return 0
	}
}

// FilterReport returns a copy of report keeping only issues at or above minSeverity.
func FilterReport(report Report, minSeverity Severity) Report {
	minRank := severityRank(minSeverity)
	filtered := make([]Issue, 0, len(report.Issues))
	var errorsCount, warningsCount int

	for _, iss := range report.Issues {
		if severityRank(iss.Severity) < minRank {
			continue
		}
		filtered = append(filtered, iss)
		switch iss.Severity {
		case SeverityError:
			errorsCount++
		case SeverityWarning:
			warningsCount++
		}
	}

	report.Issues = filtered
	report.Summary.TotalIssues = len(filtered)
	report.Summary.Errors = errorsCount
	report.Summary.Warnings = warningsCount
	return report
}

func checkServices(services []Service, epMap map[resourceKey]Endpoints, report *Report) {
	for _, svc := range services {
		svcType := svc.Spec.Type
		if svcType == "" {
			svcType = "ClusterIP"
		}
		// ExternalName services alias DNS and headless services (clusterIP == "None") are often intentionally endpoint-less.
		if svcType == "ExternalName" || strings.EqualFold(svc.Spec.ClusterIP, "None") {
			continue
		}
		if svcType != "ClusterIP" && svcType != "NodePort" && svcType != "LoadBalancer" {
			continue
		}

		report.Summary.ServicesChecked++
		key := resourceKey{Namespace: svc.Metadata.Namespace, Name: svc.Metadata.Name}
		ep, exists := epMap[key]
		if !exists {
			report.Issues = append(report.Issues, Issue{
				Kind:      "Service",
				Namespace: svc.Metadata.Namespace,
				Name:      svc.Metadata.Name,
				Severity:  SeverityError,
				Reason:    "NoReadyEndpoints",
				Message:   fmt.Sprintf("%s service has 0 ready addresses (no matching Endpoints object)", svcType),
			})
			continue
		}

		readyCount := 0
		notReadyCount := 0
		for _, subset := range ep.Subsets {
			readyCount += len(subset.Addresses)
			notReadyCount += len(subset.NotReadyAddresses)
		}
		if readyCount == 0 {
			msg := fmt.Sprintf("%s service has 0 ready addresses", svcType)
			if notReadyCount > 0 {
				msg = fmt.Sprintf("%s service has 0 ready addresses (%d not-ready)", svcType, notReadyCount)
			}
			report.Issues = append(report.Issues, Issue{
				Kind:      "Service",
				Namespace: svc.Metadata.Namespace,
				Name:      svc.Metadata.Name,
				Severity:  SeverityError,
				Reason:    "NoReadyEndpoints",
				Message:   msg,
			})
		}
	}
}

func checkIngresses(ingresses []Ingress, svcMap map[resourceKey]Service, report *Report) {
	for _, ing := range ingresses {
		report.Summary.IngressesChecked++

		var backends []IngressBackend
		if ing.Spec.DefaultBackend != nil {
			backends = append(backends, *ing.Spec.DefaultBackend)
		}
		for _, rule := range ing.Spec.Rules {
			if rule.HTTP == nil {
				continue
			}
			for _, p := range rule.HTTP.Paths {
				backends = append(backends, p.Backend)
			}
		}

		for _, b := range backends {
			svcName, portName, portNum := extractIngressBackend(b)
			if svcName == "" {
				continue
			}
			svc, exists := svcMap[resourceKey{Namespace: ing.Metadata.Namespace, Name: svcName}]
			if !exists {
				report.Issues = append(report.Issues, Issue{
					Kind:      "Ingress",
					Namespace: ing.Metadata.Namespace,
					Name:      ing.Metadata.Name,
					Severity:  SeverityError,
					Reason:    "MissingBackendService",
					Message:   fmt.Sprintf("backend references non-existent Service %q", svcName),
				})
				continue
			}

			if portNum == 0 && portName == "" {
				continue
			}
			if !serviceExposesPort(svc, portName, portNum) {
				portLabel := portName
				if portNum > 0 {
					portLabel = fmt.Sprintf("%d", portNum)
				}
				report.Issues = append(report.Issues, Issue{
					Kind:      "Ingress",
					Namespace: ing.Metadata.Namespace,
					Name:      ing.Metadata.Name,
					Severity:  SeverityError,
					Reason:    "UnmatchedServicePort",
					Message:   fmt.Sprintf("backend Service %q does not expose port %s", svcName, portLabel),
				})
			}
		}
	}
}

func extractIngressBackend(b IngressBackend) (svcName string, portName string, portNumber int32) {
	if b.Service != nil {
		return b.Service.Name, b.Service.Port.Name, b.Service.Port.Number
	}
	if b.ServiceName != "" {
		switch v := b.ServicePort.(type) {
		case float64:
			return b.ServiceName, "", int32(v)
		case int:
			return b.ServiceName, "", int32(v)
		case int32:
			return b.ServiceName, "", v
		case string:
			return b.ServiceName, v, 0
		default:
			return b.ServiceName, "", 0
		}
	}
	return "", "", 0
}

func serviceExposesPort(svc Service, portName string, portNum int32) bool {
	for _, p := range svc.Spec.Ports {
		if portNum > 0 && p.Port == portNum {
			return true
		}
		if portName != "" && p.Name == portName {
			return true
		}
	}
	return false
}

func checkPods(pods []Pod, report *Report) {
	for _, pod := range pods {
		report.Summary.PodsChecked++
		hasContainerIssue := false

		allStatuses := make([]ContainerStatus, 0, len(pod.Status.InitContainerStatuses)+len(pod.Status.ContainerStatuses))
		allStatuses = append(allStatuses, pod.Status.InitContainerStatuses...)
		allStatuses = append(allStatuses, pod.Status.ContainerStatuses...)

		for _, cs := range allStatuses {
			if cs.State.Waiting != nil {
				switch cs.State.Waiting.Reason {
				case "CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull":
					hasContainerIssue = true
					report.Issues = append(report.Issues, Issue{
						Kind:      "Pod",
						Namespace: pod.Metadata.Namespace,
						Name:      pod.Metadata.Name,
						Severity:  SeverityError,
						Reason:    cs.State.Waiting.Reason,
						Message:   fmt.Sprintf("container %q is in %s", cs.Name, cs.State.Waiting.Reason),
					})
				}
			}

			if cs.LastTerminationState.Terminated != nil && cs.LastTerminationState.Terminated.Reason == "OOMKilled" {
				hasContainerIssue = true
				report.Issues = append(report.Issues, Issue{
					Kind:      "Pod",
					Namespace: pod.Metadata.Namespace,
					Name:      pod.Metadata.Name,
					Severity:  SeverityError,
					Reason:    "OOMKilled",
					Message:   fmt.Sprintf("container %q last terminated with OOMKilled (restarts: %d)", cs.Name, cs.RestartCount),
				})
			} else if cs.State.Terminated != nil && cs.State.Terminated.Reason == "OOMKilled" {
				hasContainerIssue = true
				report.Issues = append(report.Issues, Issue{
					Kind:      "Pod",
					Namespace: pod.Metadata.Namespace,
					Name:      pod.Metadata.Name,
					Severity:  SeverityError,
					Reason:    "OOMKilled",
					Message:   fmt.Sprintf("container %q terminated with OOMKilled", cs.Name),
				})
			}
		}

		// Only emit PodNotReady if a container-level failure didn't already explain it and the pod hasn't completed.
		if !hasContainerIssue && pod.Status.Phase != "Succeeded" {
			for _, cond := range pod.Status.Conditions {
				if cond.Type == "Ready" && cond.Status == "False" {
					msg := "pod Ready condition is False"
					if cond.Reason != "" {
						msg = fmt.Sprintf("pod Ready condition is False (%s)", cond.Reason)
					}
					report.Issues = append(report.Issues, Issue{
						Kind:      "Pod",
						Namespace: pod.Metadata.Namespace,
						Name:      pod.Metadata.Name,
						Severity:  SeverityWarning,
						Reason:    "PodNotReady",
						Message:   msg,
					})
					break
				}
			}
		}
	}
}

func checkPVCs(pvcs []PersistentVolumeClaim, report *Report) {
	for _, pvc := range pvcs {
		report.Summary.PVCsChecked++
		if pvc.Status.Phase == "Pending" {
			report.Issues = append(report.Issues, Issue{
				Kind:      "PersistentVolumeClaim",
				Namespace: pvc.Metadata.Namespace,
				Name:      pvc.Metadata.Name,
				Severity:  SeverityWarning,
				Reason:    "PVCPending",
				Message:   "PersistentVolumeClaim is stuck in Pending phase",
			})
		}
	}
}
