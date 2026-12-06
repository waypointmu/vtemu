// SPDX-License-Identifier: MIT

package vtemu

import (
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

type parserState uint8

const (
	stGround parserState = iota
	stEsc
	stCSI
	stOSC
	stOSCEsc
	stDCS
	stDCSEsc
	stCharset
)

type Screen struct {
	mu sync.RWMutex

	w, h  int
	cells [][]Cell
	x, y  int
	top   int
	bot   int

	fg   Color
	bg   Color
	attr Attr

	saveX, saveY int
	saveFg       Color
	saveBg       Color
	saveAttr     Attr

	wrapPending   bool
	autowrap      bool
	origin        bool
	cursorVisible bool
	newlineMode   bool

	title string
	bell  int

	alt          bool
	mainCells    [][]Cell
	mainX, mainY int
	mainFg       Color
	mainBg       Color
	mainAttr     Attr
	mainWrap     bool

	state       parserState
	csi         []byte
	osc         []byte
	pending     []byte
	charsetSlot byte
	decGraphics bool
}

func New(w, h int) *Screen {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	s := &Screen{w: w, h: h}
	s.reset()
	return s
}

func (s *Screen) reset() {
	s.cells = make([][]Cell, s.h)
	for y := range s.cells {
		s.cells[y] = s.blankRow()
	}
	s.x, s.y = 0, 0
	s.top, s.bot = 0, s.h-1
	s.fg, s.bg = DefaultColor(), DefaultColor()
	s.attr = 0
	s.saveX, s.saveY = 0, 0
	s.saveFg, s.saveBg = DefaultColor(), DefaultColor()
	s.saveAttr = 0
	s.wrapPending = false
	s.autowrap = true
	s.origin = false
	s.cursorVisible = true
	s.newlineMode = false
	s.title = ""
	s.bell = 0
	s.alt = false
	s.mainCells = nil
	s.state = stGround
	s.csi = nil
	s.osc = nil
	s.pending = nil
	s.charsetSlot = 0
	s.decGraphics = false
}

func (s *Screen) blankRow() []Cell {
	row := make([]Cell, s.w)
	for i := range row {
		row[i] = Cell{R: ' ', Bg: s.bg, Width: 1}
	}
	return row
}

func (s *Screen) blank() Cell {
	return Cell{R: ' ', Bg: s.bg, Width: 1}
}

func (s *Screen) Size() (int, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.w, s.h
}

func (s *Screen) Cursor() (int, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.x, s.y
}

func (s *Screen) CursorVisible() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cursorVisible
}

func (s *Screen) Title() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.title
}

func (s *Screen) BellCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.bell
}

func (s *Screen) ResetBell() {
	s.mu.Lock()
	s.bell = 0
	s.mu.Unlock()
}

func (s *Screen) Resize(w, h int) {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if w == s.w && h == s.h {
		return
	}
	cells := make([][]Cell, h)
	for y := range cells {
		cells[y] = make([]Cell, w)
		for x := range cells[y] {
			if y < s.h && x < s.w {
				cells[y][x] = s.cells[y][x]
			} else {
				cells[y][x] = Cell{R: ' ', Width: 1}
			}
		}
	}
	s.w, s.h, s.cells = w, h, cells
	s.top, s.bot = 0, h-1
	s.x = clamp(s.x, 0, w-1)
	s.y = clamp(s.y, 0, h-1)
	s.wrapPending = false
}

func (s *Screen) Write(p []byte) (int, error) {
	n0 := len(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) > 0 {
		p = append(s.pending, p...)
		s.pending = nil
	}
	for i := 0; i < len(p); {
		c := p[i]
		if s.state == stGround && c >= 0x80 {
			if !utf8.FullRune(p[i:]) {
				s.pending = append([]byte(nil), p[i:]...)
				break
			}
			r, n := utf8.DecodeRune(p[i:])
			s.putRune(r)
			i += n
			continue
		}
		i++
		s.feed(c)
	}
	return n0, nil
}

