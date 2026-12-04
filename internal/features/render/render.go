// Package render draws a layout tree into a pixel framebuffer.
package render

import (
	"image"
	"sort"

	"github.com/starframe-dev/abyss/internal/features/asciirender"
	"github.com/starframe-dev/abyss/internal/features/css"
	"github.com/starframe-dev/abyss/internal/features/layout"
	"github.com/starframe-dev/abyss/internal/platform/cellmetrics"
	"github.com/starframe-dev/abyss/internal/platform/framebuffer"
)

// ImageProvider returns a decoded image for the given src URL, or nil if
// the image is not available. Render uses it to convert <img> boxes into
// ASCII art with original colors. Callers wire this up at startup.
var ImageProvider func(src string) image.Image

// Render draws a layout tree into a framebuffer.
func Render(tree *layout.LayoutBox, viewportWidth int) *framebuffer.Framebuffer {
	if tree == nil {
		return framebuffer.New(1, 1)
	}

	// Collect all boxes with their z-index
	var boxes []*layout.LayoutBox
	collectBoxes(tree, &boxes)

	// Calculate offset to ensure nothing is negative
	minX, minY := calculateOffset(boxes)

	// Shift tree coordinates
	shiftTree(tree, -minX, -minY)

	// Calculate required framebuffer height
	height := calculateHeight(tree)
	fb := framebuffer.New(viewportWidth, height)

	// Use body background color, default to white
	bgColor := css.RGB(255, 255, 255)
	if tree != nil && tree.Style.BackgroundColor.IsSet {
		bgColor = tree.Style.BackgroundColor
	}
	fb.Clear(bgColor)

	// Sort by z-index (lower first). Preserve DOM preorder for equal z-indexes
	// so descendants paint over their ancestors according to normal paint order.
	sort.SliceStable(boxes, func(i, j int) bool {
		return boxes[i].Style.ZIndex < boxes[j].Style.ZIndex
	})

	// Draw each box
	for _, box := range boxes {
		drawBox(fb, box)
	}

	return fb
}

func calculateOffset(boxes []*layout.LayoutBox) (float64, float64) {
	minX, minY := 0.0, 0.0
	for _, box := range boxes {
		if box.Margin.X < minX {
			minX = box.Margin.X
		}
		if box.Margin.Y < minY {
			minY = box.Margin.Y
		}
	}
	return minX, minY
}

func calculateHeight(box *layout.LayoutBox) int {
	maxY := int(box.Margin.Y + box.Margin.Height)
	for _, child := range box.Children {
		ch := calculateHeight(child)
		if ch > maxY {
			maxY = ch
		}
	}
	return maxY
}

func shiftTree(box *layout.LayoutBox, offX, offY float64) {
	box.Content.X += offX
	box.Content.Y += offY
	box.Padding.X += offX
	box.Padding.Y += offY
	box.Border.X += offX
	box.Border.Y += offY
	box.Margin.X += offX
	box.Margin.Y += offY
	for i := range box.TextLines {
		box.TextLines[i].X += offX
		box.TextLines[i].Y += offY
	}
	for _, child := range box.Children {
		shiftTree(child, offX, offY)
	}
}

func collectBoxes(box *layout.LayoutBox, boxes *[]*layout.LayoutBox) {
	*boxes = append(*boxes, box)
	for _, child := range box.Children {
		collectBoxes(child, boxes)
	}
}

func drawBox(fb *framebuffer.Framebuffer, box *layout.LayoutBox) {
	style := box.Style

	// Background
	if style.BackgroundColor.IsSet {
		fb.DrawRoundedRect(
			box.Border.X, box.Border.Y,
			box.Border.Width, box.Border.Height,
			style.BorderRadiusTopLeft.Resolve(box.Border.Width),
			style.BorderRadiusTopRight.Resolve(box.Border.Width),
			style.BorderRadiusBottomRight.Resolve(box.Border.Width),
			style.BorderRadiusBottomLeft.Resolve(box.Border.Width),
			style.BackgroundColor,
		)
	} else if box.Node != nil && (box.Node.TagName == "input" || box.Node.TagName == "textarea") && box.Border.Height > 0 {
		// Text fields need a visible surface even when empty, otherwise the
		// search box disappears from the page. The corners are a half-height
		// radius, so the field reads as a pill like the browser search box.
		radius := box.Border.Height / 2
		fb.DrawRoundedRect(
			box.Border.X, box.Border.Y,
			box.Border.Width, box.Border.Height,
			radius, radius, radius, radius,
			css.RGB(241, 243, 244),
		)
	} else if box.Node != nil && box.Node.TagName == "img" {
		if cells := quantizeImageBox(box); cells != nil {
			drawAsciiCells(fb, box, cells)
		} else if box.Style.Position != css.PositionAbsolute {
			// Terminal fallback for raster images: reserve a visible neutral panel.
			// Absolutely positioned icons are skipped so they cannot cover content
			// underneath them (e.g. the search field on google.com).
			placeholder := css.RGB(226, 232, 240)
			fb.DrawRoundedRect(
				box.Border.X, box.Border.Y,
				box.Border.Width, box.Border.Height,
				4, 4, 4, 4,
				placeholder,
			)
		}
	}

	// Border
	if style.BorderTop.Style != css.BorderNone || style.BorderRight.Style != css.BorderNone ||
		style.BorderBottom.Style != css.BorderNone || style.BorderLeft.Style != css.BorderNone {
		fb.DrawBorder(
			box.Border.X, box.Border.Y, box.Border.Width, box.Border.Height,
			style.BorderTop.Width, style.BorderRight.Width,
			style.BorderBottom.Width, style.BorderLeft.Width,
			style.BorderTop.Color, style.BorderRight.Color,
			style.BorderBottom.Color, style.BorderLeft.Color,
		)
	}
}

