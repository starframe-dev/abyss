package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const parityPage = `<!doctype html><html><head>
<link rel="stylesheet" href="/site.css">
<style>h1{color:#0000ff}</style>
</head><body>
<h1 id="title">Static title</h1>
<p id="out">pending</p>
<script>
  document.getElementById('title').textContent = 'Script title';
  window.addEventListener('load', function () {
    document.getElementById('out').textContent = 'loaded:' + document.readyState;
  });
</script>
</body></html>`

func stripANSILines(lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = string(stripANSI([]byte(line)))
	}
	return out
}

func parityServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/site.css":
			w.Header().Set("Content-Type", "text/css")
			_, _ = w.Write([]byte("h1{color:#ff0000}"))
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(parityPage))
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// TestHeadlessMatchesInteractiveLoad checks that a headless render of a page
// with scripts and mixed stylesheets is identical to the interactive load.
func TestHeadlessMatchesInteractiveLoad(t *testing.T) {
	server := parityServer(t)
	const width = 80

	interactive, ok := loadPageContext(context.Background(), server.URL, width)().(PageLoadedMsg)
	if !ok {
		t.Fatal("interactive load failed")
	}
	closeJSCContextForTab(0)

	headless, err := headlessRender(context.Background(), server.URL, width)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := strings.Join(headless, "\n"), strings.Join(interactive.ANSI, "\n"); got != want {
		t.Fatalf("headless output differs from interactive output\nheadless:\n%s\ninteractive:\n%s", got, want)
	}
	text := strings.Join(stripANSILines(headless), "\n")
	for _, want := range []string{"Script title", "loaded:complete"} {
		if !strings.Contains(text, want) {
			t.Errorf("headless output lacks %q (scripts did not run):\n%s", want, text)
		}
	}
	if strings.Contains(text, "Static title") || strings.Contains(text, "pending") {
		t.Errorf("headless output shows pre-script content:\n%s", text)
	}
}

func TestHeadlessReleasesItsJSRuntime(t *testing.T) {
	server := parityServer(t)
	if _, err := headlessRender(context.Background(), server.URL, 60); err != nil {
		t.Fatal(err)
	}
	jsLifecycleMu.Lock()
	_, leaked := jsRuntimes[0]
	active := jsRuntimeActive
	jsLifecycleMu.Unlock()
	if leaked || active {
		t.Fatalf("headless left a JS runtime behind (stored=%v active=%v)", leaked, active)
	}
}

func TestHeadlessReportsLoadErrorsAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := headlessRender(ctx, "http://127.0.0.1:1/", 60); err == nil {
		t.Fatal("cancelled context must produce an error")
	}
	if _, err := headlessRender(context.Background(), "http://127.0.0.1:1/", 60); err == nil {
		t.Fatal("unreachable host must produce an error")
	}
}
