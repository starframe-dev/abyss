package layout

import (
	"testing"

	"github.com/starframe-dev/abyss/internal/features/css"
	"github.com/starframe-dev/abyss/internal/features/dom"
	"github.com/starframe-dev/abyss/internal/platform/cellmetrics"
	"github.com/stretchr/testify/require"
)

// google.com puts its two submit buttons side by side in one centered
// container. Both are inputs and must share a row.
func TestSubmitButtonsShareOneRow(t *testing.T) {
	doc := dom.Parse(`<body><div><input type="submit" value="Поиск в Google"><input type="submit" value="Мне повезёт!"></div></body>`)
	box := Build(doc, css.Compute(doc), 200*cellmetrics.WidthPx)
	buttons := findAllTags(box, "input")
	require.Len(t, buttons, 2)
	require.Equal(t, buttons[0].Content.Y, buttons[1].Content.Y, "buttons must share one row")
}
