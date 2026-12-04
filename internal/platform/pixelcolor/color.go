// Package pixelcolor provides renderer-neutral RGB colors with an unset state.
package pixelcolor

import "fmt"

type Color struct {
	R, G, B uint8
	IsSet   bool
}

func Transparent() Color {
	return Color{}
}

func RGB(r, g, b uint8) Color {
	return Color{R: r, G: g, B: b, IsSet: true}
}

func (c Color) String() string {
	if !c.IsSet {
		return "transparent"
	}
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}
