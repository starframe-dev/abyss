package browser

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// headlessLoadTimeout bounds the whole headless load (fetch, scripts, assets).
// It does not interrupt a script that never returns; see SPEC.md.
const headlessLoadTimeout = 60 * time.Second

// headlessRender loads pageURL through the same pipeline as an interactive tab
// (fetch, parse, JavaScript, external CSS, images, layout, render) and returns
// the ANSI rows. The JS runtime created for the page is closed before return.
//
// Remaining differences from the TUI: there is no event loop, so timers do not
// fire and no input is delivered; zoom is fixed at 1.
func headlessRender(ctx context.Context, pageURL string, width int) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, headlessLoadTimeout)
	defer cancel()

	const headlessTabID = 0
	defer closeJSCContextForTab(headlessTabID)

	switch msg := loadPageContext(ctx, pageURL, width)().(type) {
	case PageLoadedMsg:
		return msg.ANSI, nil
	case PageErrorMsg:
		return nil, msg.Err
	default:
		return nil, fmt.Errorf("unexpected load result %T", msg)
	}
}

// HeadlessDump loads pageURL with the interactive pipeline and writes the
// resulting ANSI art to outputPath. It does not start the TUI; useful for
// deterministic E2E checks via PTY-less test runners.
func HeadlessDump(pageURL string, width int, outputPath string) {
	resetImageCache()

	ansiLines, err := headlessRender(context.Background(), pageURL, width)
	if err != nil {
		fmt.Fprintln(os.Stderr, "headless dump: load:", err)
		os.Exit(1)
	}

	dump := strings.Join(ansiLines, "\n")
	if err := os.WriteFile(outputPath, []byte(dump), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "headless dump: write:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "headless dump: %d bytes -> %s\n", len(dump), outputPath)
}
