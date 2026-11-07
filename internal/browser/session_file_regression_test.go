package browser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func useSessionPath(t *testing.T) string {
	t.Helper()
	old := sessionFile
	sessionFile = filepath.Join(t.TempDir(), ".abyss", "session.json")
	t.Cleanup(func() { sessionFile = old })
	return sessionFile
}

func TestSaveSessionIsPrivate(t *testing.T) {
	path := useSessionPath(t)
	saveSession([]Tab{{URL: "https://example.test/a"}, {URL: "https://example.test/b"}})

	fileInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Errorf("session file mode = %o, want 600", got)
	}
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Errorf("session dir mode = %o, want 700", got)
	}
	if urls := loadSession(); len(urls) != 2 || urls[1] != "https://example.test/b" {
		t.Fatalf("round trip = %v", urls)
	}
}

func TestSaveSessionTightensOldPermissions(t *testing.T) {
	path := useSessionPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"urls":["https://old.test"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	saveSession([]Tab{{URL: "https://new.test"}})

	fileInfo, _ := os.Stat(path)
	dirInfo, _ := os.Stat(filepath.Dir(path))
	if fileInfo.Mode().Perm() != 0o600 || dirInfo.Mode().Perm() != 0o700 {
		t.Errorf("modes = file %o dir %o, want 600/700", fileInfo.Mode().Perm(), dirInfo.Mode().Perm())
	}
}

func TestSaveSessionLeavesNoTempFilesAndKeepsOldDataOnFailure(t *testing.T) {
	path := useSessionPath(t)
	saveSession([]Tab{{URL: "https://first.test"}})
	saveSession([]Tab{{URL: "https://second.test"}})

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "session.json" {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("directory holds %v, want only session.json", names)
	}

	// A write that cannot rename onto the target leaves the old file intact.
	blocked := filepath.Join(filepath.Dir(path), "blocked")
	if err := os.Mkdir(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(blocked, []byte("x")); err == nil {
		t.Fatal("renaming a file over a directory should fail")
	}
	left, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range left {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("temp file %s left behind after failure", e.Name())
		}
	}
	if urls := loadSession(); len(urls) != 1 || urls[0] != "https://second.test" {
		t.Fatalf("session after failed write = %v", urls)
	}
}

func TestLoadSessionSurvivesDamagedFiles(t *testing.T) {
	path := useSessionPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"empty":       {},
		"truncated":   []byte(`{"urls":["https://a.test","htt`),
		"binary":      {0x00, 0xff, 0xfe, 0x01},
		"wrong type":  []byte(`{"urls":"https://a.test"}`),
		"null":        []byte(`null`),
		"only blanks": []byte(`{"urls":["",""]}`),
	}
	for name, content := range cases {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if urls := loadSession(); urls != nil {
			t.Errorf("%s: loadSession = %v, want nil", name, urls)
		}
	}

	// A damaged file does not stop the next save from repairing it.
	if err := os.WriteFile(path, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	saveSession([]Tab{{URL: "https://fixed.test"}})
	if urls := loadSession(); len(urls) != 1 || urls[0] != "https://fixed.test" {
		t.Fatalf("after repair = %v", urls)
	}
}

func TestLoadSessionBoundsSizeAndTabCount(t *testing.T) {
	path := useSessionPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	many := make([]string, 500)
	for i := range many {
		many[i] = "https://example.test/" + strings.Repeat("a", i%5)
	}
	data, _ := json.Marshal(sessionData{URLs: many})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if urls := loadSession(); len(urls) != maxSessionTabs {
		t.Errorf("tab count = %d, want cap %d", len(urls), maxSessionTabs)
	}

	huge := []byte(`{"urls":["` + strings.Repeat("x", maxSessionFileBytes+1) + `"]}`)
	if err := os.WriteFile(path, huge, 0o600); err != nil {
		t.Fatal(err)
	}
	if urls := loadSession(); urls != nil {
		t.Errorf("oversized file accepted: %d urls", len(urls))
	}
}

func TestLoadSessionIgnoresDirectoryAtSessionPath(t *testing.T) {
	path := useSessionPath(t)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if urls := loadSession(); urls != nil {
		t.Fatalf("directory read as session: %v", urls)
	}
}
