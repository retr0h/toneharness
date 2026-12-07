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
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/retr0h/toneharness/pkg/cli/internal/mocks"
	"github.com/retr0h/toneharness/pkg/sdk"
	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/measured"
	"github.com/retr0h/toneharness/pkg/sdk/plan"
	"github.com/retr0h/toneharness/pkg/sdk/rig"
)

// MeasureBlocksTestSuite covers measuring blocks: a campaign end to end, with
// a pedal that answers from memory and a bench that hands back a tone, and the
// bookkeeping a campaign is mostly made of, without the hardware.
type MeasureBlocksTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	pedal *mocks.MockPedal
	cat   *catalog.Catalog
	out   string
	dry   string
	// playing is what the device answers that it is holding. Every model the
	// catalog carries, so the seated check passes whichever block a case
	// measures, and a case stays about what it was written for.
	playing plan.Plan
}

func (s *MeasureBlocksTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.pedal = mocks.NewMockPedal(s.ctrl)
	// Every measuring command asks the client which models the attached
	// device has, rather than reading the built-in HX Stomp catalog, so that
	// --catalog and --device reach them.
	s.pedal.EXPECT().Catalog(gomock.Any()).
		DoAndReturn(func(context.Context) (*catalog.Catalog, error) {
			return catalog.BuiltIn()
		}).AnyTimes()
	s.out = filepath.Join(s.T().TempDir(), "measured.json")
	s.dry = filepath.Join("..", "..", "resources", "dry", "bass-di-short.wav")

	// The preset read back and rebuilt: every command here takes its chain off
	// the measuring loop before playing it, sending the output to USB rather
	// than to the socket the measuring lead comes from. What that rewrite does
	// is offTheLoop's own test, so it is answered here rather than asserted.
	s.pedal.EXPECT().
		PresetFile(gomock.Any(), gomock.Any()).
		Return(sdk.Reading{Plan: routed()}, nil).AnyTimes()

	// What the device says it is playing, which every reading is now checked
	// against: a block the device did not seat measures the loop rather than
	// the block, and the committed library shipped 46 cabinets that way. The
	// chain here holds whatever was asked for, so the check passes and the
	// cases below stay about what they were written for. seated's own refusal
	// is covered where that function lives.
	cat, err := catalog.BuiltIn()
	s.Require().NoError(err)

	s.cat = cat
	s.playing = plan.Plan{Name: "measuring"}
	for id := range cat.Blocks {
		s.playing.Blocks = append(s.playing.Blocks,
			plan.Block{Model: catalog.ModelID(id), Enabled: true})
	}

	s.pedal.EXPECT().Current(gomock.Any(), sdk.FormatRig).
		DoAndReturn(func(context.Context, sdk.Format) (sdk.Reading, error) {
			return sdk.Reading{Plan: s.playing}, nil
		}).AnyTimes()
}

// bench hands back a tone loud enough to measure.
type bench struct {
	quiet   bool
	clipped bool
	err     error
}

func (b bench) Through(
	_ context.Context,
	signal []float32,
) ([]float32, error) {
	if b.err != nil {
		return nil, b.err
	}

	amplitude := 0.2
	if b.quiet {
		amplitude = 0.000001
	}

	// Silence in, the path's own noise out, which is what hardware does and
	// what `idle` asks for. A double that answered a tone to a buffer of
	// zeros made the reference and the idle path read alike, which is the
	// state `arrived` exists to refuse.
	if nothingIn(signal) {
		amplitude = 0.0000002
	}

	// Driven well past the ceiling and clamped there, which is what clipping
	// is: flat tops, an RMS close to one, and harmonics that were never in
	// the signal.
	if b.clipped {
		amplitude = 8
	}

	out := make([]float32, len(signal))
	for i := range out {
		v := amplitude * math.Sin(2*math.Pi*110*float64(i)/sdk.Rate)
		out[i] = float32(math.Max(-1, math.Min(1, v)))
	}

	return out, nil
}

func (bench) Name() string { return "a bench" }

// loudly is a buffer with something in it, for a case that needs the bench to
// answer as though the chain were passing signal.
//
// The content does not matter and never did. What matters is that it is not
// silence: a bench handed a buffer of zeros answers with the path's own noise,
// the way hardware does, so a zero-filled placeholder reads as a dead path
// rather than as a loud one.
func loudly(
	samples int,
) []float32 {
	out := make([]float32, samples)
	for i := range out {
		out[i] = 0.5
	}

	return out
}

// quietly is the same tone at the amplitude a chain that has stopped reads at.
//
// Not zero. A dead chain is the converters rather than silence, and that is the
// whole difficulty: two takes of it agree to the last digit, so it clears a
// noise floor more convincingly than music does.
func (bench) quietly(
	signal []float32,
) []float32 {
	out := make([]float32, len(signal))
	for i := range out {
		out[i] = float32(0.0000002 * math.Sin(2*math.Pi*110*float64(i)/sdk.Rate))
	}

	return out
}

// quits is a bench that answers a few times and then stops.
//
// The failure the plain one cannot produce. `steady` throws its first reading away,
// because the first after a bench opens is the audio stream settling rather than
// the chain, so a bench that fails every call fails on that discard and never
// reaches the takes behind it. This one gets there.
type quits struct {
	bench

	// after is how many readings it answers before giving up.
	after int
	// seen is how many it has answered, which is why this takes a pointer receiver
	// where bench does not.
	seen int
	// err is what it gives up with, for a caller that matches on the error rather
	// than on there being one. Empty gives up with its own.
	err error
}

func (q *quits) Through(
	ctx context.Context,
	signal []float32,
) ([]float32, error) {
	q.seen++

	if q.seen > q.after {
		if q.err != nil {
			return nil, q.err
		}

		return nil, errors.New("the bench gave up mid take")
	}

	return q.bench.Through(ctx, signal)
}

// dies is a bench that answers at a working level and then goes quiet for good.
//
// The fault `6x10 Cali Power` shipped with. Its Mic swept on a chain settling
// at -54dB and the chain then stopped, so Position, Distance, Angle, LowCut,
// HighCut and Level each settled near -130 and were each held to a floor of
// -160: six sweeps of hiss that cleared their own floor by thirty decibels.
//
// A pointer receiver for the reason `quits` has one: it counts.
type dies struct {
	bench

	// after is how many readings it answers at a working level before the
	// chain stops. Everything after that comes back at the amplitude a dead
	// chain has, which is not silence but the converters.
	after int
	seen  int
}

func (d *dies) Through(
	ctx context.Context,
	signal []float32,
) ([]float32, error) {
	// As in [turning]: the countdown is readings of the reference, and the
	// one the sweep takes of the idle path is not one of them.
	if nothingIn(signal) {
		return d.bench.Through(ctx, signal)
	}

	d.seen++

	if d.seen > d.after {
		return d.quietly(signal), nil
	}

	return d.bench.Through(ctx, signal)
}

// squealing is a loop oscillating: it answers with the same high tone whatever
// is put in, silence included.
//
// Which is the shape of the real fault. The measuring lead runs from the
// pedal's output back into its own input, so with enough gain around the loop
// the chain feeds itself, and what comes back is the loop's own note rather
// than the reference. Three of the device's amplifiers still did it at 30dB of
// headroom, reading between 92% and 95% of their energy above 2kHz where the
// median was 0.41%.
type squealing struct {
	// silences counts the readings taken with nothing put in, which is the
	// extra one a block the invariant cannot settle costs. A cabinet is a low
	// pass, so brighter than its input settles it outright and this stays at
	// nothing.
	silences *int
}

