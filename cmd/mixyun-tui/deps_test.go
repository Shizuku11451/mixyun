package main

import (
	"os/exec"
	"strings"
	"testing"
)

// TestNoMyGoOrGUIDeps ensures cmd/mixyun-tui stays completely free of MyGo,
// GTK, WebKit, and WebView dependencies.
func TestNoMyGoOrGUIDeps(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, out)
	}
	forbidden := []string{
		"github.com/egoist/mygo",
		"internal/app",
		"gtk",
		"webkit",
		"webview",
	}
	for _, dep := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		low := strings.ToLower(strings.TrimSpace(dep))
		for _, bad := range forbidden {
			if strings.Contains(low, bad) {
				t.Errorf("cmd/mixyun-tui must not depend on %q, found %s", bad, dep)
			}
		}
	}
}
