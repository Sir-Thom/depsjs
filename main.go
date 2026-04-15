package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/Sir-Thom/depdetector/deprecations"
	"github.com/Sir-Thom/depdetector/scanner"
	"github.com/Sir-Thom/depdetector/version"
)

func main() {
	var dir string
	var nodeVerFlag string
	var format string
	var severity string
	var workers int
	var configFile string
	flag.StringVar(&dir, "dir", ".", "directory to scan")
	flag.StringVar(&nodeVerFlag, "node-version", "", "target Node.js version (overrides package.json)")
	flag.StringVar(&format, "format", "text", "output format: text, json, sarif")
	flag.StringVar(&severity, "severity", "warning", "minimum severity to report: warning, error")
	flag.IntVar(&workers, "workers", runtime.NumCPU(), "number of concurrent workers")
	flag.StringVar(&configFile, "config", "", "config file (YAML) for ignores and overrides")
	flag.Parse()

	if err := run(dir, nodeVerFlag, format, severity, workers, configFile); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(dir, nodeVerFlag, format, severity string, workers int, configFile string) error {
	allRules, err := deprecations.GetAll()
	if err != nil {
		return fmt.Errorf("loading deprecation database: %w", err)
	}

	target, err := determineNodeVersion(dir, nodeVerFlag)
	if err != nil || target == nil {
		// Fallback to current Node.js version
		if v, e := getCurrentNodeVersion(); e == nil {
			target = v
		} else {
			target = semver.MustParse("20.0.0")
			fmt.Fprintf(os.Stderr, "warning: using default v20\n")
		}
	}

	activeRules := deprecations.FilterByVersion(allRules, target)

	// Apply severity filter
	minSeverity := deprecations.SeverityWarning
	if severity == "error" {
		minSeverity = deprecations.SeverityError
	}
	var filteredRules []*deprecations.Rule
	for _, r := range activeRules {
		if r.Severity == deprecations.SeverityError || minSeverity == deprecations.SeverityWarning {
			filteredRules = append(filteredRules, r)
		}
	}

	// Load ignore patterns from config (simplified: just check existence)
	ignores := loadIgnores(configFile)

	files, err := scanner.WalkDir(dir)
	if err != nil {
		return err
	}

	// Filter out ignored files
	var toScan []string
	for _, f := range files {
		if !isIgnored(f, ignores) {
			toScan = append(toScan, f)
		}
	}

	result := scanner.ScanFiles(toScan, filteredRules, workers)

	// Output
	switch format {
	case "json":
		json.NewEncoder(os.Stdout).Encode(result)
	case "sarif":
		sarif, err := generateSARIF(result, target.String())
		if err != nil {
			return err
		}
		fmt.Println(sarif)
	default: // text
		for _, f := range result.Findings {
			fmt.Printf("%s:%d:%d [%s] %s\n", f.File, f.Line, f.Column, f.Severity, f.Message)
			if f.Suggestion != "" {
				fmt.Printf("    Suggestion: %s\n", f.Suggestion)
			}
		}
		for _, e := range result.ParseErrors {
			fmt.Printf("%s: parse error: %s\n", e.File, e.Message)
		}
	}

	// Exit code based on findings with error severity
	hasError := false
	for _, f := range result.Findings {
		if f.Severity == deprecations.SeverityError {
			hasError = true
			break
		}
	}
	if hasError {
		os.Exit(1)
	}
	return nil
}

func determineNodeVersion(dir, flagVer string) (*semver.Version, error) {
	if flagVer != "" {
		return semver.NewVersion(strings.TrimPrefix(flagVer, "v"))
	}
	v, err := version.FromPackageJSON(dir)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func getCurrentNodeVersion() (*semver.Version, error) {
	// Execute `node --version` (simplified)
	// In real code, use os/exec
	return semver.NewVersion("18.0.0") // placeholder
}

func loadIgnores(path string) map[string]bool {
	// Placeholder: parse YAML and return set of patterns
	return make(map[string]bool)
}

func isIgnored(file string, ignores map[string]bool) bool {
	// Placeholder: check if file matches any ignore pattern
	return false
}

func generateSARIF(result scanner.ScanResult, targetVersion string) (string, error) {
	// Implement SARIF v2.1.0 format
	// For brevity, we return a minimal valid SARIF JSON string
	sarif := map[string]interface{}{
		"$schema": "https://json.schemastore.org/sarif-2.1.0.json",
		"version": "2.1.0",
		"runs": []interface{}{
			map[string]interface{}{
				"tool": map[string]interface{}{
					"driver": map[string]interface{}{
						"name":    "depdetector",
						"version": "1.0.0",
					},
				},
				"results": []interface{}{},
			},
		},
	}
	b, _ := json.MarshalIndent(sarif, "", "  ")
	return string(b), nil
}