func (b squealing) Through(
	_ context.Context,
	signal []float32,
) ([]float32, error) {
	if b.silences != nil && nothingIn(signal) {
		*b.silences++
	}

	out := make([]float32, len(signal))

	// Well above the 2kHz the high band starts at, and the same whether the
	// caller sent music or nothing.
	for i := range out {
		out[i] = float32(0.3 * math.Sin(2*math.Pi*6000*float64(i)/sdk.Rate))
	}

	return out, nil
}

func (squealing) Name() string { return "a loop feeding itself" }

// nothingIn reports a signal with nothing in it, which is what a silence
// reading sends. Not `silent`, which is a level this package already names.
func nothingIn(
	signal []float32,
) bool {
	for _, v := range signal {
		if v != 0 {
			return false
		}
	}

	return len(signal) > 0
}

// routedPlan is a plan carrying the output entry a preset arrives with, which
// is what headroom needs something to change.
func routedPlan() plan.Plan {
	routing := map[string]json.RawMessage{
		"dsp0.outputA": json.RawMessage(
			`{"@model":"HelixStomp_AppDSPFlowOutputMain","@output":1,` +
				`"pan":0.5,"gain":0}`),
	}

	return plan.Plan{
		Name: "scratch",
		Blocks: []plan.Block{{
			Model: catalog.ModelID("HD2_AmpSVBeastBrt"), Pos: 0, Enabled: true,
		}},
		Device: &rig.DeviceState{Routing: &routing},
	}
}

// compiles makes the pedal build any preset it is asked for.
func (s *MeasureBlocksTestSuite) compiles() {
	s.pedal.EXPECT().
		Compile(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, in sdk.Compile) (sdk.Built, error) {
			s.Require().NoError(os.WriteFile(in.Out, []byte("a preset"), 0o600))

			return sdk.Built{}, nil
		}).AnyTimes()

	// And the read back that headroom does, which takes the routing off the
	// preset because a plan compiled from a rig carries none.
	s.pedal.EXPECT().PresetFile(gomock.Any(), gomock.Any()).
		Return(sdk.Reading{Plan: routedPlan()}, nil).AnyTimes()
}

