package deprecations

import (
	"embed"
	"encoding/json"
	"sync"

	"github.com/Masterminds/semver/v3"
)

//go:embed deprecations.json
var rulesFS embed.FS

var (
	once     sync.Once
	allRules []*Rule
	loadErr  error
)

type Severity string

const (
	SeverityWarning Severity = "warning"
	SeverityError   Severity = "error"
)

type Rule struct {
	Pattern         string   `json:"pattern"`
	DeprecatedSince string   `json:"deprecatedSince"`
	RemovedIn       string   `json:"removedIn,omitempty"` // version where API is removed
	Message         string   `json:"message"`
	Severity        Severity `json:"severity,omitempty"` // computed based on target version
}

func load() ([]*Rule, error) {
	data, err := rulesFS.ReadFile("deprecations.json")
	if err != nil {
		return nil, err
	}
	var rules []*Rule
	if err := json.Unmarshal(data, &rules); err != nil {
		return nil, err
	}
	return rules, nil
}

func GetAll() ([]*Rule, error) {
	once.Do(func() {
		allRules, loadErr = load()
	})
	return allRules, loadErr
}

// FilterByVersion returns rules that are deprecated in the target version or earlier.
// It also sets Severity based on whether the API is removed in the target version.
func FilterByVersion(rules []*Rule, targetVer *semver.Version) []*Rule {
	var filtered []*Rule
	for _, r := range rules {
		depVer, err := semver.NewVersion(r.DeprecatedSince)
		if err != nil {
			continue
		}
		if targetVer.LessThan(depVer) {
			continue // not deprecated yet for this target
		}

		// Copy rule to avoid modifying original
		rule := *r

		// Determine severity: error if removed in or before target version
		if r.RemovedIn != "" {
			remVer, err := semver.NewVersion(r.RemovedIn)
			if err == nil && (targetVer.GreaterThan(remVer) || targetVer.Equal(remVer)) {
				rule.Severity = SeverityError
			} else {
				rule.Severity = SeverityWarning
			}
		} else {
			rule.Severity = SeverityWarning
		}

		filtered = append(filtered, &rule)
	}
	return filtered
}
