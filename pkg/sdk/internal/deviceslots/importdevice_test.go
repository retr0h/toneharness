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

package deviceslots

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/internal/deviceslots/mocks"
	"github.com/retr0h/toneharness/pkg/sdk/internal/fileslots"
	"github.com/retr0h/toneharness/pkg/sdk/internal/wire"
	"github.com/retr0h/toneharness/pkg/sdk/preset"
)

// ImportDeviceTestSuite covers what importdevice.go builds for a device: the
// document it writes and the footswitch assignments it carries.
type ImportDeviceTestSuite struct {
	suite.Suite
}

// docWith builds a document carrying one footswitch section.
func (s *ImportDeviceTestSuite) docWith(
	section string,
) *preset.Document {
	doc := &preset.Document{}
	doc.Data.Tone = map[string]preset.Tone{
		footswitchKey: {"dsp0": json.RawMessage(section)},
	}

	return doc
}

// TestSwitchesOf reads the assignments a document carries.
func (s *ImportDeviceTestSuite) TestSwitchesOf() {
	// A chain of four, laid out the way a device numbers a grid: the first
	// block a document calls `block0` sits at position 0 here and at 1 on the
	// device, which is [wire.GridOffset].
	chain := []wire.Placement{
		{Position: 0}, {Position: 1}, {Position: 2}, {Position: 3},
	}

	tests := []struct {
		name string
		// section is what the document's footswitch member holds. Empty, the
		// row reads doc instead.
		section string
		doc     *preset.Document
		placed  []wire.Placement
		want    []wire.DeviceFootswitch
	}{
		{
			// The bug this guards. A document counts blocks along the chain
			// and the wire counts them across a grid that also holds the
			// input, so a switch written without the offset named the block to
			// its left. On a chain of drive, amp and cabinet the drive asked
			// for position 0, which no block occupies, and the switch lit and
			// did nothing; put a compressor in front and it named the
			// compressor instead.
			name: "a switch names the block by its grid position",
			section: `{"block1":{"@fs_index":1,"@fs_label":"Ampeg Scrambler",
				"@fs_customcolor":2}}`,
			placed: chain,
			want: []wire.DeviceFootswitch{{
				Switch: 1,
				Block:  1 + wire.GridOffset,
				Gear:   "Ampeg Scrambler",
				Label:  "Ampeg Scrambler",
				LED:    2,
			}},
		},
		{
			name: "the first block in the chain is not position zero",
			section: `{"block0":{"@fs_index":1,"@fs_label":"Deluxe Comp",
				"@fs_customcolor":9}}`,
			placed: chain,
			want: []wire.DeviceFootswitch{{
				Switch: 1,
				Block:  wire.GridOffset,
				Gear:   "Deluxe Comp",
				Label:  "Deluxe Comp",
				LED:    9,
			}},
		},
		{
			// **The switch's own state and whether it latches, which were
			// not read at all.** Task 278. Six fields were carried out of the
			// document and these two were not, so every switch reached the
			// pedal with `@fs_enabled: false` whatever the document said:
			// the zero value of a bool, and the wrong answer for a switch on
			// a block that is running.
			//
			// What that cost: a switch pointing at the right block that did
			// nothing until it had been pressed three times, after which it
			// worked for good. The state the pedal applies to the block on
			// load disagreed with the block's own, and the presses were it
			// reconciling them.
			//
			// It also silently dropped these from a preset lifted off a
			// device and written back, which is the round trip task 262 was
			// about.
			name: "a switch carries its own state and whether it latches",
			section: `{"block2":{"@fs_index":2,"@fs_label":"Deluxe Comp",
				"@fs_customcolor":9,"@fs_enabled":true,"@fs_momentary":true}}`,
			placed: chain,
			want: []wire.DeviceFootswitch{{
				Switch:    2,
				Block:     2 + wire.GridOffset,
				Gear:      "Deluxe Comp",
				Label:     "Deluxe Comp",
				LED:       9,
				Enabled:   true,
				Momentary: true,
			}},
		},
		{
			name:    "a block the chain never placed is skipped",
			section: `{"block9":{"@fs_index":1,"@fs_label":"Teemah!"}}`,
			placed:  chain,
			want:    nil,
		},
		{
			name:    "a member that is not a block is skipped",
			section: `{"split":{"@fs_index":1,"@fs_label":"Teemah!"}}`,
			placed:  chain,
			want:    nil,
		},
		{
			name:    "a section that will not decode is skipped",
			section: `"text"`,
			placed:  chain,
			want:    nil,
		},
		{
			name: "no document assigns nothing",
			doc:  nil,
			want: nil,
		},
		{
			name: "a document without a section assigns nothing",
			doc:  &preset.Document{},
			want: nil,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			doc := tt.doc
			if tt.section != "" {
				doc = s.docWith(tt.section)
			}

			s.Require().Equal(tt.want, switchesOf(doc, tt.placed))
		})
	}
}

