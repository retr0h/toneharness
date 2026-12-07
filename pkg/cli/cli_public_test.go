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

package cli_test

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/cli"
)

type HelpPublicTestSuite struct {
	suite.Suite
}

// TestRenderTheHelpPage covers the help page, and a writer that stops
// partway.
//
// One method and one table, so a case is a row rather than a file.
func (s *HelpPublicTestSuite) TestRenderTheHelpPage() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// Lays out a help page.
			name: "render",
			then: func() {
				tests := []struct {
					name     string
					help     cli.Help
					contains []string
					absent   []string
				}{
					{
						name: "every section there is",
						help: cli.Help{
							Name:        "toneharness presets make",
							Description: "Build a preset.\n\nFrom a rig.",
							Usage:       "toneharness presets make [flags]",
							Commands:    []cli.Item{{Name: "list", Description: "list them"}},
							Flags:       []cli.Item{{Name: "--id string", Description: "which one"}},
							Footer:      "Run --help for more.",
						},
						contains: []string{
							"toneharness presets make", "Build a preset.", "USAGE",
							"COMMANDS", "list", "FLAGS", "--id string", "Run --help for more.",
						},
					},
					{
						name:     "a command with neither subcommands nor flags",
						help:     cli.Help{Usage: "toneharness"},
						contains: []string{"USAGE"},
						absent:   []string{"COMMANDS", "FLAGS"},
					},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						var out bytes.Buffer

						s.Require().NoError(tt.help.Render(&out))

						for _, want := range tt.contains {
							s.Require().Contains(out.String(), want)
						}

						for _, unwanted := range tt.absent {
							s.Require().NotContains(out.String(), unwanted)
						}
					})
				}
			},
		},
		{
			// A page nobody can read. Each section is a separate write, so a
			// writer failing at any point must surface rather than leaving a
			// half-rendered page and a success. Ten writes make a complete
			// page: title, description, three headings with a row each, the
			// footer, and the closing newline.
			name: "render reports a writer that fails",
			then: func() {
				full := cli.Help{
					Name:        "n",
					Description: "d",
					Usage:       "u",
					Commands:    []cli.Item{{Name: "c"}},
					Flags:       []cli.Item{{Name: "f"}},
					Footer:      "foot",
				}

				for i := range 10 {
					s.Run(fmt.Sprintf("after %d writes", i), func() {
						s.Require().Error(full.Render(&failAfter{n: i}))
					})
				}
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestSetTheme covers picking one by name.
//
// The language itself is private: how a table is drawn and what a colour
// resolves to belong to whoever draws them. What is public is picking a theme
// and the two marks a command needs, because those are the things a command
// configures rather than paints.
func (s *HelpPublicTestSuite) TestSetTheme() {
	restore := cli.ActiveTheme().Name
	defer func() { cli.SetTheme(restore) }()

	tests := []struct {
		name  string
		theme string
		want  bool
	}{
		{name: "one there is", theme: "tube", want: true},
		{name: "one there is not", theme: "no such theme"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Equal(tt.want, cli.SetTheme(tt.theme))

			if tt.want {
				s.Require().Equal(tt.theme, cli.ActiveTheme().Name)
			}
		})
	}
}

// TestThemeNames covers listing what there is to pick from.
//
// The default comes first, because a help page shows it that way and a flag
// that offered them in map order would shuffle between runs.
func (s *HelpPublicTestSuite) TestThemeNames() {
	got := cli.ThemeNames()

	s.Require().NotEmpty(got)
	s.Require().Equal(cli.ThemeNames(), got)

	for _, name := range got {
		s.Require().True(cli.SetTheme(name), "%s is offered but unknown", name)
	}

	s.Require().True(cli.SetTheme(got[0]))
}

// TestFailurePrefix covers the mark that goes in front of an error line.
//
// Whatever reports the error prints it; this is what makes that line read in
// this project's voice rather than the framework's.
func (s *HelpPublicTestSuite) TestFailurePrefix() {
	var buf bytes.Buffer

	s.Require().NotEmpty(cli.FailurePrefix(&buf))
}

// TestBanner covers the heading a help page opens with.
func (s *HelpPublicTestSuite) TestBanner() {
	var buf bytes.Buffer

	s.Require().NotEmpty(cli.Banner(&buf))
}

func TestHelpPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(HelpPublicTestSuite))
}

// failAfter fails once it has accepted n writes, so a page written in parts
// can be failed at each seam.
type failAfter struct {
	n int
	c int
}

func (w *failAfter) Write(
	p []byte,
) (int, error) {
	w.c++
	if w.c > w.n {
		return 0, errors.New("boom")
	}

	return len(p), nil
}
