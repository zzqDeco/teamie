package httpx

import (
	"encoding/json"
	"os"
	"strings"
)

const defaultBuildInfoPath = "/app/build-info.json"

type buildInfo struct {
	Version string `json:"version"`
	SHA     string `json:"sha"`
}

func init() {
	loadBuildInfo(defaultBuildInfoPath)
}

// loadBuildInfo populates BuildVersion and BuildSHA from a container metadata
// file when they were not explicitly overridden at link time via -ldflags.
// Decoupling release metadata from compiled binaries keeps unchanged Go binary
// layers bit-for-bit identical across releases so BuildKit and ACR reuse them.
func loadBuildInfo(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var info buildInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return
	}
	if BuildVersion == "unreleased" {
		if version := strings.TrimSpace(info.Version); version != "" {
			BuildVersion = version
		}
	}
	if BuildSHA == "unknown" {
		if sha := strings.TrimSpace(info.SHA); sha != "" {
			BuildSHA = sha
		}
	}
}
