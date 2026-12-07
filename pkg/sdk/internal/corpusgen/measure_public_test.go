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

package corpusgen_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/internal/corpusgen"
)

// MeasurePublicTestSuite covers reading a corpus into statistics.
type MeasurePublicTestSuite struct {
	suite.Suite
}

// TestMeasureADirectoryThatIsNotThere covers measuring without the skip in
// front of it, which is what a caller of Measure gets.
func (s *MeasurePublicTestSuite) TestMeasureADirectoryThatIsNotThere() {
	cat, err := catalog.Open(filepath.Join("testdata", "catalog.json"))
	s.Require().NoError(err)

	_, err = corpusgen.Measure(corpusgen.Options{
		CorpusDir: filepath.Join("testdata", "nope"),
	}, cat)

	s.Require().ErrorContains(err, "searching")
}

// TestEngaged counts the chains that have one of a kind switched on.
//
// Once per chain, however many are on. A chain carrying three drives with one
// engaged used its drive, and the question is whether the player left any of
// them doing something rather than how many.
//
// Its own corpus, not the one TestTwice reads: these presets exist to be counted
// a particular way and dropping them in beside those moved a count that test
// reasons about preset by preset.
//
// `twodrives.hlx` has its drives on, `mixeddrive.hlx` one on and one off, and
// `offdrive.hlx` its only drive off.
func (s *MeasurePublicTestSuite) TestEngaged() {
	tests := []struct {
		name    string
		of      catalog.Category
		chains  int
		engaged int
	}{
		{
			// Three chains hold a drive and two have one running. The one
			// with its only drive switched off does not count, and the one
			// with a drive on and a drive off does.
			name:    "a kind most chains run",
			of:      catalog.CategoryDrive,
			chains:  3,
			engaged: 2,
		},
		{
			// Every fixture's cabinet is on, so holding one and running one
			// are the same number here.
			name:    "a kind every chain runs",
			of:      catalog.CategoryCab,
			chains:  3,
			engaged: 3,
		},
	}

	cat, err := catalog.Open(filepath.Join("testdata", "catalog.json"))
	s.Require().NoError(err)

	got, err := corpusgen.Measure(corpusgen.Options{
		CorpusDir: filepath.Join("testdata", "engaged"),
	}, cat)
	s.Require().NoError(err)

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := got.Grammar["bass"].Categories[tt.of]

			s.Require().Equal(tt.chains, c.Chains)
			s.Require().Equal(tt.engaged, c.Engaged)
		})
	}
}

// TestTwice counts the chains that hold two of a kind in one series run.
//
// Per run on purpose, and the split case is the one worth having: two drives
// either side of a parallel split is not two in series, and counting it as one
// read bass cab at 16.3% where the real figure is zero. The fixture corpus
// holds `twodrives.hlx`, which is 05C's shape, and `splitdrives.hlx`, which is
// the same two blocks arranged so they are not in series with each other.
func (s *MeasurePublicTestSuite) TestTwice() {
	tests := []struct {
		name  string
		of    catalog.Category
		twice int
	}{
		{
			// Two fixtures, one repeat. `twodrives.hlx` holds its two drives
			// in one run and `splitdrives.hlx` holds the same two blocks
			// either side of a parallel split, so they are not in series with
			// each other and do not count. That second fixture is the whole
			// point of the case: counting it would be reading evidence for a
			// chain nothing here can write, which is how a first measurement
			// of this put bass cab at 16.3% where the real figure is zero.
			name:  "a kind one chain doubles in series",
			of:    catalog.CategoryDrive,
			twice: 1,
		},
		{
			// No fixture holds two cabinets in one run.
			name:  "a kind no chain doubles",
			of:    catalog.CategoryCab,
			twice: 0,
		},
	}

	cat, err := catalog.Open(filepath.Join("testdata", "catalog.json"))
	s.Require().NoError(err)

	// Its own corpus, not the suite's: these two presets exist to be counted
	// a particular way, and dropping them into the shared fixture moved the
	// sample sizes a neighbouring case reasons about block by block.
	got, err := corpusgen.Measure(corpusgen.Options{
		CorpusDir: filepath.Join("testdata", "repeats"),
	}, cat)
	s.Require().NoError(err)

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Equal(tt.twice, got.Grammar["bass"].Categories[tt.of].Twice)
		})
	}
}

func TestMeasurePublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(MeasurePublicTestSuite))
}