func (s *Screen) feed(c byte) {
	switch s.state {
	case stGround:
		switch {
		case c == 0x1b:
			s.state = stEsc
		case c == '\r':
			s.x = 0
			s.wrapPending = false
		case c == '\n' || c == 0x0b || c == 0x0c:
			if s.newlineMode {
				s.x = 0
			}
			s.index()
			s.wrapPending = false
		case c == '\b':
			if s.x > 0 {
				s.x--
			}
			s.wrapPending = false
		case c == '\t':
			s.x = min((s.x/8+1)*8, s.w-1)
			s.wrapPending = false
		case c == 0x07:
			s.bell++
		case c >= 0x20 && c < 0x7f:
			s.putRune(rune(c))
		}
	case stEsc:
		s.state = stGround
		switch c {
		case '[':
			s.state, s.csi = stCSI, s.csi[:0]
		case ']':
			s.state, s.osc = stOSC, s.osc[:0]
		case 'P':
			s.state = stDCS
		case '(', ')', '*', '+':
			s.state, s.charsetSlot = stCharset, c
		case '7':
			s.saveCursor()
		case '8':
			s.restoreCursor()
		case 'D':
			s.index()
			s.wrapPending = false
		case 'E':
			s.x = 0
			s.index()
			s.wrapPending = false
		case 'M':
			s.reverseIndex()
			s.wrapPending = false
		case 'c':
			s.reset()
		}
	case stCharset:
		s.state = stGround
		if s.charsetSlot == '(' {
			switch c {
			case '0':
				s.decGraphics = true
			case 'A', 'B':
				s.decGraphics = false
			}
		}
	case stCSI:
		if c >= 0x40 && c <= 0x7e {
			s.doCSI(c)
			s.state = stGround
		} else {
			s.csi = append(s.csi, c)
		}
	case stOSC:
		switch c {
		case 0x07:
			s.setTitle(s.osc)
			s.state = stGround
		case 0x1b:
			s.state = stOSCEsc
		default:
			s.osc = append(s.osc, c)
		}
	case stOSCEsc:
		if c == '\\' {
			s.setTitle(s.osc)
			s.state = stGround
		} else {
			s.osc = append(s.osc, 0x1b, c)
			s.state = stOSC
		}
	case stDCS:
		if c == 0x1b {
			s.state = stDCSEsc
		} else if c == 0x07 {
			s.state = stGround
		}
	case stDCSEsc:
		if c == '\\' {
			s.state = stGround
		} else {
			s.state = stDCS
		}
	}
}

func (s *Screen) putRune(r rune) {
	if s.decGraphics && r >= 0x20 && r < 0x7f {
		if m, ok := decGraphics[byte(r)]; ok {
			r = m
		}
	}
	w := runeWidth(r)
	if w == 0 {
		return
	}
	if s.wrapPending && s.autowrap {
		s.x = 0
		s.index()
	}
	s.wrapPending = false
	if w == 2 && s.x == s.w-1 {
		if s.autowrap {
			s.x = 0
			s.index()
		} else {
			s.x = s.w - 2
		}
	}
	if s.x >= s.w {
		s.x = s.w - 1
	}
	s.cells[s.y][s.x] = Cell{R: r, Fg: s.fg, Bg: s.bg, Attr: s.attr, Width: w}
	if w == 2 && s.x+1 < s.w {
		s.cells[s.y][s.x+1] = Cell{Fg: s.fg, Bg: s.bg, Attr: s.attr, Width: 0}
	}
	s.x += w
	if s.x >= s.w {
		s.x = s.w - 1
		s.wrapPending = s.autowrap
	}
}

func (s *Screen) index() {
	if s.y == s.bot {
		s.scrollUp(s.top, s.bot, 1)
	} else if s.y < s.h-1 {
		s.y++
	}
}

func (s *Screen) reverseIndex() {
	if s.y == s.top {
		s.scrollDown(s.top, s.bot, 1)
	} else if s.y > 0 {
		s.y--
	}
}

func (s *Screen) scrollUp(top, bot, n int) {
	if top < 0 {
		top = 0
	}
	if bot >= s.h {
		bot = s.h - 1
	}
	if top > bot {
		return
	}
	for ; n > 0; n-- {
		copy(s.cells[top:bot], s.cells[top+1:bot+1])
		s.cells[bot] = s.blankRow()
	}
}

func (s *Screen) scrollDown(top, bot, n int) {
	if top < 0 {
		top = 0
	}
	if bot >= s.h {
		bot = s.h - 1
	}
	if top > bot {
		return
	}
	for ; n > 0; n-- {
		copy(s.cells[top+1:bot+1], s.cells[top:bot])
		s.cells[top] = s.blankRow()
	}
}

func (s *Screen) saveCursor() {
	s.saveX, s.saveY = s.x, s.y
	s.saveFg, s.saveBg, s.saveAttr = s.fg, s.bg, s.attr
}

func (s *Screen) restoreCursor() {
	s.x, s.y = clamp(s.saveX, 0, s.w-1), clamp(s.saveY, 0, s.h-1)
	s.fg, s.bg, s.attr = s.saveFg, s.saveBg, s.saveAttr
	s.wrapPending = false
}

