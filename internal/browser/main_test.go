package browser

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain keeps every test away from the real ~/.abyss/session.json.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "abyss-browser-test-")
	if err != nil {
		panic(err)
	}
	sessionFile = filepath.Join(dir, ".abyss", "session.json")
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
