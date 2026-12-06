// SPDX-License-Identifier: MIT

package vtemu

type ColorKind uint8

const (
	ColorDefault ColorKind = iota
	ColorIndexed
	ColorRGB
)

type Color struct {
	Kind  ColorKind `json:"kind"`
	Index uint8     `json:"index,omitempty"`
	R     uint8     `json:"r,omitempty"`
	G     uint8     `json:"g,omitempty"`
	B     uint8     `json:"b,omitempty"`
}

func DefaultColor() Color { return Color{} }

func IndexedColor(i int) Color { return Color{Kind: ColorIndexed, Index: uint8(i)} }

func RGBColor(r, g, b uint8) Color { return Color{Kind: ColorRGB, R: r, G: g, B: b} }

func (c Color) IsDefault() bool { return c.Kind == ColorDefault }