func (s *Screen) enterAlt() {
	if s.alt {
		return
	}
	s.mainCells = cloneCells(s.cells)
	s.mainX, s.mainY = s.x, s.y
	s.mainFg, s.mainBg, s.mainAttr = s.fg, s.bg, s.attr
	s.mainWrap = s.wrapPending
	s.alt = true
	s.cells = make([][]Cell, s.h)
	for y := range s.cells {
		s.cells[y] = s.blankRow()
	}
	s.x, s.y = 0, 0
	s.top, s.bot = 0, s.h-1
	s.wrapPending = false
}

func (s *Screen) exitAlt() {
	if !s.alt {
		return
	}
	if len(s.mainCells) == s.h && len(s.mainCells[0]) == s.w {
		s.cells = s.mainCells
	}
	s.x, s.y = clamp(s.mainX, 0, s.w-1), clamp(s.mainY, 0, s.h-1)
	s.fg, s.bg, s.attr = s.mainFg, s.mainBg, s.mainAttr
	s.wrapPending = s.mainWrap
	s.alt = false
	s.mainCells = nil
	s.top, s.bot = 0, s.h-1
}

func (s *Screen) setTitle(b []byte) {
	if len(b) >= 2 && (b[0] == '0' || b[0] == '2') && b[1] == ';' {
		b = b[2:]
	}
	s.title = strings.ToValidUTF8(string(b), "\uFFFD")
}

func (s *Screen) doCSI(final byte) {
	if final == 'm' {
		s.doSGR(s.csi)
		return
	}
	private, p := parseCSI(s.csi)
	n := func(i, def int) int {
		if i < len(p) && p[i] != 0 {
			return p[i]
		}
		return def
	}
	switch final {
	case 'A':
		s.moveUp(n(0, 1))
	case 'B':
		s.moveDown(n(0, 1))
	case 'C':
		s.moveRight(n(0, 1))
	case 'D':
		s.moveLeft(n(0, 1))
	case 'E':
		s.moveDown(n(0, 1))
		s.x = 0
	case 'F':
		s.moveUp(n(0, 1))
		s.x = 0
	case 'G':
		s.x = clamp(n(0, 1)-1, 0, s.w-1)
	case 'd':
		s.moveTo(n(0, 1), s.x+1)
	case 'H', 'f':
		s.moveTo(n(0, 1), n(1, 1))
	case 'J':
		s.eraseDisplay(pFirst(p))
	case 'K':
		s.eraseLine(pFirst(p))
	case 'L':
		s.insertLines(n(0, 1))
	case 'M':
		s.deleteLines(n(0, 1))
	case 'P':
		s.deleteChars(n(0, 1))
	case '@':
		s.insertChars(n(0, 1))
	case 'X':
		s.eraseChars(n(0, 1))
	case 'S':
		s.scrollUp(s.top, s.bot, n(0, 1))
	case 'T':
		s.scrollDown(s.top, s.bot, n(0, 1))
	case 'r':
		top := n(0, 1)
		bot := n(1, s.h)
		if top < 1 {
			top = 1
		}
		if bot > s.h {
			bot = s.h
		}
		if top < bot {
			s.top, s.bot = top-1, bot-1
			s.moveTo(1, 1)
		}
	case 'h', 'l':
		s.mode(private, p, final == 'h')
	case 's':
		s.saveCursor()
	case 'u':
		s.restoreCursor()
	}
}

func pFirst(p []int) int {
	if len(p) == 0 {
		return 0
	}
	return p[0]
}

func parseCSI(b []byte) (byte, []int) {
	var private byte
	if len(b) > 0 && (b[0] == '?' || b[0] == '>' || b[0] == '<' || b[0] == '=') {
		private = b[0]
		b = b[1:]
	}
	if len(b) == 0 {
		return private, nil
	}
	s := strings.ReplaceAll(string(b), ":", ";")
	fields := strings.Split(s, ";")
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		if f == "" {
			out = append(out, 0)
			continue
		}
		v, err := strconv.Atoi(f)
		if err != nil {
			v = 0
		}
		out = append(out, v)
	}
	return private, out
}

