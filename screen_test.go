// SPDX-License-Identifier: MIT

package vtemu

import "testing"

func writeLines(t *testing.T, s *Screen, data string) {
	t.Helper()
	if _, err := s.Write([]byte(data)); err != nil {
		t.Fatal(err)
	}
}

func TestBasicTextAndCursor(t *testing.T) {
	s := New(10, 3)
	writeLines(t, s, "hello")
	if got := s.Lines()[0]; got != "hello" {
		t.Fatalf("line = %q", got)
	}
	if x, y := s.Cursor(); x != 5 || y != 0 {
		t.Fatalf("cursor = %d,%d", x, y)
	}
	writeLines(t, s, "\r\nworld")
	lines := s.Lines()
	if lines[0] != "hello" || lines[1] != "world" {
		t.Fatalf("lines = %#v", lines)
	}
	if x, y := s.Cursor(); x != 5 || y != 1 {
		t.Fatalf("cursor = %d,%d", x, y)
	}
}

func TestWrap(t *testing.T) {
	s := New(5, 2)
	writeLines(t, s, "abcdef")
	lines := s.Lines()
	if lines[0] != "abcde" || lines[1] != "f" {
		t.Fatalf("lines = %#v", lines)
	}
}

func TestErase(t *testing.T) {
	s := New(10, 3)
	writeLines(t, s, "abc\r\ndef")
	writeLines(t, s, "\x1b[1;1H\x1b[K")
	lines := s.Lines()
	if lines[0] != "" || lines[1] != "def" {
		t.Fatalf("lines = %#v", lines)
	}
	writeLines(t, s, "\x1b[2J")
	if got := s.Text(); got != "\n\n" {
		t.Fatalf("text = %q", got)
	}
}

func TestCursorMovement(t *testing.T) {
	s := New(10, 4)
	writeLines(t, s, "\x1b[2;3HX")
	if c := s.CellAt(2, 1); c.R != 'X' {
		t.Fatalf("cell = %#v", c)
	}
	writeLines(t, s, "\x1b[A\x1b[2D#")
	if c := s.CellAt(1, 0); c.R != '#' {
		t.Fatalf("cell = %#v", c)
	}
}

func TestSGR(t *testing.T) {
	s := New(10, 2)
	writeLines(t, s, "\x1b[31;1mA\x1b[0mB")
	a := s.CellAt(0, 0)
	if a.Fg.Kind != ColorIndexed || a.Fg.Index != 1 || a.Attr&Bold == 0 {
		t.Fatalf("A = %#v", a)
	}
	b := s.CellAt(1, 0)
	if !b.Fg.IsDefault() || b.Attr != 0 {
		t.Fatalf("B = %#v", b)
	}

	writeLines(t, s, "\x1b[38;5;196mC")
	c := s.CellAt(2, 0)
	if c.Fg.Kind != ColorIndexed || c.Fg.Index != 196 {
		t.Fatalf("C = %#v", c)
	}

	writeLines(t, s, "\x1b[38;2;1;2;3mD")
	d := s.CellAt(3, 0)
	if d.Fg.Kind != ColorRGB || d.Fg.R != 1 || d.Fg.G != 2 || d.Fg.B != 3 {
		t.Fatalf("D = %#v", d)
	}

	writeLines(t, s, "\x1b[38:2::4:5:6mE")
	e := s.CellAt(4, 0)
	if e.Fg.Kind != ColorRGB || e.Fg.R != 4 || e.Fg.G != 5 || e.Fg.B != 6 {
		t.Fatalf("E = %#v", e)
	}

	writeLines(t, s, "\x1b[48;5;17mF")
	f := s.CellAt(5, 0)
	if f.Bg.Kind != ColorIndexed || f.Bg.Index != 17 {
		t.Fatalf("F = %#v", f)
	}
}

func TestWideRunes(t *testing.T) {
	s := New(5, 2)
	writeLines(t, s, "界a")
	if got := s.Lines()[0]; got != "界a" {
		t.Fatalf("line = %q", got)
	}
	c0 := s.CellAt(0, 0)
	c1 := s.CellAt(1, 0)
	c2 := s.CellAt(2, 0)
	if c0.R != '界' || c0.Width != 2 || c1.Width != 0 || c2.R != 'a' {
		t.Fatalf("cells = %#v %#v %#v", c0, c1, c2)
	}
}