// TestMeasureBlocks covers a whole campaign: the readings it takes, the
// backoff when the loop squeals, what it files as refused, and every way it
// stops before it has measured anything.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestMeasureBlocks() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The backoff.
			//
			// The gain that makes the loop run away is the block's own, so
			// the headroom that stops it is per block. A bench answering the
			// same high tone whatever is put in is a loop feeding itself, and
			// the sweep takes the reading again with more headroom rather
			// than filing the squeal.
			//
			// A gate rather than a cabinet, which exercises the harder half.
			// A cabinet is a low pass and a reading brighter than the
			// reference settles it outright; a gate may legitimately be
			// brighter, so the only test left is whether the reading depends
			// on its input at all. Silence in, and an oscillation comes back
			// anyway.
			name: "a squealing loop is read again with more headroom",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var buf bytes.Buffer

				s.Require().NoError(MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "gate",
					Seconds: 0.2, Bench: squealing{}, Headroom: -30,
				}))

				// Said and stepped, which is the whole behaviour: the reading is taken
				// again with more headroom rather than the squeal being filed.
				said := buf.String()
				s.Require().Contains(said, "read the loop rather than itself")
				s.Require().Contains(said, "again at -42dB")
				s.Require().Contains(said, "again at -54dB", "it keeps stepping")

				// And a block that never came clean is marked rather than filed. A
				// reading nobody can use is worse than a gap: a gap gets looked into.
				for _, got := range s.read().Blocks {
					s.Require().Contains(got.Refused, "read the loop rather than itself")
					s.Require().False(got.Measured())
				}
			},
		},
		{
			// The backoff staying out of the way.
			name: "a clean reading is not taken twice",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var buf bytes.Buffer

				s.Require().NoError(MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{},
				}))

				s.Require().NotContains(buf.String(), "read the loop rather than itself")
			},
		},
		{
			// The instrument and the headroom.
			//
			// Every figure is a figure about one instrument through one loop,
			// and until these were recorded the only trace of either was the
			// reference's filename.
			name: "the readings say what they are about",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				s.Require().NoError(MeasureBlocks(context.Background(), &bytes.Buffer{},
					MeasureOptions{
						Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
						Seconds: 1, Bench: bench{}, Headroom: -30,
					}))

				lib := s.read()
				s.Require().Equal("bass", lib.Instrument)
				s.Require().InDelta(-30, lib.Headroom, 0.001)
			},
		},
		{
			// The half the invariant settles outright.
			//
			// A cabinet is a loudspeaker and a loudspeaker is a low pass, so
			// a reading brighter than the reference is a reading of something
			// else and there is nothing left to test. Only a block that may
			// legitimately brighten costs the extra reading.
			name: "a cabinet brighter than what it was given needs no silence reading",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var (
					buf      bytes.Buffer
					silences int
				)

				s.Require().NoError(MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "cab",
					Seconds: 0.2, Bench: squealing{silences: &silences},
				}))

				s.Require().Contains(buf.String(), "read the loop rather than itself")

				// Not one. The message above is printed on both sides of this split, so
				// the silence readings are the only thing that tells them apart:
				// inverting the cabinet test leaves the message intact and this is what
				// notices.
				s.Require().NotEmpty(s.read().Blocks)
				s.Require().Zero(silences,
					"a loudspeaker cannot add high energy, so the invariant settles it "+
						"outright and nothing is played into silence")
			},
		},
		{
			// The other half.
			//
			// A gate may legitimately be brighter than what it was given, so
			// the invariant cannot settle it and the only question left is
			// whether the reading depends on its input at all. That costs a
			// second reading per block, which is what makes the cabinet case
			// worth having.
			// A block the loop cannot be asked about again is not a block
			// suspected of oscillating. The silence reading is what settles
			// it, so when the device will not load the block a second time
			// there is nothing to settle it with and the reading stands.
			name: "the device will not load a suspect block for its silence reading",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).
					Return(nil).Times(2)
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).
					Return(errors.New("the device stopped taking the message")).
					AnyTimes()

				var (
					buf      bytes.Buffer
					silences int
				)

				s.Require().NoError(MeasureBlocks(
					context.Background(), &buf, MeasureOptions{
						Client: s.pedal, Dry: s.dry, Out: s.out,
						Category: "gate", Seconds: 0.2,
						Bench: squealing{silences: &silences},
					}))

				s.Require().NotEmpty(s.read().Blocks)
			},
		},
		{
			name: "a gate brighter than what it was given costs a silence reading",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var (
					buf      bytes.Buffer
					silences int
				)

				s.Require().NoError(MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "gate",
					Seconds: 0.2, Bench: squealing{silences: &silences},
				}))

				s.Require().NotEmpty(s.read().Blocks)
				s.Require().Positive(silences,
					"the silence reading a cabinet does not need")
			},
		},
		{
			// The reading failing.
			name: "a bench that stops answering mid backoff",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				err := MeasureBlocks(context.Background(), &bytes.Buffer{}, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "gate",
					Seconds: 0.2, Bench: bench{err: errors.New("the interface went away")},
				})

				s.Require().ErrorContains(err, "the interface went away")
			},
		},
		{
			// A campaign that works.
			name: "blocks measures a category",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var buf bytes.Buffer

				s.Require().NoError(MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{},
				}))

				lib := s.read()

				s.Require().Len(lib.Blocks, 8)
				s.Require().True(lib.Isolated)
				s.Require().NotEmpty(lib.Reference.SHA256)
				s.Require().Positive(lib.Baseline.Centroid,
					"the empty loop is measured first, or every block is a difference "+
						"from nothing")

				for _, block := range lib.Blocks {
					s.Require().Empty(block.Refused)
					s.Require().False(block.Clipped)
				}
			},
		},
		{
			// Task 288. A fingerprint taken with one block in the chain is
			// what the ranking reads, and a drive's whole job is how it hits
			// the stage behind it.
			//
			// What the file says about itself is the point. `isolated: false`
			// is what keeps `measured.BuiltIn` from handing these to anything
			// that chooses a block, and `after` is what tells one pair from
			// another: the same drive into an Ampeg SVT and into a Tuck n Go
			// are two different readings and a file saying only "in a chain"
			// cannot tell them apart.
			name: "blocks measures a category behind another block",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var buf bytes.Buffer

				s.Require().NoError(MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{},
					After: "HD2_AmpSVBeastBrt",
				}))

				lib := s.read()

				s.Require().NotEmpty(lib.Blocks)
				s.Require().False(lib.Isolated,
					"every reading here describes the pair rather than the block")
				s.Require().Equal("HD2_AmpSVBeastBrt", lib.After,
					"and which pair, because one chain reading is not another")
			},
		},
		{
			// A reading at the converters' ceiling.
			//
			// A clipped spectrum is the clipping's rather than the block's,
			// so it reads as a bright block and would sit at the top of a
			// list of bright blocks.
			name: "blocks marks what clipped",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var buf bytes.Buffer

				s.Require().NoError(MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{clipped: true},
				}))

				for _, block := range s.read().Blocks {
					s.Require().True(block.Clipped, "%s was not marked", block.ID)
					s.Require().False(block.Measured(), "a clipped reading is not usable")
				}

				s.Require().Contains(buf.String(), "CLIPPED")
			},
		},
		{
			// A device declining a preset.
			//
			// A refusal is a result rather than an end. Some of what the
			// catalog lists means nothing on its own, and a campaign has to
			// get past them to reach the rest.
			name: "blocks records what would not load",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).
					Return(nil)
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).
					Return(errors.New("the device stopped taking the message")).AnyTimes()

				var buf bytes.Buffer

				s.Require().NoError(MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{},
				}))

				for _, block := range s.read().Blocks {
					s.Require().NotEmpty(block.Refused)
				}

				s.Require().Contains(buf.String(), "refused")
			},
		},
		{
			// Why a long run survives a pedal that drops off.
			name: "blocks writes as it goes",
			then: func() {
				s.compiles()

				// The stream settling, then the baseline, then one block,
				// then the bench stops answering. Seven readings: two for
				// the stream, three for the baseline's median and two for
				// the block.
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var (
					buf   bytes.Buffer
					calls int
				)

				err := MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq", Seconds: 1,
					Bench: stopping{
						after: settles + baselineTakes + 2, calls: &calls,
					},
				})

				s.Require().Error(err)

				lib := s.read()
				s.Require().NotEmpty(lib.Blocks,
					"what was measured before it stopped is on disk")
			},
		},
		{
			// A missing signal.
			name: "blocks reports a reference it cannot read",
			then: func() {
				var buf bytes.Buffer

				err := MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: "nowhere.wav", Out: s.out, Seconds: 1,
					Bench: bench{},
				})

				s.Require().ErrorContains(err, "nowhere.wav")
			},
		},
		{
			// The empty loop failing.
			//
			// Nothing below it would mean anything, so it stops rather than
			// measuring six hundred blocks against nothing.
			name: "blocks reports a baseline it cannot take",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).
					Return(errors.New("no")).AnyTimes()

				var buf bytes.Buffer

				err := MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{},
				})

				s.Require().ErrorContains(err, "loading the empty loop")
			},
		},
		{
			// The compiler failing.
			name: "blocks reports a preset it cannot build",
			then: func() {
				s.pedal.EXPECT().Compile(gomock.Any(), gomock.Any()).
					Return(sdk.Built{}, errors.New("will not build")).AnyTimes()

				var buf bytes.Buffer

				err := MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{},
				})

				s.Require().ErrorContains(err, "building the empty loop")
			},
		},
		{
			// Read is the library a run wrote.
			// TestBlocksReportsACatalogItCannotRead covers --device naming a
			// pedal this binary ships no catalog for.
			//
			// Asked of the client rather than read from the built-in one, so
			// that --catalog and --device reach the measuring commands. A
			// campaign that cannot say which models exist has nothing to
			// measure.
			name: "blocks reports a catalog it cannot read",
			then: func() {
				ctrl := gomock.NewController(s.T())
				pedal := mocks.NewMockPedal(ctrl)
				pedal.EXPECT().Catalog(gomock.Any()).
					Return(nil, errors.New("no catalog for that pedal")).AnyTimes()

				var buf bytes.Buffer

				err := MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: pedal, Dry: s.dry, Out: s.out, Seconds: 1, Bench: bench{},
				})

				s.Require().ErrorContains(err, "no catalog for that pedal")
			},
		},
		{
			// A destination that is not there.
			//
			// The library is written after every block rather than at the
			// end, because a run that holds its results loses them all when
			// the pedal drops off the bus, which it has done. So the first
			// write is also the first chance to find out that the path is
			// wrong, and it is worth finding out then rather than after the
			// last block.
			name: "blocks reports somewhere it cannot write",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var buf bytes.Buffer

				err := MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Seconds: 1, Category: "eq",
					Out:   filepath.Join(s.T().TempDir(), "nowhere", "measured.json"),
					Bench: bench{},
				})

				s.Require().ErrorContains(err, "measured.json")
			},
		},
		{
			// --resume.
			//
			// A campaign is most of an hour and the pedal drops off the bus,
			// so the point is to not measure again what is already on disk.
			// The baseline comes back with it: a second baseline taken an
			// hour later is a different loop, and every block already in the
			// file was measured against the first one.
			// The refusal, end to end: a library this run cannot claim stops the
			// campaign rather than being added to. `resume` carries an earlier
			// run's blocks and baseline into a header this run just built, so
			// carrying on would file those readings under a rig they were never
			// measured through.
			name: "blocks refuses to resume another rig's library",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				s.Require().NoError(os.WriteFile(s.out, []byte(
					`{"device":"HX Stomp","isolated":true,"instrument":"guitar",`+
						`"volume":38,"blocks":{"A":{"id":"A","category":"eq",`+
						`"centroid":300}}}`), 0o600))

				var buf bytes.Buffer

				err := MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{}, Resume: true,
				})

				s.Require().Error(err)
				s.Require().ErrorContains(err, `instrument "guitar"`)
			},
		},
		{
			name: "blocks resumes from what is already there",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var buf bytes.Buffer

				// One pass, then the same run again with --resume.
				s.Require().NoError(MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{},
				}))

				first := s.read()
				s.Require().NotEmpty(first.Blocks)

				var again bytes.Buffer

				s.Require().NoError(MeasureBlocks(context.Background(), &again, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{}, Resume: true,
				}))

				second := s.read()

				s.Require().Len(second.Blocks, len(first.Blocks))
				s.Require().InDelta(first.Baseline.Centroid, second.Baseline.Centroid, 0.001,
					"the baseline every block in the file was measured against")
			},
		},
		{
			// --resume with no file.
			//
			// Somebody who passes it on the first run of a campaign gets a
			// campaign rather than an error, because there is nothing in it
			// that is a problem.
			name: "blocks resuming from nothing measures everything",
			then: func() {
				s.compiles()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

				var buf bytes.Buffer

				s.Require().NoError(MeasureBlocks(context.Background(), &buf, MeasureOptions{
					Client: s.pedal, Dry: s.dry, Out: s.out, Category: "eq",
					Seconds: 1, Bench: bench{}, Resume: true,
				}))

				s.Require().NotEmpty(s.read().Blocks)
			},
		},
		{
			// The five measuring commands all open the loop through benchFor,
			// and a run that cannot open it has nothing to measure.
			name: "no bench supplied and no interface of that name",
			then: func() {
				err := MeasureBlocks(context.Background(), &bytes.Buffer{},
					MeasureOptions{
						Client: s.pedal, Dry: s.dry, Out: s.out,
						Category: "eq", Seconds: 1,
						Hardware: "no such interface anybody owns",
					})

				s.Require().ErrorContains(err, "no such interface anybody owns")
			},
		},
		{
			// Every preset a campaign plays is written to a temporary
			// directory first, so a machine with nowhere to make one cannot
			// start. It is worth saying that before the pedal is asked for
			// anything.
			name: "nowhere to build the presets",
			then: func() {
				s.T().Setenv("TMPDIR",
					filepath.Join(s.T().TempDir(), "not a directory"))

				err := MeasureBlocks(context.Background(), &bytes.Buffer{},
					MeasureOptions{
						Client: s.pedal, Dry: s.dry, Out: s.out,
						Category: "eq", Seconds: 1, Bench: bench{},
					})

				s.Require().ErrorContains(err,
					"making somewhere to build presets")
			},
		},
		{
			// A block that never became a preset is filed with what went
			// wrong and the campaign carries on, the same as one the pedal
			// refused. The empty loop still has to build or there is nothing
			// to compare against, so this is the one case where the baseline
			// compiles and the blocks do not.
			name: "the compiler would not build a block's preset",
			then: func() {
				const empties = "HD2_EQSimple3Band"

				s.pedal.EXPECT().Compile(gomock.Any(), gomock.Any()).
					DoAndReturn(
						func(_ context.Context, in sdk.Compile) (sdk.Built, error) {
							if !strings.Contains(in.Plan, empties) {
								return sdk.Built{},
									errors.New("the compiler would not have it")
							}

							s.Require().NoError(os.WriteFile(
								in.Out, []byte("a preset"), 0o600))

							return sdk.Built{}, nil
						}).AnyTimes()
				s.pedal.EXPECT().PresetFile(gomock.Any(), gomock.Any()).
					Return(sdk.Reading{Plan: routedPlan()}, nil).AnyTimes()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).
					Return(nil).AnyTimes()

				var buf bytes.Buffer

				s.Require().NoError(MeasureBlocks(
					context.Background(), &buf, MeasureOptions{
						Client: s.pedal, Dry: s.dry, Out: s.out,
						Category: "eq", Seconds: 1, Bench: bench{},
					}))

				refused := 0

				for _, block := range s.read().Blocks {
					if block.Refused != "" {
						refused++
					}
				}

				s.Require().NotZero(refused)
			},
		},
	} {
		s.Run(tt.name, func() {
			// A row gets the same fresh state a method used to get.
			s.SetupTest()

			tt.then()
		})
	}
}

