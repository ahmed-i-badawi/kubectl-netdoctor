package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/ahmed-i-badawi/kubectl-netdoctor/internal/doctor"
)

var version = "0.3.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// Exit codes: 0 when clean (or issues without --fail-on-issues), 1 on runtime/check failure, 2 on invalid flags.
func run(args []string, stdout, stderr io.Writer) int {
	var (
		namespace     string
		allNamespaces bool
		inputDir      string
		format        string
		minSeverity   string
		onlyKind      string
		htmlReport    string
		fixHints      bool
		failOnIssues  bool
		showVersion   bool
	)

	fs := flag.NewFlagSet("kubectl-netdoctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&namespace, "n", "", "Kubernetes namespace to inspect")
	fs.StringVar(&namespace, "namespace", "", "Kubernetes namespace to inspect")
	fs.BoolVar(&allNamespaces, "A", false, "Inspect all namespaces")
	fs.BoolVar(&allNamespaces, "all-namespaces", false, "Inspect all namespaces")
	fs.StringVar(&inputDir, "input-dir", "", "Load cluster JSON fixtures from a directory instead of calling kubectl")
	fs.StringVar(&format, "format", "table", "Output format: table or json")
	fs.StringVar(&minSeverity, "min-severity", string(doctor.SeverityWarning), "Minimum issue severity to report: warning or error")
	fs.StringVar(&onlyKind, "only-kind", "", "Comma-separated list of resource kinds to check: service,ingress,pod,pvc")
	fs.BoolVar(&fixHints, "fix-hints", false, "Print concrete kubectl remediation commands for each issue")
	fs.StringVar(&htmlReport, "html-report", "", "Write a self-contained dark-mode HTML cluster health dashboard to path")
	fs.BoolVar(&failOnIssues, "fail-on-issues", false, "Exit with code 1 if any issues are detected")
	fs.BoolVar(&showVersion, "version", false, "Print version information and exit")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	if showVersion {
		fmt.Fprintf(stdout, "kubectl-netdoctor %s\n", version)
		return 0
	}

	format = strings.ToLower(strings.TrimSpace(format))
	if format != "table" && format != "json" {
		fmt.Fprintf(stderr, "error: invalid --format %q (must be table or json)\n", format)
		return 2
	}

	minSeverity = strings.ToLower(strings.TrimSpace(minSeverity))
	if minSeverity != string(doctor.SeverityWarning) && minSeverity != string(doctor.SeverityError) {
		fmt.Fprintf(stderr, "error: invalid --min-severity %q (must be warning or error)\n", minSeverity)
		return 2
	}

	kinds, err := doctor.ParseKinds(onlyKind)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	var state *doctor.ClusterState

	if inputDir != "" {
		state, err = doctor.LoadFromDir(inputDir)
		if err == nil && namespace != "" && !allNamespaces {
			state = state.FilterNamespace(namespace)
		}
	} else {
		state, err = doctor.LoadFromKubectl(namespace, allNamespaces)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	report := doctor.FilterReport(
		doctor.AnalyzeWithOptions(state, doctor.AnalyzeOptions{
			Kinds:           kinds,
			IncludeFixHints: fixHints,
		}),
		doctor.Severity(minSeverity),
	)

	if strings.TrimSpace(htmlReport) != "" {
		if err := doctor.WriteHTMLReport(htmlReport, report); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}

	switch format {
	case "json":
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(stderr, "error encoding json: %v\n", err)
			return 1
		}
	case "table":
		renderTable(stdout, report, fixHints)
	}

	if failOnIssues && report.Summary.TotalIssues > 0 {
		return 1
	}
	return 0
}

func renderTable(w io.Writer, report doctor.Report, fixHints bool) {
	if len(report.Issues) == 0 {
		fmt.Fprintln(w, "No issues found.")
	} else {
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "KIND\tNAMESPACE\tNAME\tSEVERITY\tREASON\tMESSAGE")
		for _, iss := range report.Issues {
			ns := iss.Namespace
			if ns == "" {
				ns = "-"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
				iss.Kind, ns, iss.Name, iss.Severity, iss.Reason, iss.Message)
		}
		_ = tw.Flush()

		if fixHints {
			fmt.Fprintln(w, "\nFix hints:")
			for _, iss := range report.Issues {
				target := iss.Name
				if iss.Namespace != "" {
					target = iss.Namespace + "/" + iss.Name
				}
				hint := iss.FixHint
				if hint == "" {
					hint = doctor.FixHintForIssue(iss)
				}
				fmt.Fprintf(w, "  [%s %s (%s)]\n    %s\n", iss.Kind, target, iss.Reason, hint)
			}
		}
	}

	fmt.Fprintf(
		w,
		"\nSummary: checked %d services, %d ingresses, %d pods, %d pvcs | issues: %d (%d errors, %d warnings)\n",
		report.Summary.ServicesChecked,
		report.Summary.IngressesChecked,
		report.Summary.PodsChecked,
		report.Summary.PVCsChecked,
		report.Summary.TotalIssues,
		report.Summary.Errors,
		report.Summary.Warnings,
	)
}
