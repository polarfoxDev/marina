package version

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The frontend's package.json version must follow the app version in the
// VERSION file: the web UI shows it in its header. Bump both together.
func TestFrontendVersionMatchesVERSION(t *testing.T) {
	raw, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatalf("read VERSION: %v", err)
	}
	want := strings.TrimSpace(string(raw))

	data, err := os.ReadFile("../../web/package.json")
	if err != nil {
		t.Fatalf("read web/package.json: %v", err)
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		t.Fatalf("parse web/package.json: %v", err)
	}

	if pkg.Version != want {
		t.Fatalf("web/package.json version is %q but VERSION is %q -- update web/package.json when bumping VERSION", pkg.Version, want)
	}
}
