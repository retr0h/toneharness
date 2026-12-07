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
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/cli/internal/paint"
	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/plan"
)

type ChainPublicTestSuite struct {
	suite.Suite
}

func (s *ChainPublicTestSuite) cat() *catalog.Catalog {
	return &catalog.Catalog{Blocks: map[catalog.ModelID]catalog.Block{
		"amp": {
			Name: "Test Amp", Category: catalog.CategoryAmp,
			BasedOn: "Some Amp", DSP: catalog.DSPCost{Mono: 25},
		},
		"cab": {
			Name: "Test Cab", Category: catalog.CategoryCab,
			DSP: catalog.DSPCost{Mono: 5},
		},
		"weird": {
			Name: "Utility", Category: catalog.Category("nothing"),
			DSP: catalog.DSPCost{Mono: 1},
		},
		"HD2_ImpulseResponse1024": {
			Name: "IR 1024", Category: catalog.CategoryCab,
			DSP: catalog.DSPCost{Mono: 7},
		},
	}}
}

func (s *ChainPublicTestSuite) spec(
	blocks ...plan.Block,
) plan.Plan {
	return plan.Plan{Name: "Test", Blocks: blocks}
}

// TestChainCases covers painting a chain, and a writer that stops partway.
//
// One method and one table, so a case is a row rather than a file.
func (s *ChainPublicTestSuite) TestChainCases() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// Draws a chain and what it costs.
			name: "chain",
			then: func() {
				tests := []struct {
					name     string
					blocks   []plan.Block
					contains []string
					absent   []string
				}{
					{
						name: "every block in it",
						blocks: []plan.Block{
							{Model: "amp", DSP: 0, Pos: 0, Enabled: true},
							{Model: "cab", DSP: 0, Pos: 1, Enabled: false},
							{Model: "weird", DSP: 1, Pos: 0, Enabled: true},
							{Model: "ghost", DSP: 1, Pos: 1, Enabled: true},
						},
						contains: []string{
							"Test Amp", "Some Amp", "Test Cab", "○", "●",
							"ghost", "not in catalog", "?", "dsp0", "dsp1", "30.0%",
						},
					},
					{
						name: "a block needing the owner's own IR",
						blocks: []plan.Block{
							{Model: "amp", Enabled: true},
							{
								Model: "HD2_ImpulseResponse1024", Pos: 1, Enabled: true,
								Params: plan.Params{"Index": catalog.Int(82)},
							},
						},
						contains: []string{
							// The slot is the useful thing to show, since the audio is
							// not in the file.
							"IR slot 82",
							"same IRs are loaded there",
						},
					},
					{
						name: "an IR naming no slot",
						blocks: []plan.Block{
							{Model: "HD2_ImpulseResponse1024", Enabled: true},
						},
						contains: []string{"a user IR"},
					},
					{
						name:     "a processor nothing uses",
						blocks:   []plan.Block{{Model: "amp", DSP: 1, Enabled: true}},
						contains: []string{"dsp1"},
						absent:   []string{"dsp0"},
					},
					{name: "nothing at all", contains: []string{"empty"}},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						var out bytes.Buffer

						s.Require().NoError(paint.Chain(&out, s.spec(tt.blocks...), s.cat()))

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
			// A writer failing at each point a chain writes.
			name: "chain reports a writer that fails",
			then: func() {
				tests := []struct {
					name   string
					blocks []plan.Block
					after  int
				}{
					{name: "with nothing to show"},
					{name: "on the rows", blocks: []plan.Block{{Model: "amp"}}},
					{name: "on the budget", blocks: []plan.Block{{Model: "amp"}}, after: 1},
					{
						name:   "on the budget's own line",
						blocks: []plan.Block{{Model: "amp"}},
						after:  2,
					},
					{
						name: "on the warning about somebody's own IR",
						blocks: []plan.Block{{
							Model: "HD2_ImpulseResponse1024", Enabled: true,
							Params: plan.Params{"Index": catalog.Int(82)},
						}},
						after: 3,
					},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						s.Require().Error(paint.Chain(
							&failAfter{ok: tt.after}, s.spec(tt.blocks...), s.cat()))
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

// TestMeter fills in proportion to what a chain uses.
func (s *ChainPublicTestSuite) TestMeter() {
	var out bytes.Buffer

	tests := []struct {
		name string
		pct  float64
		want string
	}{
		{name: "nothing used", pct: 0, want: "░░░░░░░░░░"},
		{name: "half used", pct: 50, want: "█████░░░░░"},
		{name: "warning", pct: 80, want: "████████░░"},
		{name: "critical", pct: 95, want: "█████████░"},
		{name: "all used", pct: 100, want: "██████████"},
		{name: "more than all used", pct: 150, want: "██████████"},
		{name: "a negative reading", pct: -10, want: "░░░░░░░░░░"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Equal(tt.want, paint.Meter(&out, tt.pct, 10))
		})
	}
}

// TestCategory names a kind of block.
func (s *ChainPublicTestSuite) TestCategory() {
	var out bytes.Buffer

	tests := []struct {
		name string
		in   catalog.Category
		want string
	}{
		{name: "a kind this project knows", in: catalog.CategoryAmp, want: "amp"},
		{name: "one it does not", in: catalog.Category("nothing"), want: "nothing"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Equal(tt.want, paint.Category(&out, tt.in))
		})
	}
}

func TestChainPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ChainPublicTestSuite))
}