func (s *Screen) mode(private byte, p []int, on bool) {
	if private != '?' || len(p) == 0 {
		return
	}
	for _, m := range p {
		switch m {
		case 6:
			s.origin = on
			s.moveTo(1, 1)
		case 7:
			s.autowrap = on
			if !on {
				s.wrapPending = false
			}
		case 25:
			s.cursorVisible = on
		case 47, 1047, 1049:
			if on {
				s.enterAlt()
			} else {
				s.exitAlt()
			}
		case 1048:
			if on {
				s.saveCursor()
			} else {
				s.restoreCursor()
			}
		}
	}
}

func (s *Screen) doSGR(b []byte) {
	groups := parseSGRGroups(b)
	var flat []int
	for _, g := range groups {
		if len(g) == 1 {
			flat = append(flat, g[0])
			continue
		}
		s.applySGRGroup(g)
	}
	for i := 0; i < len(flat); i++ {
		v := flat[i]
		switch v {
		case 38, 48:
			if i+1 < len(flat) {
				switch flat[i+1] {
				case 5:
					if i+2 < len(flat) {
						s.setColor(v, IndexedColor(flat[i+2]))
						i += 2
					}
				case 2:
					if i+4 < len(flat) {
						s.setColor(v, RGBColor(clamp8(flat[i+2]), clamp8(flat[i+3]), clamp8(flat[i+4])))
						i += 4
					}
				}
			}
		default:
			s.applySGRValue(v)
		}
	}
}

func parseSGRGroups(b []byte) [][]int {
	if len(b) == 0 {
		return [][]int{{0}}
	}
	var groups [][]int
	for _, part := range strings.Split(string(b), ";") {
		if part == "" {
			groups = append(groups, []int{0})
			continue
		}
		var g []int
		for _, f := range strings.Split(part, ":") {
			if f == "" {
				g = append(g, 0)
				continue
			}
			v, err := strconv.Atoi(f)
			if err != nil {
				v = 0
			}
			g = append(g, v)
		}
		groups = append(groups, g)
	}
	return groups
}

func (s *Screen) applySGRGroup(g []int) {
	if len(g) == 0 {
		return
	}
	switch g[0] {
	case 38, 48:
		if len(g) < 3 {
			return
		}
		switch g[1] {
		case 5:
			s.setColor(g[0], IndexedColor(g[2]))
		case 2:
			if len(g) >= 5 {
				s.setColor(g[0], RGBColor(clamp8(g[len(g)-3]), clamp8(g[len(g)-2]), clamp8(g[len(g)-1])))
			}
		}
	default:
		s.applySGRValue(g[0])
	}
}

func (s *Screen) setColor(code int, c Color) {
	if code == 38 {
		s.fg = c
	} else {
		s.bg = c
	}
}

func (s *Screen) applySGRValue(v int) {
	switch {
	case v == 0:
		s.fg, s.bg, s.attr = DefaultColor(), DefaultColor(), 0
	case v == 1:
		s.attr |= Bold
	case v == 2:
		s.attr |= Dim
	case v == 3:
		s.attr |= Italic
	case v == 4 || v == 21:
		s.attr |= Underline
	case v == 5 || v == 6:
		s.attr |= Blink
	case v == 7:
		s.attr |= Reverse
	case v == 8:
		s.attr |= Invisible
	case v == 9:
		s.attr |= Strike
	case v == 22:
		s.attr &^= Bold | Dim
	case v == 23:
		s.attr &^= Italic
	case v == 24:
		s.attr &^= Underline
	case v == 25:
		s.attr &^= Blink
	case v == 27:
		s.attr &^= Reverse
	case v == 28:
		s.attr &^= Invisible
	case v == 29:
		s.attr &^= Strike
	case v == 39:
		s.fg = DefaultColor()
	case v == 49:
		s.bg = DefaultColor()
	case v >= 30 && v <= 37:
		s.fg = IndexedColor(v - 30)
	case v >= 40 && v <= 47:
		s.bg = IndexedColor(v - 40)
	case v >= 90 && v <= 97:
		s.fg = IndexedColor(v - 90 + 8)
	case v >= 100 && v <= 107:
		s.bg = IndexedColor(v - 100 + 8)
	}
}

func (s *Screen) moveTo(row, col int) {
	if row < 1 {
		row = 1
	}
	if col < 1 {
		col = 1
	}
	if s.origin {
		s.y = clamp(s.top+row-1, s.top, s.bot)
	} else {
		s.y = clamp(row-1, 0, s.h-1)
	}
	s.x = clamp(col-1, 0, s.w-1)
	s.wrapPending = false
}

func (s *Screen) moveUp(n int) {
	minY := 0
	if s.origin {
		minY = s.top
	}
	s.y = clamp(s.y-n, minY, s.h-1)
	s.wrapPending = false
}

