// Package flags implements the Agent Control Plane FeatureFlags outbound port.
package flags

import "teamie/pkg/httpx"

// Flags loads the feature-flags JSON file via the stat-cached httpx.Flags loader
// and fails closed on invalid or missing revisions.
type Flags struct {
	Path string
}

func (f Flags) Enabled(key string) bool {
	if f.Path == "" {
		return false
	}
	return (httpx.Flags{Path: f.Path}).Enabled(key)
}