func (s *MeasureBlocksTestSuite) read() measured.Library {
	f, err := os.Open(s.out)
	s.Require().NoError(err)

	defer func() { _ = f.Close() }()

	lib, err := measured.Load(f)
	s.Require().NoError(err)

	return lib
}

// turning is a bench that answers normally for a while and then differently.
//
// The noise floor is measured first, from the chain as it sits. A bench that
// was quiet or clipped from the very first reading would make that the
// settled level too, and nothing afterwards would stand out from it.
type turning struct {
	after int
	to    bench
	calls *int
}

func (b turning) Through(
	ctx context.Context,
	signal []float32,
) ([]float32, error) {
	// A reading of the reference, which is what the countdown is about. The
	// sweep also reads the path carrying nothing, and counting that would
	// move every `after` in this file by one for a reading that is not of
	// the chain at all.
	if nothingIn(signal) {
		return bench{}.Through(ctx, signal)
	}

	*b.calls++

	if *b.calls > b.after {
		return b.to.Through(ctx, signal)
	}

	return bench{}.Through(ctx, signal)
}

func (turning) Name() string { return "a bench that changes" }

// blinking is a bench that goes quiet for a while and then comes back.
//
// The shape no control can produce, and the one a computer whose playback
// drops out does: signal, silence, signal again. `turning` cannot stand in
// for it because it never returns, and that difference is the whole of what
// `unaccountable` reads.
type blinking struct {
	bench

	// quietFrom and loudAgain bracket the readings that come back silent,
	// counted in readings of the reference. The idle reading is not one of
	// them, as in [turning].
	quietFrom int
	loudAgain int
	calls     *int
}

func (b blinking) Through(
	ctx context.Context,
	signal []float32,
) ([]float32, error) {
	if nothingIn(signal) {
		return b.bench.Through(ctx, signal)
	}

	*b.calls++

	if *b.calls >= b.quietFrom && *b.calls < b.loudAgain {
		return bench{quiet: true}.Through(ctx, signal)
	}

	return b.bench.Through(ctx, signal)
}

func (blinking) Name() string { return "a bench that blinks" }

// settles is how many readings [stream] spends on a bench whose level does
// not move, which is every double in this file.
//
// Two, because agreeing takes a pair. A real rig needed three on the night
// the settling was measured, and the count here is about the doubles rather
// than about any rig.
const settles = 2

// stopping is a bench that answers a few times and then does not.
type stopping struct {
	after int
	calls *int
}

func (b stopping) Through(
	ctx context.Context,
	signal []float32,
) ([]float32, error) {
	*b.calls++

	if *b.calls > b.after {
		return nil, errors.New("stopped answering")
	}

	return bench{}.Through(ctx, signal)
}

func (stopping) Name() string { return "a bench that stops" }