func TestSaveRestoreCursor(t *testing.T) {
	s := New(10, 3)
	writeLines(t, s, "a\x1b7bc\x1b8d")
	if got := s.Lines()[0]; got != "adc" {
		t.Fatalf("line = %q", got)
	}
}

func TestScrollRegion(t *testing.T) {
	s := New(5, 4)
	writeLines(t, s, "top\x1b[2;3r\x1b[2;1Hone\r\ntwo\r\nthree")
	lines := s.Lines()
	if lines[0] != "top" {
		t.Fatalf("line 0 = %q", lines[0])
	}
	if lines[1] != "two" || lines[2] != "three" {
		t.Fatalf("region = %#v", lines)
	}
	if lines[3] != "" {
		t.Fatalf("line 3 = %q", lines[3])
	}
}

func TestInsertDeleteLines(t *testing.T) {
	s := New(5, 4)
	writeLines(t, s, "a\r\nb\r\nc")
	writeLines(t, s, "\x1b[2;1H\x1b[L")
	lines := s.Lines()
	if lines[0] != "a" || lines[1] != "" || lines[2] != "b" || lines[3] != "c" {
		t.Fatalf("insert = %#v", lines)
	}
	writeLines(t, s, "\x1b[2;1H\x1b[M")
	lines = s.Lines()
	if lines[0] != "a" || lines[1] != "b" || lines[2] != "c" || lines[3] != "" {
		t.Fatalf("delete = %#v", lines)
	}
}

func TestAltScreen(t *testing.T) {
	s := New(10, 2)
	writeLines(t, s, "main")
	writeLines(t, s, "\x1b[?1049h")
	if got := s.Lines()[0]; got != "" {
		t.Fatalf("alt line = %q", got)
	}
	writeLines(t, s, "alt")
	writeLines(t, s, "\x1b[?1049l")
	if got := s.Lines()[0]; got != "main" {
		t.Fatalf("restored = %q", got)
	}
}

func TestTitle(t *testing.T) {
	s := New(10, 2)
	writeLines(t, s, "\x1b]0;Hello\x07")
	if got := s.Title(); got != "Hello" {
		t.Fatalf("title = %q", got)
	}
	writeLines(t, s, "\x1b]2;World\x1b\\")
	if got := s.Title(); got != "World" {
		t.Fatalf("title = %q", got)
	}
}

func TestDECGraphics(t *testing.T) {
	s := New(10, 2)
	writeLines(t, s, "\x1b(0lqk\x1b(B")
	if got := s.Lines()[0]; got != "┌─┐" {
		t.Fatalf("line = %q", got)
	}
}

func TestResize(t *testing.T) {
	s := New(3, 2)
	writeLines(t, s, "abc")
	s.Resize(5, 3)
	if w, h := s.Size(); w != 5 || h != 3 {
		t.Fatalf("size = %d,%d", w, h)
	}
	if got := s.Lines()[0]; got != "abc" {
		t.Fatalf("line = %q", got)
	}
}

func TestSplitUTF8(t *testing.T) {
	s := New(4, 1)
	writeLines(t, s, string([]byte{0xe7}))
	writeLines(t, s, string([]byte{0x95, 0x8c}))
	if c := s.CellAt(0, 0); c.R != '界' || c.Width != 2 {
		t.Fatalf("cell = %#v", c)
	}
}

func TestSnapshotCopy(t *testing.T) {
	s := New(3, 2)
	writeLines(t, s, "abc")
	snap := s.Snapshot()
	snap.Cells[0][0].R = 'X'
	if c := s.CellAt(0, 0); c.R != 'a' {
		t.Fatalf("original changed: %#v", c)
	}
}

func TestCursorVisibility(t *testing.T) {
	s := New(3, 2)
	if !s.CursorVisible() {
		t.Fatal("cursor should start visible")
	}
	writeLines(t, s, "\x1b[?25l")
	if s.CursorVisible() {
		t.Fatal("cursor should be hidden")
	}
	writeLines(t, s, "\x1b[?25h")
	if !s.CursorVisible() {
		t.Fatal("cursor should be shown")
	}
}
