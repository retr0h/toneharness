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
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/cli/internal/paint"
)

type UIPublicTestSuite struct {
	suite.Suite
}

// TestSectionRender lays out a titled table.
func (s *UIPublicTestSuite) TestSectionRender() {
	tests := []struct {
		name     string
		section  paint.Section
		contains []string
		silent   bool
	}{
		{
			name: "a table under a title",
			section: paint.Section{
				Title:   "Songs",
				Detail:  "128 slots",
				Headers: []string{"slot", "name"},
				Rows:    [][]string{{"01A", "Claptone"}},
				Summary: "1 of 128",
			},
			contains: []string{"Songs", "128 slots", "SLOT", "01A", "1 of 128"},
		},
		{
			name:     "nothing to show, and something to say about it",
			section:  paint.Section{Title: "Songs", Empty: "no presets"},
			contains: []string{"no presets"},
		},
		{name: "nothing to say at all", section: paint.Section{}, silent: true},
		{
			name:     "rows with neither headers nor a summary",
			section:  paint.Section{Rows: [][]string{{"a", "b"}}},
			contains: []string{"a"},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var out bytes.Buffer

			s.Require().NoError(tt.section.Render(&out))

			if tt.silent {
				s.Require().Empty(out.String())

				return
			}

			for _, want := range tt.contains {
				s.Require().Contains(out.String(), want)
			}
		})
	}
}

// TestSectionRenderReportsAWriterThatFails covers a writer failing at each
// point a section writes.
func (s *UIPublicTestSuite) TestSectionRenderReportsAWriterThatFails() {
	full := paint.Section{
		Title: "t", Detail: "d",
		Headers: []string{"h"}, Rows: [][]string{{"r"}}, Summary: "s",
	}

	tests := []struct {
		name    string
		section paint.Section
		after   int
	}{
		{name: "on the title", section: full},
		{name: "on the headers", section: full, after: 1},
		{name: "on the rows", section: full, after: 2},
		{name: "on the summary", section: full, after: 3},
		{
			name:    "on what it says instead of rows",
			section: paint.Section{Title: "t", Empty: "none"},
			after:   1,
		},
		{
			name:    "on rows with no title above them",
			section: paint.Section{Rows: [][]string{{"r"}}},
			after:   1,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Error(tt.section.Render(&failAfter{ok: tt.after}))
		})
	}
}

// TestDetailRender lays out a titled list of fields.
func (s *UIPublicTestSuite) TestDetailRender() {
	var out bytes.Buffer

	s.Require().NoError(paint.Detail{
		Title:    "Mike Dirnt",
		Subtitle: "mike-dirnt",
		Fields: []paint.Field{
			{Label: "amp", Value: "Ampeg SVT"},
			{Label: "cab", Value: "unknown", Muted: true},
		},
		Note: "unverified",
	}.Render(&out))

	for _, want := range []string{
		"Mike Dirnt", "mike-dirnt", "amp", "Ampeg SVT", "unknown", "unverified",
	} {
		s.Require().Contains(out.String(), want)
	}
}

// TestDetailRenderReportsAWriterThatFails covers a writer failing at each
// point a detail writes.
func (s *UIPublicTestSuite) TestDetailRenderReportsAWriterThatFails() {
	full := paint.Detail{
		Title: "t", Subtitle: "s",
		Fields: []paint.Field{{Label: "l", Value: "v"}}, Note: "n",
	}

	for i := range 4 {
		s.Run(fmt.Sprintf("after %d writes", i), func() {
			s.Require().Error(full.Render(&failAfter{ok: i}))
		})
	}
}

// TestTableCases covers painting a table, and a writer that stops partway.
//
// One method and one table, so a case is a row rather than a file.
func (s *UIPublicTestSuite) TestTableCases() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// Lays rows out in columns.
			name: "table",
			then: func() {
				tests := []struct {
					name      string
					rows      [][]string
					align     []lipgloss.Position
					aligned   bool
					sameWidth bool
					contains  string
					silent    bool
				}{
					{
						name: "columns that line up",
						rows: [][]string{
							{"a", "1", "end"},
							{"bbbb", "22", "end"},
						},
						align:   []lipgloss.Position{lipgloss.Left, lipgloss.Right},
						aligned: true,
					},
					{
						// A styled cell is measured by what it shows rather than by the
						// escapes around it.
						name: "a cell somebody painted",
						rows: [][]string{
							{lipgloss.NewStyle().
								Foreground(lipgloss.Color("#ffa032")).Render("ab"), "x"},
							{"abcd", "y"},
						},
						sameWidth: true,
					},
					{
						name:     "rows of different lengths",
						rows:     [][]string{{"a"}, {"bb", "cc"}},
						contains: "cc",
					},
					{name: "no rows at all", silent: true},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						var out bytes.Buffer

						s.Require().NoError(paint.Table(&out, tt.rows, tt.align))

						if tt.silent {
							s.Require().Empty(out.String())

							return
						}

						lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")

						if tt.contains != "" {
							s.Require().Contains(out.String(), tt.contains)
						}

						if tt.sameWidth {
							s.Require().Equal(lipgloss.Width(lines[0]), lipgloss.Width(lines[1]))
						}

						if !tt.aligned {
							return
						}

						s.Require().Len(lines, 2)

						// A right-aligned column ends at the same offset on both lines.
						s.Require().Equal(
							strings.Index(lines[0], "1")+1, strings.Index(lines[1], "22")+2)

						// The last column starts at the same offset on both lines.
						s.Require().Equal(
							strings.Index(lines[0], "end"), strings.Index(lines[1], "end"))

						// Nothing trails a line.
						for _, l := range lines {
							s.Require().Equal(l, strings.TrimRight(l, " "))
						}
					})
				}
			},
		},
		{
			// A row nobody can read.
			name: "table reports a writer that fails",
			then: func() {
				err := paint.Table(&failAfter{}, [][]string{{"a"}}, nil)

				s.Require().Error(err)
				s.Require().Contains(err.Error(), "writing row")
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

func TestUIPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(UIPublicTestSuite))
}

// failAfter fails once it has accepted ok writes, so a caller writing several
// times can be failed at a chosen point.
type failAfter struct {
	ok int
	n  int
}

func (w *failAfter) Write(
	p []byte,
) (int, error) {
	w.n++
	if w.n > w.ok {
		return 0, errors.New("boom")
	}

	return len(p), nil
}