// TestWanted covers which blocks a campaign will attempt.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestWanted() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The four catalog entries that are not.
			//
			// `@dt`, `@global_params`, `@powercab` and `@variax` are where a preset keeps
			// settings about the device rather than anything in the signal path, and
			// carry no name because nobody puts one in a chain. Attempted, they land in
			// the output as failures and make the refusal list a mix of blocks that would
			// not load and things that were never blocks.
			name: "skips what is not a block",
			then: func() {
				got := Wanted(s.cat, "", nil)

				for _, block := range got {
					s.Require().NotEmpty(block.Name, "%s has no name", block.ID)
					s.Require().NotContains(block.ID, "@")
				}

				// Every block the device will hold. The catalog no longer carries
				// anything that is not a block, so the only subtraction is the
				// ones the hardware refuses, and that is counted from the same
				// limits the queue reads rather than written down here.
				lim := plan.LimitsFor(s.cat.Device)

				refused := 0
				for _, b := range s.cat.Blocks {
					if lim.Refuses[b.Family] || lim.RefusesModel[b.ID] {
						refused++
					}
				}

				s.Require().Positive(refused,
					"this device refuses some, or the row below proves nothing")
				s.Require().Len(got, len(s.cat.Blocks)-refused)
			},
		},
		{
			// What the device will not hold.
			//
			// Kept out of the queue rather than refused once it is reached.
			// A pan cabinet asked for is five minutes of the bare loop
			// measured and filed under the cabinet's name, which is how 47
			// readings came to be committed and taken out again.
			name: "skips the blocks the device refuses",
			then: func() {
				lim := plan.LimitsFor(s.cat.Device)

				for _, block := range Wanted(s.cat, "", nil) {
					blk, ok := s.cat.Blocks[catalog.ModelID(block.ID)]
					s.Require().True(ok)
					s.Require().Falsef(lim.Refuses[blk.Family],
						"%s is in a family the device refuses", block.ID)
					s.Require().Falsef(lim.RefusesModel[blk.ID],
						"%s is a model the device refuses", block.ID)
				}
			},
		},
		{
			// --category.
			name: "narrows to one kind",
			then: func() {
				got := Wanted(s.cat, "amp", nil)

				s.Require().NotEmpty(got)

				for _, block := range got {
					s.Require().Equal(catalog.CategoryAmp, block.Category)
				}
			},
		},
		{
			// Two runs agreeing on the order.
			//
			// A campaign that stops halfway and resumes has to pick up where it left off,
			// which it cannot do if the list reshuffles between runs.
			name: "is stable",
			then: func() {
				first := Wanted(s.cat, "", nil)

				for range 5 {
					s.Require().Equal(first, Wanted(s.cat, "", nil))
				}
			},
		},
		{
			// Resuming.
			name: "leaves out what is done",
			then: func() {
				all := Wanted(s.cat, "amp", nil)
				done := map[string]measured.Block{all[0].ID: {ID: all[0].ID}}

				got := Wanted(s.cat, "amp", done)

				s.Require().Len(got, len(all)-1)
				s.Require().NotEqual(all[0].ID, got[0].ID)
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestPlanFor covers the one-block plan a reading is taken through.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestPlanFor() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The bug this cost.
			//
			// A reverb called "'63 Spring" opens a YAML quote that nothing closes, and
			// the document fails to parse at a line nowhere near the name. One block of
			// six hundred and sixty one was lost to it, so the plan is built as the type
			// and written by its own writer rather than as text.
			name: "writes a document that parses",
			then: func() {
				spec := PlanFor(measured.Block{
					ID: "HD2_Reverb63Spring", Name: "'63 Spring", Category: "reverb",
				}, true, "")

				var buf bytes.Buffer
				s.Require().NoError(plan.Write(&buf, spec))

				back, err := plan.Load(&buf)
				s.Require().NoError(err)
				s.Require().Equal("measure-hd2-reverb63spring", back.Name)
				s.Require().Equal(catalog.ModelID("HD2_Reverb63Spring"), back.Blocks[0].Model)
			},
		},
		{
			// Why a sweep writes a plan and not a rig.
			//
			// 661 models share 468 names, so "Ampeg SVT" matches both of its channels and
			// a rig naming the gear would measure whichever the compiler picked.
			name: "pins one model",
			then: func() {
				spec := PlanFor(measured.Block{
					ID: "HD2_AmpSVBeastNrm", Name: "Ampeg SVT", Category: "amp",
				}, true, "")

				s.Require().Len(spec.Blocks, 1)
				s.Require().Equal(catalog.ModelID("HD2_AmpSVBeastNrm"), spec.Blocks[0].Model)
				s.Require().True(spec.Blocks[0].Enabled,
					"switched on unless it is the baseline")
				s.Require().NoError(plan.Validate(s.cat, spec, plan.HXStompLimits()))
			},
		},
		{
			// Task 271. An amplifier swept with nothing in front of it has no
			// speaker rolloff, so its Treble moved the centroid 12,763Hz per turn
			// where the same control in a chain moves it 3,250, and four of its
			// eleven controls changed sign. So a sweep may name what follows.
			name: "can put a block behind the one being measured",
			then: func() {
				spec := PlanFor(measured.Block{
					ID: "HD2_AmpSVBeastNrm", Name: "Ampeg SVT", Category: "amp",
				}, true, "HD2_Cab8x10SVBeast")

				s.Require().Len(spec.Blocks, 2)
				s.Require().Equal(
					catalog.ModelID("HD2_AmpSVBeastNrm"), spec.Blocks[0].Model,
					"the block being swept stays in front")
				s.Require().Equal(
					catalog.ModelID("HD2_Cab8x10SVBeast"), spec.Blocks[1].Model)
				s.Require().True(spec.Blocks[1].Enabled,
					"a cabinet bypassed behind an amplifier leaves it measured "+
						"alone with extra DSP spent")
				s.Require().NoError(
					plan.Validate(s.cat, spec, plan.HXStompLimits()))
			},
		},
		{
			// The chain is named for the block in front, which is the one the
			// readings are about.
			name: "names itself after the block being measured",
			then: func() {
				spec := PlanFor(measured.Block{
					ID: "HD2_AmpSVBeastNrm", Name: "Ampeg SVT", Category: "amp",
				}, true, "HD2_Cab8x10SVBeast")

				s.Require().Equal("measure-hd2-ampsvbeastnrm", spec.Name)
			},
		},
		{
			// The baseline.
			//
			// One bypassed block rather than none, because a chain has a minimum of one
			// item and a plan with nothing in it is not a plan. Bypassed is the same
			// signal path either way.
			name: "can be bypassed",
			then: func() {
				spec := PlanFor(measured.Block{
					ID: "HD2_EQSimple3Band", Name: "Simple EQ", Category: "eq",
				}, false, "")

				s.Require().False(spec.Blocks[0].Enabled)
				s.Require().NoError(plan.Validate(s.cat, spec, plan.HXStompLimits()))
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestEveryBlockCompilesIntoAPlanThatValidates is the check that would have
// caught the lost reverb before a campaign spent ninety five minutes.
//
// The whole of Validate, budget included. It was narrowed to
// ValidateStructure while 29 blocks carried an assumed DSP cost the budget
// layer refuses outright, which got the tree green and hid the thing worth
// knowing: those costs were in Line 6's own file and the generator was
// throwing them away.
func (s *MeasureBlocksTestSuite) TestEveryBlockCompilesIntoAPlanThatValidates() {
	for _, block := range Wanted(s.cat, "", nil) {
		spec := PlanFor(block, true, "")

		s.Require().NoErrorf(
			plan.Validate(s.cat, spec, plan.LimitsFor(s.cat.Device)),
			"%s (%q) does not make a valid plan", block.ID, block.Name)

		var buf bytes.Buffer
		s.Require().NoErrorf(plan.Write(&buf, spec), "%s will not write", block.ID)

		_, err := plan.Load(&buf)
		s.Require().NoErrorf(err, "%s writes a plan it cannot read back", block.ID)
	}
}

// TestResume covers picking a campaign up where it stopped.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestResume() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// Picking a run back up.
			name: "keeps what was measured",
			then: func() {
				at := s.libraryFile(`{"device":"HX Stomp","isolated":true,
		  "baseline":{"centroid":94.8},
		  "blocks":{
		    "A":{"id":"A","category":"amp","centroid":300},
		    "B":{"id":"B","category":"amp","refused":"the device said no"}}}`)

				lib := measured.Library{Blocks: map[string]measured.Block{}}
				s.Require().NoError(Resume(&lib, MeasureOptions{Out: at}))

				s.Require().Len(lib.Blocks, 2)
			},
		},
		{
			// Task 257. Every carried reading is still read against the empty
			// loop it was measured against, which is what matters and is not
			// what used to happen.
			//
			// `resume` set `lib.Baseline = had.Baseline` for this, and that
			// line was dead: `baseline` runs afterwards and re-measures,
			// overwriting it every time. So each carried block was scored
			// against an empty loop it had never seen. Now the earlier
			// header is frozen onto them as a run, and the baseline travels
			// with it.
			name: "freezes the earlier header onto what it carries",
			then: func() {
				at := s.libraryFile(`{"device":"HX Stomp","isolated":true,
		  "volume":20,"baseline":{"centroid":94.8},
		  "blocks":{"A":{"id":"A","category":"amp","centroid":300}}}`)

				// A header this run has already built, the way `run` builds
				// one before resuming into it.
				lib := measured.Library{
					Volume:   38,
					Baseline: measured.Figures{Centroid: 155.27},
					Blocks:   map[string]measured.Block{},
				}
				s.Require().NoError(Resume(&lib, MeasureOptions{Out: at}))

				carried := lib.Blocks["A"]
				s.Require().NotEmpty(carried.Run,
					"a carried reading has to say which run took it")

				was, named := lib.RunOf(carried)
				s.Require().True(named, "its run has to be in the file")
				s.Require().InDelta(94.8, was.Baseline.Centroid, 0.01,
					"it was relabelled with a baseline it never saw")
				s.Require().Equal(20, was.Volume)

				// And this run's own header is untouched by the carry.
				s.Require().InDelta(155.27, lib.Baseline.Centroid, 0.01)
				s.Require().Equal(38, lib.Volume)
			},
		},
		{
			// --retry.
			//
			// About one block in eighty comes back saying the device stopped taking the
			// message, which is the chunk pacing giving up rather than anything about
			// that block: the same one loads on the next pass.
			name: "can try the refusals again",
			then: func() {
				at := s.libraryFile(`{"device":"HX Stomp","isolated":true,
		  "blocks":{
		    "A":{"id":"A","category":"amp","centroid":300},
		    "B":{"id":"B","category":"amp","refused":"the device said no"}}}`)

				lib := measured.Library{Blocks: map[string]measured.Block{}}
				s.Require().NoError(Resume(&lib, MeasureOptions{Out: at, Retry: true}))

				s.Require().Len(lib.Blocks, 1)
				s.Require().Contains(lib.Blocks, "A")
				s.Require().NotContains(lib.Blocks, "B", "the refusal is tried again")
			},
		},
		{
			// A library taken on other hardware. `resume` carries its blocks
			// and its baseline into a header this run has just built, so
			// without the refusal the file comes out a mixture and every
			// carried block is relabelled with a rig it never saw.
			name: "refuses a library taken on another rig",
			then: func() {
				at := s.libraryFile(`{"device":"HX Stomp","isolated":true,
		  "instrument":"guitar","volume":38,"pinned_on":"External Headphones",
		  "blocks":{"A":{"id":"A","category":"amp","centroid":300}}}`)

				lib := measured.Library{Blocks: map[string]measured.Block{}}
				err := Resume(&lib, MeasureOptions{Out: at})

				s.Require().Error(err)
				s.Require().ErrorContains(err, `instrument "guitar"`)
				s.Require().Empty(lib.Blocks,
					"nothing is carried from a library this run cannot claim")
			},
		},
		{
			// The first run.
			name: "on nothing to resume from",
			then: func() {
				for _, tt := range []struct{ name, body string }{
					{name: "no file at all"},
					{name: "a file that is not a library", body: "{"},
				} {
					s.Run(tt.name, func() {
						at := filepath.Join(s.T().TempDir(), "none.json")
						if tt.body != "" {
							at = s.libraryFile(tt.body)
						}

						lib := measured.Library{Blocks: map[string]measured.Block{}}
						s.Require().NoError(
							Resume(&lib, MeasureOptions{Out: at}))

						s.Require().Empty(lib.Blocks)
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

// TestResample covers fitting a reading to the length asked for.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestResample() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The rate change.
			name: "takes the asked for length",
			then: func() {
				samples := make([]float64, 44100*3)
				for i := range samples {
					samples[i] = 0.5
				}

				got := Resample(samples, 44100, 1)

				s.Require().Len(got, 48000)
				s.Require().InDelta(0.5, float64(got[100]), 0.001)
			},
		},
		{
			// Asking for more than exists.
			//
			// The count, not a bound. `Less(len(got), 48000*10)` admitted anything under
			// 480,000 against a true answer of 108, so breaking the stop outright — reading
			// only an eighth of what is there — passed it. A short read means every figure
			// is taken against a truncated signal.
			name: "stops at the end of what it has",
			then: func() {
				got := Resample(make([]float64, 100), 44100, 10)

				s.Require().Len(got, 108, "100 samples at 44.1kHz is 108 at 48")
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestReference covers reading the file a sweep plays.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestReference() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// A missing signal.
			name: "and hash report a file that is not there",
			then: func() {
				_, err := Reference(filepath.Join(s.T().TempDir(), "none.wav"), 4)
				s.Require().ErrorContains(err, "reading")

				_, err = Hash(filepath.Join(s.T().TempDir(), "none.wav"))
				s.Require().ErrorContains(err, "reading")
			},
		},
		{
			// A file that is not a WAV.
			name: "refuses what is not audio",
			then: func() {
				at := filepath.Join(s.T().TempDir(), "not.wav")
				s.Require().NoError(os.WriteFile(at, []byte("not audio"), 0o600))

				_, err := Reference(at, 4)
				s.Require().Error(err)
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestShortIsTheFirstLine covers a table with one column for an error.
func (s *MeasureBlocksTestSuite) TestShortIsTheFirstLine() {
	s.Require().Equal("the device said no",
		Short(errors.New("the device said no\nand then some detail")))
}

// libraryFile writes a library and returns where it went.
func (s *MeasureBlocksTestSuite) libraryFile(
	body string,
) string {
	at := filepath.Join(s.T().TempDir(), "library.json")
	s.Require().NoError(os.WriteFile(at, []byte(body), 0o600))

	return at
}

// TestDriftedSaysWhenTheRigChangedUnderYou covers the only calibration there is.
//
// The baseline carries the whole gain structure in one measured number: which
// devices play and record, how loud the computer's output is, which cable goes
// where. None of that is recorded anywhere and every figure moves with it, so a
// campaign starting from a different baseline produces readings that cannot be
// compared with the committed ones. Eighty minutes is worth a warning first.
func (s *MeasureBlocksTestSuite) TestDriftedSaysWhenTheRigChangedUnderYou() {
	lib, err := measured.BuiltIn()
	s.Require().NoError(err)

	was := lib.Baseline

	for _, tt := range []struct {
		name  string
		give  measured.Figures
		warns bool
	}{
		{
			name: "the same rig says nothing",
			give: was,
		},
		{
			// Two takes of the same rig differ by hundredths, so the window has
			// to tolerate that or it cries wolf on every campaign.
			name: "the wander between takes says nothing",
			give: measured.Figures{
				Level: was.Level + 0.05, Centroid: was.Centroid + 0.3,
			},
		},
		{
			name:  "a nudged volume knob is caught by the level",
			give:  measured.Figures{Level: was.Level - 12, Centroid: was.Centroid},
			warns: true,
		},
		{
			// What the rig that opened the loop actually did: the old one added
			// mids and treble to everything, so the empty loop sat higher.
			name:  "a rewired rig is caught by the centroid",
			give:  measured.Figures{Level: was.Level, Centroid: was.Centroid - 50},
			warns: true,
		},
	} {
		s.Run(tt.name, func() {
			var buf bytes.Buffer

			Drifted(&buf, tt.give)

			if !tt.warns {
				s.Require().Empty(buf.String())

				return
			}

			said := buf.String()
			s.Require().Contains(said, "[warn]")
			s.Require().Contains(said, "different measuring rig")
			s.Require().Contains(said, "volume",
				"it names what to check, or the warning is just alarm")
		})
	}
}

// TestCompile covers compile, which writes one block's rig and turns it into
// a preset.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestCompile() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The scratch directory being unusable.
			name: "compiling says which file it could not write",
			then: func() {
				_, err := compile(context.Background(), s.pedal,
					measured.Block{ID: "HD2_AmpUSDripmanNorm"},
					filepath.Join(s.T().TempDir(), "no", "such", "place"), true, 0)

				s.Require().Error(err)
				s.Require().Contains(err.Error(), "HD2_AmpUSDripmanNorm.yaml")
			},
		},
		{
			// The compiler saying no.
			//
			// Unwrapped, because the compiler's own sentence already names
			// the rig and the reason, and wrapping it again would say the
			// same thing twice.
			name: "compiling passes the pedals refusal back",
			then: func() {
				refused := errors.New("over the DSP budget")

				s.pedal.EXPECT().
					Compile(gomock.Any(), gomock.Any()).
					Return(sdk.Built{}, refused)

				_, err := compile(context.Background(), s.pedal,
					measured.Block{
						ID: "HD2_AmpUSDripmanNorm", Name: "US Dripman", Category: "amp",
					}, s.T().TempDir(), true, 0)

				s.Require().ErrorIs(err, refused)
			},
		},
	} {
		s.Run(tt.name, func() {
			// A row gets the same fresh state a method used to get.
			s.SetupTest()

			tt.then()
		})
	}
}

// TestHash covers hash, which identifies the reference signal.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestHash() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// A reference that is not there.
			//
			// Worth its own sentence because the reference is what every
			// number in the file is measured against: without it there is
			// nothing to compare later readings to, and the run should stop
			// rather than record readings against nothing.
			name: "hashing says which signal it could not read",
			then: func() {
				at := filepath.Join(s.T().TempDir(), "absent.wav")

				_, err := hash(at)

				s.Require().Error(err)
				s.Require().Contains(err.Error(), at)
			},
		},
		{
			// The identification itself.
			name: "hashing is the same for the same bytes",
			then: func() {
				dir := s.T().TempDir()
				one := filepath.Join(dir, "one.wav")
				two := filepath.Join(dir, "two.wav")

				s.Require().NoError(os.WriteFile(one, []byte("a signal"), 0o600))
				s.Require().NoError(os.WriteFile(two, []byte("a signal"), 0o600))

				first, err := hash(one)
				s.Require().NoError(err)

				second, err := hash(two)
				s.Require().NoError(err)

				s.Require().Equal(first, second)
				s.Require().Len(first, 64)
			},
		},
	} {
		s.Run(tt.name, func() {
			// A row gets the same fresh state a method used to get.
			s.SetupTest()

			tt.then()
		})
	}
}

// TestKeep covers keep, which writes the library out.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestKeep() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The readings having nowhere to land.
			name: "keeping says where it could not write",
			then: func() {
				at := filepath.Join(s.T().TempDir(), "no", "such", "place.json")

				err := keep(at, measured.Library{Device: "HX Stomp"})

				s.Require().Error(err)
				s.Require().Contains(err.Error(), at)
			},
		},
		{
			// A bad path, with an empty library.
			name: "keeping reports somewhere it cannot write",
			then: func() {
				err := Keep(filepath.Join(s.T().TempDir(), "no", "such", "dir.json"),
					measured.Library{})

				s.Require().Error(err)
			},
		},
		{
			// The round trip.
			//
			// Through the package's own reader, because a file only this can
			// read is a file the binary cannot embed.
			name: "keeping writes something that reads back",
			then: func() {
				at := filepath.Join(s.T().TempDir(), "measured.json")

				s.Require().NoError(keep(at, measured.Library{
					Device:   "HX Stomp",
					Isolated: true,
					Blocks: map[string]measured.Block{
						"HD2_AmpUSDripmanNorm": {ID: "HD2_AmpUSDripmanNorm", Name: "US Dripman"},
					},
				}))

				f, err := os.Open(at) //nolint:gosec // a path this test made
				s.Require().NoError(err)

				defer func() { _ = f.Close() }()

				lib, err := measured.Load(f)
				s.Require().NoError(err)

				s.Require().Equal("HX Stomp", lib.Device)
				s.Require().Len(lib.Blocks, 1)
			},
		},
	} {
		s.Run(tt.name, func() {
			// A row gets the same fresh state a method used to get.
			s.SetupTest()

			tt.then()
		})
	}
}