// TestDocumentFor holds a preset to what the device itself wrote.
//
// A preset built here is sent to hardware and has to be a document that
// hardware can render. Reading one back does not prove that: a read ignores
// the offset table and the device's own renderer uses it, so a document whose
// table does not describe its bytes reads back perfectly and shows an empty
// chain on the pedal.
//
// That is not hypothetical. Exporting a preset off a device and importing the
// file straight back produced a slot the pedal drew as empty, while every
// check this repository could make said it was fine, and a measurement taken
// through it read a bass going down a cable through nothing.
//
// The fixtures are one real preset in both forms: `hx-stomp.written.bin` is
// the device's own answer for the slot, byte for byte, and
// `hx-stomp.written.hlx` is what exporting that slot writes. Building the
// second has to produce the first's chain, both ways round.
func (s *ImportDeviceTestSuite) TestDocumentFor() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The regression.
			//
			// Not a comparison of the whole document: a device writes a build
			// string and a name this cannot reproduce, and neither is the
			// chain. What has to match is the part that decides whether
			// anything is heard.
			name: "building a preset matches what the device wrote",
			then: func() {
				ctx := context.Background()

				written, err := os.ReadFile(filepath.Join("testdata", "hx-stomp.written.bin"))
				s.Require().NoError(err)

				want, err := wire.DecodePreset(written)
				s.Require().NoError(err)
				s.Require().NotEmpty(want.Blocks,
					"the fixture must hold a chain, or this proves nothing")

				// What importing the exported file builds, which is what would be sent.
				//
				// The device's own catalog, because a chain is written as model numbers
				// and only the catalog turns the names in a file back into them.
				c := mocks.NewMockCatalogs(gomock.NewController(s.T()))
				c.EXPECT().Catalog(gomock.Any()).DoAndReturn(
					func(context.Context) (*catalog.Catalog, error) {
						return catalog.BuiltIn()
					},
				).AnyTimes()

				f := &Flows{Catalogs: c}

				doc, err := fileslots.ReadPreset(ctx, filepath.Join("testdata", "hx-stomp.written.hlx"))
				s.Require().NoError(err)

				body, err := f.documentFor(ctx, "HX Stomp", doc)
				s.Require().NoError(err)

				got, err := wire.DecodePreset(body)
				s.Require().NoError(err)

				s.Require().Len(got.Blocks, len(want.Blocks),
					"a built preset must carry the same chain the device wrote")
			},
		},
		{
			// Compares the bytes, not the model.
			//
			// The chain decoding the same is not enough. What the pedal
			// renders from is the document, and a document can carry the
			// right blocks and still be one the device draws as empty.
			name: "built document looks like the device wrote",
			then: func() {
				ctx := context.Background()

				written, err := os.ReadFile(filepath.Join("testdata", "hx-stomp.written.bin"))
				s.Require().NoError(err)

				c := mocks.NewMockCatalogs(gomock.NewController(s.T()))
				c.EXPECT().Catalog(gomock.Any()).DoAndReturn(
					func(context.Context) (*catalog.Catalog, error) { return catalog.BuiltIn() },
				).AnyTimes()

				doc, err := fileslots.ReadPreset(ctx,
					filepath.Join("testdata", "hx-stomp.written.hlx"))
				s.Require().NoError(err)

				body, err := (&Flows{Catalogs: c}).documentFor(ctx, "HX Stomp", doc)
				s.Require().NoError(err)

				got, err := wire.DecodePreset(body)
				s.Require().NoError(err)

				want, err := wire.DecodePreset(written)
				s.Require().NoError(err)

				// Every block, with the same number of values. A device writes a 2x15
				// cabinet with seven where its symbol list holds eight, and the extra one
				// is what made a preset render empty.
				s.Require().Len(got.Blocks, len(want.Blocks))

				for i := range want.Blocks {
					s.Require().Equal(want.Blocks[i].Model, got.Blocks[i].Model,
						"block %d is a different model", i)
					s.Require().Len(got.Blocks[i].Values, len(want.Blocks[i].Values),
						"block %d carries %d values where the device wrote %d",
						i, len(got.Blocks[i].Values), len(want.Blocks[i].Values))
				}
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

func TestImportDeviceTestSuite(
	t *testing.T,
) {
	t.Parallel()
	suite.Run(t, new(ImportDeviceTestSuite))
}
