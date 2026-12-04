package integration

import (
	"regexp"
	"strings"
	"testing"

	"github.com/mattn/go-runewidth"
	"github.com/starframe-dev/abyss/internal/features/ascii"
	"github.com/starframe-dev/abyss/internal/features/css"
	"github.com/starframe-dev/abyss/internal/features/dom"
	"github.com/starframe-dev/abyss/internal/features/layout"
	"github.com/starframe-dev/abyss/internal/features/render"
	"github.com/starframe-dev/abyss/internal/platform/cellmetrics"
	"github.com/stretchr/testify/require"
)

// sgrPattern matches SGR escape sequences; they occupy no terminal cells.
var sgrPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func TestLayoutRenderRepresentativePagesAlignAndClip(t *testing.T) {
	const columns = 24
	const viewport = columns * cellmetrics.WidthPx
	pages := []struct {
		name string
		html string
		css  string
		want []string
	}{
		{
			name: "flex nested blocks and wide text",
			html: `<html><body><main><section class="flex"><div>左側</div><div>right pane</div></section><article><p>Nested block content wraps cleanly</p><p>outside-visible-marker</p></article></main></body></html>`,
			css:  `.flex { display: flex; } .flex > div { width: 100px; } article { padding: 2px; }`,
			want: []string{"左側", "right pane", "Nested block", "outside-visible-marker"},
		},
		{
			name: "grid table ansi and viewport clipping",
			html: `<html><body><div class="grid"><div>grid-A</div><div>grid-B</div></div><table><tr><td>row-one</td><td>行二</td></tr></table><p class="styled">ANSI styled text</p><p>` + strings.Repeat("W", 90) + `</p></body></html>`,
			css:  `.grid { display: grid; grid-template-columns: 1fr 1fr; } .styled { color: #ff0000; background-color: #eeeeee; }`,
			want: []string{"grid-A", "grid-B", "row-one", "行二", "ANSI styled text"},
		},
	}

	for _, page := range pages {
		t.Run(page.name, func(t *testing.T) {
			doc := dom.Parse(page.html)
			require.NotNil(t, doc)
			styles := css.ComputeWithExternalAtWidth(doc, []string{page.css}, viewport)
			tree := layout.Build(doc, styles, viewport)
			require.NotNil(t, tree)
			fb := render.Render(tree, viewport)
			plain := ascii.Render(fb, tree, columns)
			ansi := ascii.RenderANSI(fb, tree, columns)
			require.NotEmpty(t, plain)
			require.Equal(t, len(plain), len(ansi))
			for row := range plain {
				require.Equal(t, columns, runewidth.StringWidth(plain[row]), "plain row %d", row)
				visibleANSI := sgrPattern.ReplaceAllString(ansi[row], "")
				require.Equal(t, columns, runewidth.StringWidth(visibleANSI), "ANSI row %d", row)
				for _, line := range []string{plain[row], visibleANSI} {
					for _, marker := range page.want {
						if strings.Contains(line, marker) {
							// A complete marker must fit in the viewport; clipping never
							// expands a rendered row beyond its terminal cell budget.
							require.LessOrEqual(t, runewidth.StringWidth(line), columns)
						}
					}
				}
			}
			joined := strings.Join(plain, "\n")
			for _, marker := range page.want {
				require.Contains(t, joined, marker)
			}
			long := strings.Repeat("W", 90)
			if strings.Contains(page.html, long) {
				require.NotContains(t, joined, long, "content wider than viewport must wrap or clip")
			}
		})
	}
}