// on is a library describing one rig.
func on(
	instrument, pinned, sum string,
	open bool,
) measured.Library {
	return measured.Library{
		Instrument: instrument,
		PinnedOn:   pinned,
		Open:       open,
		Reference:  measured.Reference{SHA256: sum},
	}
}

// TestSameRig covers which earlier libraries this run may add to.
//
// A resumed library taken on other hardware is refused. `resume` carries the
// earlier run's blocks and baseline into a header this run has just built, and
// the rig fields are per-library rather than per-block. So without this a
// resumed file comes out a mixture: one run's baseline beside another run's
// rig, and every carried block relabelled with hardware it was never measured
// through.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestSameRig() {
	this := on("bass", "External Headphones", "abc", true)

	for _, tt := range []struct {
		name string
		had  measured.Library
		says string
	}{
		{
			name: "the same rig",
			had:  on("bass", "External Headphones", "abc", true),
		},
		{
			// A bass figure and a guitar figure are not the same figure, and
			// the header would claim they were.
			name: "another instrument",
			had:  on("guitar", "External Headphones", "abc", true),
			says: `instrument "guitar"`,
		},
		{
			// The level belongs to a device. A Mac with its default on
			// Bluetooth headphones pinned those to 38 while the jack feeding
			// the pedal sat wherever it was left.
			name: "another output device",
			had:  on("bass", "MacBook Pro Speakers", "abc", true),
			says: "MacBook Pro Speakers",
		},
		{
			name: "another reference signal",
			had:  on("bass", "External Headphones", "zzz", true),
			says: "the reference signal",
		},
		{
			// The rig that matters most. An Ampeg SVT reads 12.7% of its
			// energy in the mids with the loop closed and 4.0% with it open.
			name: "the loop closed rather than open",
			had:  on("bass", "External Headphones", "abc", false),
			says: "measuring loop closed",
		},
		{
			// 614 readings were taken before these fields existed. Refusing to
			// add to them would refuse the only library there is.
			name: "a library with nothing to say about its rig",
			had:  measured.Library{},
		},
	} {
		s.Run(tt.name, func() {
			lib := this
			err := sameRig(&lib, tt.had)

			if tt.says == "" {
				s.Require().NoError(err)

				return
			}

			s.Require().ErrorIs(err, errAnotherRig)
			s.Require().ErrorContains(err, tt.says)
		})
	}
}

