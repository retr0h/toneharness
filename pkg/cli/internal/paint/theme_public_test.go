// Copyright (c) 2026 John Dewey

// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:

// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.

// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

package paint_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/cli/internal/paint"
)

type ThemePublicTestSuite struct {
	suite.Suite
}

func (s *ThemePublicTestSuite) TearDownTest() {
	paint.SetTheme("tube")
}

// TestRoles covers every colour a theme names.
func (s *ThemePublicTestSuite) TestRoles() {
	var out bytes.Buffer

	tests := []struct {
		name string
		call func() string
	}{
		{"mute", func() string { return paint.Mute(&out, "x") }},
		{"accent", func() string { return paint.Accent(&out, "x") }},
		{"ok", func() string { return paint.OK(&out, "x") }},
		{"err", func() string { return paint.Err(&out, "x") }},
		{"info", func() string { return paint.Info(&out, "x") }},
		{"title", func() string { return paint.Title(&out, "x") }},
		{
			// A *os.File gets its own renderer so NO_COLOR and TTY detection
			// apply to the sink actually written to, not to stdout.
			"a sink with a renderer of its own",
			func() string { return paint.Mute(os.Stderr, "x") },
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Contains(tt.call(), "x")
		})
	}
}

// TestHeading shouts a column name.
func (s *ThemePublicTestSuite) TestHeading() {
	s.Require().Equal("SLOT", paint.Heading(&bytes.Buffer{}, "slot"))
}

// TestBanner names the tool.
func (s *ThemePublicTestSuite) TestBanner() {
	got := paint.Banner(&bytes.Buffer{})

	s.Require().Len(strings.Split(strings.TrimRight(got, "\n"), "\n"), 2)
	// The E carries a middle bar, so it is not the same glyph as the C.
	s.Require().NotEqual(
		glyph(got, 3), glyph(got, 7),
		"E and C must be distinguishable")
}

// glyph returns the nth space-separated letter of a two-line banner.
func glyph(
	banner string,
	n int,
) string {
	lines := strings.Split(strings.TrimRight(banner, "\n"), "\n")

	return strings.Fields(lines[0])[n] + strings.Fields(lines[1])[n]
}

// TestSuccessAndFailure covers the two marks a command ends with. A buffer is
// not a terminal, so lipgloss emits no escapes and the marks degrade to words
// rather than vanishing.
func (s *ThemePublicTestSuite) TestSuccessAndFailure() {
	var out bytes.Buffer

	tests := []struct {
		name string
		got  string
		want string
	}{
		{name: "a command that worked", got: paint.Success(&out, "done"), want: "[ok] done"},
		{name: "one that did not", got: paint.Failure(&out, "broke"), want: "[err] broke"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Equal(tt.want, tt.got)
		})
	}
}

// TestFailurePrefix is the mark on its own, for an error to be printed
// behind.
func (s *ThemePublicTestSuite) TestFailurePrefix() {
	s.Require().Equal("[err]", paint.FailurePrefix(&bytes.Buffer{}))
}

// TestSetTheme picks a theme by name.
func (s *ThemePublicTestSuite) TestSetTheme() {
	tests := []struct {
		name  string
		theme string
		want  bool
	}{
		{name: "the default", theme: "tube", want: true},
		{name: "a different case", theme: "TUBE", want: true},
		{name: "surrounded by space", theme: "  tube  ", want: true},
		{name: "one nobody registered", theme: "chartreuse"},
		{name: "nothing at all"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Equal(tt.want, paint.SetTheme(tt.theme))
		})
	}
}

// TestActiveTheme names what is in use, and what could be.
func (s *ThemePublicTestSuite) TestActiveTheme() {
	s.Require().Equal("tube", paint.ActiveTheme().Name)
	s.Require().Equal([]string{"tube"}, paint.ThemeNames())
}

func TestThemePublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ThemePublicTestSuite))
}