func (s *Screen) moveDown(n int) {
	maxY := s.h - 1
	if s.origin {
		maxY = s.bot
	}
	s.y = clamp(s.y+n, 0, maxY)
	s.wrapPending = false
}

func (s *Screen) moveLeft(n int) {
	s.x = clamp(s.x-n, 0, s.w-1)
	s.wrapPending = false
}

func (s *Screen) moveRight(n int) {
	s.x = clamp(s.x+n, 0, s.w-1)
	s.wrapPending = false
}

func (s *Screen) eraseDisplay(mode int) {
	switch mode {
	case 1:
		for y := 0; y < s.y; y++ {
			s.cells[y] = s.blankRow()
		}
		s.eraseRange(s.y, 0, s.x+1)
	case 2, 3:
		for y := range s.cells {
			s.cells[y] = s.blankRow()
		}
	default:
		s.eraseRange(s.y, s.x, s.w)
		for y := s.y + 1; y < s.h; y++ {
			s.cells[y] = s.blankRow()
		}
	}
}

func (s *Screen) eraseLine(mode int) {
	switch mode {
	case 1:
		s.eraseRange(s.y, 0, s.x+1)
	case 2:
		s.cells[s.y] = s.blankRow()
	default:
		s.eraseRange(s.y, s.x, s.w)
	}
}

func (s *Screen) eraseRange(y, from, to int) {
	if y < 0 || y >= s.h {
		return
	}
	from = clamp(from, 0, s.w)
	to = clamp(to, 0, s.w)
	for x := from; x < to; x++ {
		s.cells[y][x] = s.blank()
	}
}

func (s *Screen) eraseChars(n int) {
	s.eraseRange(s.y, s.x, s.x+n)
}

func (s *Screen) insertChars(n int) {
	if n <= 0 {
		return
	}
	n = min(n, s.w-s.x)
	row := s.cells[s.y]
	copy(row[s.x+n:], row[s.x:s.w-n])
	for x := s.x; x < s.x+n; x++ {
		row[x] = s.blank()
	}
}

func (s *Screen) deleteChars(n int) {
	if n <= 0 {
		return
	}
	n = min(n, s.w-s.x)
	row := s.cells[s.y]
	copy(row[s.x:], row[s.x+n:])
	for x := s.w - n; x < s.w; x++ {
		row[x] = s.blank()
	}
}

func (s *Screen) insertLines(n int) {
	if s.y < s.top || s.y > s.bot {
		return
	}
	s.scrollDown(s.y, s.bot, n)
}

func (s *Screen) deleteLines(n int) {
	if s.y < s.top || s.y > s.bot {
		return
	}
	s.scrollUp(s.y, s.bot, n)
}

func (s *Screen) CellAt(x, y int) Cell {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if x < 0 || y < 0 || x >= s.w || y >= s.h {
		return Cell{R: ' ', Width: 1}
	}
	return s.cells[y][x]
}

func (s *Screen) Row(y int) []Cell {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if y < 0 || y >= s.h {
		return nil
	}
	return append([]Cell(nil), s.cells[y]...)
}

func (s *Screen) Cells() [][]Cell {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneCells(s.cells)
}

type Snapshot struct {
	W             int      `json:"w"`
	H             int      `json:"h"`
	X             int      `json:"x"`
	Y             int      `json:"y"`
	CursorVisible bool     `json:"cursorVisible"`
	Title         string   `json:"title"`
	Bell          int      `json:"bell"`
	Cells         [][]Cell `json:"cells"`
}

func (s *Screen) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Snapshot{
		W: s.w, H: s.h, X: s.x, Y: s.y,
		CursorVisible: s.cursorVisible,
		Title:         s.title,
		Bell:          s.bell,
		Cells:         cloneCells(s.cells),
	}
}

func (s *Screen) Lines() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, s.h)
	for y := 0; y < s.h; y++ {
		var b strings.Builder
		for x := 0; x < s.w; x++ {
			c := s.cells[y][x]
			if c.Width == 0 {
				continue
			}
			if c.R == 0 {
				b.WriteByte(' ')
			} else {
				b.WriteRune(c.R)
			}
		}
		out[y] = strings.TrimRight(b.String(), " ")
	}
	return out
}

func (s *Screen) Text() string {
	return strings.Join(s.Lines(), "\n")
}

func cloneCells(in [][]Cell) [][]Cell {
	out := make([][]Cell, len(in))
	for y := range in {
		out[y] = append([]Cell(nil), in[y]...)
	}
	return out
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clamp8(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
