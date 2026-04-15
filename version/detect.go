package version

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Masterminds/semver/v3"
)

type PackageJSON struct {
	Engines struct {
		Node string `json:"node"`
	} `json:"engines"`
}

// FromPackageJSON extracts the minimum Node.js version that satisfies the engines.node range.
// Returns nil if not specified or invalid.
func FromPackageJSON(dir string) (*semver.Version, error) {
	path := filepath.Join(dir, "package.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var pkg PackageJSON
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil, err
	}
	nodeVer := strings.TrimSpace(pkg.Engines.Node)
	if nodeVer == "" || nodeVer == "*" {
		return nil, nil
	}
	// Handle common range patterns like "^16.0.0", ">=14.0.0", "16.x"
	return minVersionFromRange(nodeVer)
}

// minVersionFromRange returns the minimum version that satisfies a semver range.
// For simplicity, it handles common Node.js patterns; for full accuracy use a solver.
func minVersionFromRange(rangeStr string) (*semver.Version, error) {
	// Remove whitespace and 'v' prefix
	rangeStr = strings.TrimSpace(rangeStr)
	rangeStr = strings.TrimPrefix(rangeStr, "v")

	// If it looks like a simple version (e.g., "16.0.0"), return it directly
	if v, err := semver.NewVersion(rangeStr); err == nil {
		return v, nil
	}

	// Handle "^x.y.z" -> minimum is x.y.z
	if strings.HasPrefix(rangeStr, "^") {
		v, err := semver.NewVersion(rangeStr[1:])
		if err == nil {
			return v, nil
		}
	}

	// Handle "~x.y.z" -> minimum is x.y.z
	if strings.HasPrefix(rangeStr, "~") {
		v, err := semver.NewVersion(rangeStr[1:])
		if err == nil {
			return v, nil
		}
	}

	// Handle ">=x.y.z" -> minimum is x.y.z
	if strings.HasPrefix(rangeStr, ">=") {
		v, err := semver.NewVersion(rangeStr[2:])
		if err == nil {
			return v, nil
		}
	}

	// Handle ">x.y.z" -> minimum is next patch after x.y.z (simplified: use x.y.z+1)
	if strings.HasPrefix(rangeStr, ">") {
		v, err := semver.NewVersion(rangeStr[1:])
		if err == nil {
			// Increment patch
			inc := v.IncPatch()
			return &inc, nil
		}
	}

	// Handle "x.y.z - a.b.c" -> use first version
	parts := strings.Split(rangeStr, "-")
	if len(parts) == 2 {
		v, err := semver.NewVersion(strings.TrimSpace(parts[0]))
		if err == nil {
			return v, nil
		}
	}

	// Fallback: try to parse as a version by stripping non-numeric prefixes
	// e.g., "14.x" -> "14.0.0"
	if strings.Contains(rangeStr, "x") || strings.Contains(rangeStr, "X") {
		base := strings.ReplaceAll(strings.ReplaceAll(rangeStr, "x", "0"), "X", "0")
		v, err := semver.NewVersion(base)
		if err == nil {
			return v, nil
		}
	}

	// If we cannot determine minimum, return error
	return nil, nil
}
