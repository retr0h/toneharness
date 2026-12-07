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

package catalog_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/sdk/catalog"
)

type TypesPublicTestSuite struct {
	suite.Suite
}

// TestTrusted covers Trusted, which reports whether a value carrying this
// provenance may be relied on for a preset handed to a user.
//
// One method and one table, so a case is a row rather than a file.
func (s *TypesPublicTestSuite) TestTrusted() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			name: "trusted accepts everything but assumed",
			then: func() {
				for _, p := range []catalog.Provenance{
					catalog.ProvOfficial,
					catalog.ProvMeasured,
					catalog.ProvObserved,
					catalog.ProvInherited,
				} {
					s.Require().True(p.Trusted(), "%s should be trusted", p)
				}
			},
		},
		{
			name: "trusted rejects assumed",
			then: func() {
				s.Require().False(catalog.ProvAssumed.Trusted())
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

func (s *TypesPublicTestSuite) TestProvenanceValuesAreDistinct() {
	all := []catalog.Provenance{
		catalog.ProvOfficial,
		catalog.ProvMeasured,
		catalog.ProvObserved,
		catalog.ProvInherited,
		catalog.ProvAssumed,
	}

	seen := make(map[catalog.Provenance]bool, len(all))
	for _, p := range all {
		s.Require().False(seen[p], "duplicate provenance %q", p)
		seen[p] = true
	}
}

// TestSourceAtAndDestinationAt covers finding a routing position by name.
//
// By name because the number belongs to the device family and the name does
// not: "USB 5/6" means the same thing on every Helix and is a different index
// on some of them, so a hardcoded number is right on one pedal and silently
// wrong on the next.
func (s *TypesPublicTestSuite) TestSourceAtAndDestinationAt() {
	cat := &catalog.Catalog{
		Sources: []string{"Multi (Guitar, Aux, Variax)", "Guitar", "Aux", "USB 1/2"},
		Destinations: []string{
			`Multi (1/4", XLR, Digital, USB 1/2)`, `1/4"`, "XLR", "USB 1/2", "USB 5/6",
		},
	}

	s.Run("a source by its own spelling", func() {
		at, ok := cat.SourceAt("Guitar")
		s.Require().True(ok)
		s.Require().Equal(1, at)
	})

	s.Run("a destination by its own spelling", func() {
		at, ok := cat.DestinationAt("USB 5/6")
		s.Require().True(ok)
		s.Require().Equal(4, at)
	})

	s.Run("case does not matter", func() {
		at, ok := cat.SourceAt("aux")
		s.Require().True(ok)
		s.Require().Equal(2, at)

		at, ok = cat.DestinationAt("usb 1/2")
		s.Require().True(ok)
		s.Require().Equal(3, at)
	})

	s.Run("the entry that has cost an evening", func() {
		// The label names USB and an HX Stomp's Multi does not carry it, so a
		// preset left on 0 sends nothing up the cable however loud the chain.
		at, ok := cat.DestinationAt(`Multi (1/4", XLR, Digital, USB 1/2)`)
		s.Require().True(ok)
		s.Require().Zero(at)
	})

	s.Run("a name this device does not list", func() {
		_, ok := cat.SourceAt("USB 5/6")
		s.Require().False(ok, "a Stomp takes no chain input from USB 5/6")

		at, ok := cat.DestinationAt("S/PDIF")
		s.Require().False(ok)
		s.Require().Zero(at, "and the position is not a usable answer")
	})

	s.Run("a catalog carrying no routing at all", func() {
		bare := &catalog.Catalog{}

		_, ok := bare.SourceAt("Guitar")
		s.Require().False(ok)

		_, ok = bare.DestinationAt(`1/4"`)
		s.Require().False(ok)
	})
}

// TestLEDColour covers naming a colour by its position, and a colour this
// catalog does not know.
//
// One method and one table, so a case is a row rather than a file.
func (s *TypesPublicTestSuite) TestLEDColour() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			name: "names a colour by its position",
			then: func() {
				// The order is the contract: a device sends the position, not the name.
				// Two of these are confirmed against hardware — a switch set to Green in
				// HX Edit reports 6, and one set to Violet reports 9.
				c, err := catalog.BuiltIn()
				s.Require().NoError(err)

				for n, want := range map[int]string{0: "auto color", 6: "green", 9: "violet"} {
					got, ok := c.LEDColour(n)

					s.Require().True(ok, "%d", n)
					s.Require().Equal(want, got, "colour %d", n)
				}
			},
		},
		{
			name: "a colour this catalog does not know",
			then: func() {
				// A device on newer firmware may know colours the release this was
				// generated from did not.
				c := &catalog.Catalog{LEDColours: []string{"auto color"}}

				for _, n := range []int{-1, 1, 999} {
					_, ok := c.LEDColour(n)

					s.Require().False(ok, "%d", n)
				}
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestSymbol names a model by where it sits in the device's own table.
func (s *TypesPublicTestSuite) TestSymbol() {
	tests := []struct {
		name string
		// a table holding nothing, rather than this suite's own.
		bare bool
		at   int

		want   catalog.ModelID
		params []string
		ok     bool
	}{
		{
			name:   "a position the table reaches",
			at:     1,
			want:   "HD2_Second",
			params: []string{"Drive"},
			ok:     true,
		},
		// A device generated against a different release can name a model
		// this catalog has never heard of, and answering with the wrong one
		// would be worse than answering with nothing.
		{name: "a position below the start of it", at: -1},
		{name: "one past the end", at: 2},
		{name: "one far past it", at: 9999},
		{name: "a catalog with no table at all", bare: true},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := &catalog.Catalog{Symbols: []catalog.Symbol{
				{ID: "HD2_First"},
				{ID: "HD2_Second", Params: []string{"Drive"}},
			}}

			if tt.bare {
				c = &catalog.Catalog{}
			}

			got, ok := c.Symbol(tt.at)

			s.Require().Equal(tt.ok, ok)

			if !tt.ok {
				return
			}

			s.Require().Equal(tt.want, got.ID)
			s.Require().Equal(tt.params, got.Params)
		})
	}
}

func (s *TypesPublicTestSuite) TestSymbolNumber() {
	c := &catalog.Catalog{Symbols: []catalog.Symbol{
		{ID: "HD2_First"},
		{ID: "HD2_SecondMono"},
		{ID: "HD2_SecondStereo"},
		{ID: "HD2_ThirdStereo"},
	}}

	tests := []struct {
		name  string
		id    catalog.ModelID
		want  int
		found bool
	}{
		{
			name:  "a name the table carries as it stands",
			id:    "HD2_First",
			want:  0,
			found: true,
		},
		{
			name:  "a name the table carries with a mono suffix",
			id:    "HD2_Second",
			want:  1,
			found: true,
		},
		{
			name:  "one carried only in stereo",
			id:    "HD2_Third",
			want:  3,
			found: true,
		},
		{
			name: "a name the table does not carry",
			id:   "HD2_Nowhere",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, ok := c.SymbolNumber(tt.id)

			s.Require().Equal(tt.found, ok)
			s.Require().Equal(tt.want, got)
		})
	}
}

func TestTypesPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(TypesPublicTestSuite))
}
