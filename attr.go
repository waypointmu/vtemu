// SPDX-License-Identifier: MIT

package vtemu

type Attr uint16

const (
	Bold Attr = 1 << iota
	Dim
	Italic
	Underline
	Blink
	Reverse
	Invisible
	Strike
)

type Cell struct {
	R     rune  `json:"r"`
	Fg    Color `json:"fg"`
	Bg    Color `json:"bg"`
	Attr  Attr  `json:"attr,omitempty"`
	Width int   `json:"width"`
}

func (c Cell) Blank() bool {
	return c.R == 0 || c.R == ' '
}