// quantizeImageBox converts the image referenced by an <img> layout box into
// an ASCII cell grid sized to the box content area. The result is cached on
// the box so ascii.Render can use the same characters.
func quantizeImageBox(box *layout.LayoutBox) [][]asciirender.Cell {
	if box.Node == nil {
		return nil
	}
	if box.AsciiCells != nil {
		return toAsciiCells(box.AsciiCells)
	}
	if ImageProvider == nil {
		return nil
	}
	src := box.Node.GetAttr("src")
	if src == "" {
		return nil
	}
	img := ImageProvider(src)
	if img == nil {
		return nil
	}

	widthCells := int(box.Content.Width) / cellmetrics.WidthPx
	if widthCells < 1 {
		widthCells = 1
	}
	// Use the laid-out box height, not the alt-text placeholder: a one-line
	// placeholder would squash the picture into a single terminal row.
	heightCells := int(box.Content.Height) / cellmetrics.HeightPx
	if heightCells < 1 {
		heightCells = 1
	}

	bg := css.RGB(226, 232, 240)
	if box.Style.BackgroundColor.IsSet {
		bg = box.Style.BackgroundColor
	}
	grid := asciirender.Quantize(img, asciirender.Options{
		Columns: widthCells,
		Rows:    heightCells,
		BGColor: bg,
	})
	box.AsciiCells = fromAsciiCells(grid)
	// layoutImage seeds TextLines with the "[image] alt" placeholder. Once real
	// ASCII cells exist that placeholder must go, otherwise the text overlay is
	// painted on top of the picture and erases its left columns.
	box.TextLines = nil
	return grid
}

func toAsciiCells(grid [][]layout.ImageCell) [][]asciirender.Cell {
	if grid == nil {
		return nil
	}
	converted := make([][]asciirender.Cell, len(grid))
	for rowIndex, row := range grid {
		converted[rowIndex] = make([]asciirender.Cell, len(row))
		for cellIndex, cell := range row {
			converted[rowIndex][cellIndex] = asciirender.Cell{Char: cell.Char, FG: cell.FG, BG: cell.BG}
		}
	}
	return converted
}

func fromAsciiCells(grid [][]asciirender.Cell) [][]layout.ImageCell {
	if grid == nil {
		return nil
	}
	converted := make([][]layout.ImageCell, len(grid))
	for rowIndex, row := range grid {
		converted[rowIndex] = make([]layout.ImageCell, len(row))
		for cellIndex, cell := range row {
			converted[rowIndex][cellIndex] = layout.ImageCell{Char: cell.Char, FG: cell.FG, BG: cell.BG}
		}
	}
	return converted
}

// drawAsciiCells paints the pre-quantized ASCII grid into the framebuffer.
// Each cell fills its slice of the box in pixels, so one cell spans one
// terminal column and row once the framebuffer is sampled.
func drawAsciiCells(fb *framebuffer.Framebuffer, box *layout.LayoutBox, grid [][]asciirender.Cell) {
	if len(grid) == 0 {
		return
	}
	startX := int(box.Border.X)
	startY := int(box.Border.Y)
	cellW := box.Border.Width / float64(len(grid[0]))
	if cellW < 1 {
		cellW = 1
	}
	cellH := box.Border.Height / float64(len(grid))
	if cellH < 1 {
		cellH = 1
	}
	for r, row := range grid {
		for c, cell := range row {
			x0 := startX + int(float64(c)*cellW)
			y0 := startY + int(float64(r)*cellH)
			w := int(cellW)
			if x0+w > fb.Width {
				w = fb.Width - x0
			}
			if w < 1 {
				continue
			}
			if cell.FG.IsSet {
				fb.FillRect(float64(x0), float64(y0), float64(w), cellH, cell.FG)
			}
		}
	}
}
