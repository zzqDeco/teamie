package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func restoreBuildMetadata(t *testing.T, version, sha string) {
	t.Helper()
	origVersion, origSHA := BuildVersion, BuildSHA
	BuildVersion, BuildSHA = version, sha
	t.Cleanup(func() {
		BuildVersion, BuildSHA = origVersion, origSHA
	})
}

func TestLoadBuildInfoPopulatesDefaultsAndVersionEndpoint(t *testing.T) {
	restoreBuildMetadata(t, "unreleased", "unknown")

	path := filepath.Join(t.TempDir(), "build-info.json")
	if err := os.WriteFile(path, []byte(`{"version":"v0.5.4","sha":"0123456789abcdef0123456789abcdef01234567"}`+"\n"), 0o644); err != nil {
		t.Fatalf("write build-info: %v", err)
	}

	loadBuildInfo(path)

	if BuildVersion != "v0.5.4" {
		t.Fatalf("BuildVersion = %q, want %q", BuildVersion, "v0.5.4")
	}
	if BuildSHA != "0123456789abcdef0123456789abcdef01234567" {
		t.Fatalf("BuildSHA = %q, want expected SHA", BuildSHA)
	}

	mux := http.NewServeMux()
	Operations(mux, func(*http.Request) error { return nil })
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/version", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /version status = %d, want 200", rec.Code)
	}
	var got buildInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode /version: %v", err)
	}
	if got.Version != "v0.5.4" || got.SHA != "0123456789abcdef0123456789abcdef01234567" {
		t.Fatalf("/version returned %+v, want v0.5.4 and expected SHA", got)
	}
}

func TestLoadBuildInfoPreservesExplicitLdflagsOverride(t *testing.T) {
	restoreBuildMetadata(t, "v9.9.9-custom", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")

	path := filepath.Join(t.TempDir(), "build-info.json")
	if err := os.WriteFile(path, []byte(`{"version":"v0.5.4","sha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`), 0o644); err != nil {
		t.Fatalf("write build-info: %v", err)
	}

	loadBuildInfo(path)

	if BuildVersion != "v9.9.9-custom" {
		t.Fatalf("BuildVersion = %q, want explicit override preserved", BuildVersion)
	}
	if BuildSHA != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("BuildSHA = %q, want explicit override preserved", BuildSHA)
	}
}

func TestLoadBuildInfoIgnoresMissingOrMalformedFiles(t *testing.T) {
	restoreBuildMetadata(t, "unreleased", "unknown")

	loadBuildInfo(filepath.Join(t.TempDir(), "does-not-exist.json"))
	if BuildVersion != "unreleased" || BuildSHA != "unknown" {
		t.Fatalf("missing file mutated metadata: version=%q sha=%q", BuildVersion, BuildSHA)
	}

	badPath := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(badPath, []byte(`{not valid json`), 0o644); err != nil {
		t.Fatalf("write malformed file: %v", err)
	}
	loadBuildInfo(badPath)
	if BuildVersion != "unreleased" || BuildSHA != "unknown" {
		t.Fatalf("malformed file mutated metadata: version=%q sha=%q", BuildVersion, BuildSHA)
	}

	blankPath := filepath.Join(t.TempDir(), "blank.json")
	if err := os.WriteFile(blankPath, []byte(`{"version":"   ","sha":""}`), 0o644); err != nil {
		t.Fatalf("write blank file: %v", err)
	}
	loadBuildInfo(blankPath)
	if BuildVersion != "unreleased" || BuildSHA != "unknown" {
		t.Fatalf("blank metadata mutated defaults: version=%q sha=%q", BuildVersion, BuildSHA)
	}
}