// TestTakenStampsEachReadingWithItsRun covers task 257: filing a reading under
// the session that took it.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestTakenStampsEachReadingWithItsRun() {
	lib := func() measured.Library {
		return measured.Library{
			Volume:   38,
			Baseline: measured.Figures{Centroid: 155.27},
			Blocks:   map[string]measured.Block{},
		}
	}

	tests := []struct {
		name string
		then func()
	}{
		{
			// The whole point. A reading says which run took it, and the run
			// is in the file beside it.
			name: "a reading is stamped and its run recorded",
			then: func() {
				got := lib()

				taken(&got, measured.Block{ID: "HD2_DistOne"})

				block := got.Blocks["HD2_DistOne"]
				s.Require().Equal(got.Header().Key(), block.Run)

				run, named := got.RunOf(block)
				s.Require().True(named, "the run came from the file")
				s.Require().Equal(38, run.Volume)
			},
		},
		{
			// Every write site calls this and none of them tracks whether the
			// run is registered yet.
			name: "two readings from one run share its entry",
			then: func() {
				got := lib()

				taken(&got, measured.Block{ID: "HD2_DistOne"})
				taken(&got, measured.Block{ID: "HD2_DistTwo"})

				s.Require().Len(got.Runs, 1)
				s.Require().Equal(
					got.Blocks["HD2_DistOne"].Run,
					got.Blocks["HD2_DistTwo"].Run)
			},
		},
		{
			// A header that moves mid-run is a different run, which is what
			// the digest is for: this is how a resumed file comes to hold two.
			name: "a reading taken at another volume is another run",
			then: func() {
				got := lib()

				taken(&got, measured.Block{ID: "HD2_DistOne"})

				got.Volume = 50
				taken(&got, measured.Block{ID: "HD2_DistTwo"})

				s.Require().Len(got.Runs, 2)
				s.Require().NotEqual(
					got.Blocks["HD2_DistOne"].Run,
					got.Blocks["HD2_DistTwo"].Run)

				at, _ := got.RunOf(got.Blocks["HD2_DistOne"])
				s.Require().Equal(38, at.Volume,
					"the earlier reading was relabelled")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestRunsSaysWhenAFileHoldsMoreThanOne covers reporting a mixed library.
//
// Said because the way a library comes to hold more than one run is `--resume`,
// which looks like carrying on rather than like mixing two runs.
func (s *MeasureBlocksTestSuite) TestRunsSaysWhenAFileHoldsMoreThanOne() {
	earlier := measured.Run{Volume: 20}
	later := measured.Run{Volume: 38, Open: true}

	tests := []struct {
		name string
		lib  measured.Library
		// said is whether the remark is printed.
		said bool
	}{
		{
			// The ordinary case, which needs no remark.
			name: "one run says nothing",
			lib: measured.Library{
				Runs: map[string]measured.Run{later.Key(): later},
				Blocks: map[string]measured.Block{
					"a": {Run: later.Key()}, "b": {Run: later.Key()},
				},
			},
		},
		{
			// A library written before runs were recorded, which is not the
			// same as a library from one session: it is a file that cannot
			// say.
			name: "readings naming no run say nothing either",
			lib: measured.Library{
				Blocks: map[string]measured.Block{"a": {}, "b": {}},
			},
		},
		{
			name: "two runs are said, with how many blocks each",
			lib: measured.Library{
				Runs: map[string]measured.Run{
					earlier.Key(): earlier, later.Key(): later,
				},
				Blocks: map[string]measured.Block{
					"a": {Run: earlier.Key()},
					"b": {Run: later.Key()},
					"c": {Run: later.Key()},
				},
			},
			said: true,
		},
		{
			// What resuming the committed library produces: 614 readings that
			// named no run, frozen under the header they were taken with, and
			// this run's beside them.
			name: "carried readings and this run's are two runs",
			lib: measured.Library{
				Runs:   map[string]measured.Run{later.Key(): later},
				Blocks: map[string]measured.Block{"a": {}, "b": {Run: later.Key()}},
			},
			said: true,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			out := runs(tt.lib)

			if !tt.said {
				s.Require().Empty(out)

				return
			}

			s.Require().Contains(out, "may be ranked against every other")
			s.Require().Contains(out, "blocks")
		})
	}
}

// levels is a bench answering a stated level per reading, in order, and the
// last one for every reading after those.
//
// The amplitude is what sets the level, so the figures come back from the same
// arithmetic every other double here goes through rather than from a struct
// this filled in.
type levels struct {
	at    []float64
	calls *int
}

func (b levels) Through(
	_ context.Context,
	signal []float32,
) ([]float32, error) {
	i := *b.calls
	*b.calls++

	if i >= len(b.at) {
		i = len(b.at) - 1
	}

	// A sine at the amplitude that lands near the stated level, which is all
	// `stream` reads.
	out := make([]float32, len(signal))
	amp := math.Pow(10, b.at[i]/20) * math.Sqrt2

	for n := range out {
		out[n] = float32(amp * math.Sin(2*math.Pi*110*float64(n)/sdk.Rate))
	}

	return out, nil
}

func (levels) Name() string { return "a bench with a settling stream" }

// TestStream covers how many readings it spends.
//
// The readings a stream hands back while it is settling are not of the chain,
// and there were two of them on the rig this was written against: a baseline
// taken as the middle of three put itself on one of the two, and the same loop
// read 129.5, 170.8 and 154.1 Hz across three runs minutes apart.
//
// One method and one table, so a case is a row rather than a file.
func (s *MeasureBlocksTestSuite) TestStream() {
	for _, tt := range []struct {
		name string
		// at is the level each reading comes back at, the last repeating.
		at []float64
		// spent is how many readings stream consumes before it is satisfied.
		spent int
	}{
		{
			// The rig this was written against: two readings of the stream
			// and then the loop, to the last digit. Three reads to see two in
			// a row agree.
			name:  "two readings of the stream and then the loop",
			at:    []float64{-58.60, -59.97, -51.04},
			spent: 4,
		},
		{
			// `steady`'s own evidence, where one is unsettled. Two reads to
			// see the pair agree.
			name:  "one reading of the stream",
			at:    []float64{-30, -51.04},
			spent: 3,
		},
		{
			// Settled from the first, which is a stream that was already
			// running. Two reads, because agreeing takes a pair.
			name:  "settled before it was asked",
			at:    []float64{-51.04},
			spent: 2,
		},
		{
			// Never settles, so it gives up rather than spinning. Bounded
			// because a loop that cannot settle has something else wrong.
			name:  "a stream that never settles",
			at:    []float64{-10, -20, -30, -40, -50, -60, -70, -80, -90},
			spent: streamSettles,
		},
	} {
		s.Run(tt.name, func() {
			calls := 0

			s.Require().NoError(stream(context.Background(),
				levels{at: tt.at, calls: &calls}, make([]float32, 4096)))
			s.Require().Equal(tt.spent, calls)
		})
	}
}

// TestStreamReportsABenchThatWillNotRead covers the reading failing.
//
// Said rather than swallowed: a baseline measured on a bench that cannot
// answer is the one reading every other is calibrated against.
func (s *MeasureBlocksTestSuite) TestStreamReportsABenchThatWillNotRead() {
	boom := errors.New("no bench")

	err := stream(context.Background(),
		bench{err: boom}, make([]float32, 4096))

	s.Require().ErrorIs(err, boom)
}

func TestMeasureBlocksTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(MeasureBlocksTestSuite))
}
