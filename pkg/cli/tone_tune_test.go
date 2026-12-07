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
	"github.com/retr0h/toneharness/pkg/sdk/audio"
	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/corpus"
	"github.com/retr0h/toneharness/pkg/sdk/plan"
	"github.com/retr0h/toneharness/pkg/sdk/rig"
	"github.com/retr0h/toneharness/pkg/sdk/solve"
)

// TuneTestSuite covers solving a chain for a target, without hardware.
//
// The bench is a fake that answers the same sine whatever is asked of it, so
// every slope reads as zero and the loop's arithmetic is what is under test
// rather than an amplifier. What a device decides is whether the slopes were
// true, and only the pedal answers that.
type TuneTestSuite struct {
	suite.Suite

	ctrl    *gomock.Controller
	pedal   *mocks.MockTuner
	genre   *mocks.MockGenres
	players *mocks.MockRecorded
	dry     string
}

func (s *TuneTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.pedal = mocks.NewMockTuner(s.ctrl)
	// Every measuring command asks the client which models the attached
	// device has, rather than reading the built-in HX Stomp catalog, so that
	// --catalog and --device reach them.
	s.pedal.EXPECT().Catalog(gomock.Any()).
		DoAndReturn(func(context.Context) (*catalog.Catalog, error) {
			return catalog.BuiltIn()
		}).AnyTimes()
	s.genre = mocks.NewMockGenres(s.ctrl)
	s.players = mocks.NewMockRecorded(s.ctrl)
	s.dry = "../../resources/dry/bass-di-short.wav"

	// The preset read back and rebuilt: every command here takes its chain off
	// the measuring loop before playing it, sending the output to USB rather
	// than to the socket the measuring lead comes from. What that rewrite does
	// is offTheLoop's own test, so it is answered here rather than asserted.
	s.pedal.EXPECT().
		PresetFile(gomock.Any(), gomock.Any()).
		Return(sdk.Reading{Plan: routed()}, nil).AnyTimes()
	s.pedal.EXPECT().
		Compile(gomock.Any(), gomock.Any()).
		Return(sdk.Built{}, nil).AnyTimes()
	// The rig, for its own `instrument:`. The guard comparing the chain
	// against the reference asks the document before the amplifier, because a
	// bass player through a guitar head is still playing bass.
	//
	// With its identifier, because a document always has one and `--extend`
	// writes it back out: a rig with no id produced a ToneSpec the contract
	// refuses, which is a fault in the fixture rather than in the code.
	s.pedal.EXPECT().
		Rig(gomock.Any(), gomock.Any()).
		Return(sdk.Rig{Known: sdk.Known{
			ID:  "matt-freeman",
			Rig: rig.Spec{Instrument: rig.InstrumentBass},
		}}, nil).AnyTimes()
}

// punk is a target with room on every axis, so a chain that cannot move
// arrives rather than churning.
func (s *TuneTestSuite) punk() []audio.Genre {
	// Wide enough that whatever the fake bench answers is inside it, because
	// what is under test here is the loop rather than an amplifier.
	wide := audio.Spread{Low: -1000, Mid: 0, High: 1000}

	return []audio.Genre{{
		Name: "punk", Slug: "punk",
		Across: audio.Across{
			Tracks: 12,
			Low:    wide, Mid: wide, High: wide, Centroid: wide,
		},
	}}
}

// matt is one player's own records, as wide as punk is, so what is under test
// is which target the run read rather than how far the solve got.
func (s *TuneTestSuite) matt() []audio.Player {
	wide := audio.Spread{Low: -1000, Mid: 0, High: 1000}

	return []audio.Player{{
		ID: "matt-freeman", Records: 3,
		Across: audio.Across{
			Tracks: 3,
			Low:    wide, Mid: wide, High: wide, Centroid: wide,
		},
	}}
}

// aimedHigh is a target far enough off that the solve has work to do, and
// tight enough that it cannot shrug the axis off.
func (s *TuneTestSuite) aimedHigh() []audio.Genre {
	return []audio.Genre{{
		Name: "punk", Slug: "punk",
		Across: audio.Across{
			Tracks:   12,
			Centroid: audio.Spread{Low: 380, Mid: 400, High: 420},
		},
	}}
}

// ready makes the pedal answer everything the loop asks of it.
func (s *TuneTestSuite) ready() {
	s.pedal.EXPECT().
		Make(gomock.Any(), gomock.Any()).
		Return(sdk.Made{Plan: plan.Plan{Blocks: []plan.Block{{
			Model:   catalog.ModelID("HD2_AmpSVBeastBrt"),
			Pos:     0,
			Enabled: true,
		}}}}, nil).AnyTimes()
	s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	s.pedal.EXPECT().
		Turn(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

	// The lists as well as the dials. This amplifier's MidFreq is a list of
	// three, so every run of the loop compares it before solving anything, and
	// a suite that expected only Turn was describing a chain of dials only.
	s.pedal.EXPECT().
		Choose(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
}

// readyEndingInACab is ready with a cabinet after the amplifier.
//
// Needed because the squeal guard only applies to a chain that ends in one: a
// loudspeaker is a low pass and cannot add treble, which is the invariant. A
// drive legitimately gives back more than it was handed, so the guard would be
// wrong about it.
func (s *TuneTestSuite) readyEndingInACab() {
	s.pedal.EXPECT().
		Make(gomock.Any(), gomock.Any()).
		Return(sdk.Made{Plan: plan.Plan{Blocks: []plan.Block{
			{Model: catalog.ModelID("HD2_AmpSVBeastBrt"), Pos: 0, Enabled: true},
			{Model: catalog.ModelID("HD2_Cab8x10SVBeast"), Pos: 1, Enabled: true},
		}}}, nil).AnyTimes()
	s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	s.pedal.EXPECT().
		Turn(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	s.pedal.EXPECT().
		Choose(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
}

// opts is a run with the hardware faked out.
func (s *TuneTestSuite) opts() TuneOptions {
	return TuneOptions{
		Client: s.pedal, Genres: s.genre, Players: s.players, Bench: bench{},
		ID: "matt-freeman", Genre: "punk", Corpus: "resources/music/bass",
		Dry: s.dry, Seconds: 0.1, Takes: 2, Passes: 2, Nudge: 0.1,
	}
}

// squeals is a bench that gives back more treble than it was handed, at a level
// a chain could plausibly return.
//
// Which is the invariant the squeal guard rests on: a chain ending in a cabinet
// cannot add energy above 2kHz, because a loudspeaker is a low pass. Loud enough
// to pass the check that anything came back at all, so the two faults are told
// apart rather than one standing in for the other.
type squeals struct{}

func (squeals) Through(
	_ context.Context,
	signal []float32,
) ([]float32, error) {
	out := make([]float32, len(signal))
	for i := range out {
		out[i] = float32(0.2 * math.Sin(2*math.Pi*9000*float64(i)/sdk.Rate))
	}

	return out, nil
}

func (squeals) Name() string { return "a bench that squeals" }

// squealsOnceGrown is clean until a chain has been built twice, then squeals.
//
// Which is how a block that makes a chain feed itself is told from a rig that
// squeals on its own: the first is the loop's to drop and the second is the
// caller's to fix. The count is of readings rather than rounds, so the number
// below is "after the first chain has been measured".
type squealsOnceGrown struct {
	reads int
	// drifting answers a little differently each call, so the first round has
	// real slopes to solve. A bench that repeats itself refuses for want of a
	// slope long before it reaches a second chain.
	drifting sloping
	// after is how many readings the first round takes. The round's own
	// readings are one to settle, one baseline, one per list setting and one
	// per dial, which is more than a round number, so it is counted rather
	// than worked out.
	after int
}

func (b *squealsOnceGrown) Through(
	ctx context.Context,
	signal []float32,
) ([]float32, error) {
	b.reads++

	if b.reads > b.after {
		return squeals{}.Through(ctx, signal)
	}

	return b.drifting.Through(ctx, signal)
}

func (*squealsOnceGrown) Name() string { return "a bench that squeals once grown" }

// failsAfter answers a few readings and then refuses.
//
// A converter that stops mid-run rather than one that was never there, which
// is the case a run cannot tell from a chain giving nothing back unless the
// error is carried rather than swallowed.
type failsAfter struct {
	reads int
	after int
}

func (b *failsAfter) Through(
	ctx context.Context,
	signal []float32,
) ([]float32, error) {
	b.reads++

	if b.reads > b.after {
		return nil, errors.New("the converter stopped answering")
	}

	return bench{}.Through(ctx, signal)
}

func (*failsAfter) Name() string { return "a bench that stops answering" }

// TestTune covers Tune, which solves a chain's controls for a target and says
// how close it got.
//
// One method and one table, so a case is a row rather than a file.
func (s *TuneTestSuite) TestTune() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// Arriving on the first pass.
			name: "a target it can already meet",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				var buf bytes.Buffer
				s.Require().NoError(Tune(context.Background(), &buf, s.opts()))
				s.Require().Contains(buf.String(), "aimed at punk")
			},
		},
		{
			// A loop that gives nothing back, which is a signal path rather than
			// a chain and reads as a squeal if nobody checks the level first.
			name: "a loop that returns nothing",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Bench = bench{quiet: true}
				opts.Keep = filepath.Join(s.T().TempDir(), "listen")

				err := Tune(context.Background(), buffer(), opts)

				s.Require().ErrorIs(err, ErrNoReturn)
				s.Require().ErrorContains(err, "of loss and not a chain")

				// And the audio is on disk, because a refusal is when somebody
				// most wants to listen.
				_, statErr := os.Stat(filepath.Join(opts.Keep, "punk-chain.wav"))
				s.Require().NoError(statErr)
			},
		},
		{
			// The same refusal with nowhere to keep the audio, which is reported
			// instead of the refusal: a caller told the loop is dead and not told
			// the recording was lost has been told half.
			name: "a dead loop with nowhere to keep what it heard",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				flat := filepath.Join(s.T().TempDir(), "file")
				s.Require().NoError(os.WriteFile(flat, []byte("x"), 0o600))

				opts := s.opts()
				opts.Bench = bench{quiet: true}
				opts.Keep = filepath.Join(flat, "under-a-file")

				err := Tune(context.Background(), buffer(), opts)

				s.Require().Error(err)
				s.Require().NotErrorIs(err, ErrNoReturn)
			},
		},
		{
			// The chain feeding itself, which keeps its audio before refusing for
			// the same reason.
			name: "a loop that is oscillating keeps what it heard",
			then: func() {
				s.readyEndingInACab()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Bench = squeals{}
				opts.Keep = filepath.Join(s.T().TempDir(), "listen")

				err := Tune(context.Background(), buffer(), opts)

				s.Require().ErrorIs(err, ErrSquealing)

				_, statErr := os.Stat(filepath.Join(opts.Keep, "punk-chain.wav"))
				s.Require().NoError(statErr, "the squeal is on disk to listen to")
			},
		},
		{
			// An oscillating loop with nowhere to keep the recording, which is
			// reported instead of the squeal for the same reason the dead loop
			// is: half an answer is not one.
			name: "an oscillating loop with nowhere to keep what it heard",
			then: func() {
				s.readyEndingInACab()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				flat := filepath.Join(s.T().TempDir(), "file")
				s.Require().NoError(os.WriteFile(flat, []byte("x"), 0o600))

				opts := s.opts()
				opts.Bench = squeals{}
				opts.Keep = filepath.Join(flat, "under-a-file")

				err := Tune(context.Background(), buffer(), opts)

				s.Require().Error(err)
				s.Require().NotErrorIs(err, ErrSquealing)
			},
		},
		{
			// A run that finishes and cannot keep its audio says so, rather than
			// reporting a tuned chain and failing after.
			name: "a finished run with nowhere to keep what it played",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				flat := filepath.Join(s.T().TempDir(), "file")
				s.Require().NoError(os.WriteFile(flat, []byte("x"), 0o600))

				opts := s.opts()
				opts.Keep = filepath.Join(flat, "under-a-file")

				s.Require().Error(Tune(context.Background(), buffer(), opts))
			},
		},
		{
			// A target nobody measured.
			name: "a genre nothing is tagged with",
			then: func() {
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Genre = "sea shanty"

				err := Tune(context.Background(), buffer(), opts)
				s.Require().ErrorIs(err, ErrNoTarget)
			},
		},
		{
			// A request that aims at nothing.
			name: "no genre at all",
			then: func() {
				opts := s.opts()
				opts.Genre = ""

				s.Require().ErrorIs(Tune(context.Background(), buffer(), opts), ErrNoTarget)
			},
		},
		{
			// One artist's own records rather than the middle of a population,
			// which is the stronger target when the request names a person.
			name: "a player's own records",
			then: func() {
				s.ready()
				s.players.EXPECT().
					MeasuredPlayers(gomock.Any(), "resources/music/bass").
					Return(s.matt(), nil)

				opts := s.opts()
				opts.Genre = ""
				opts.Player = "matt-freeman"

				var buf bytes.Buffer
				s.Require().NoError(Tune(context.Background(), &buf, opts))
				s.Require().Contains(buf.String(), "matt-freeman's own records")
			},
		},
		{
			// Two targets.
			//
			// A genre is the middle of a population and a player is the person
			// being emulated, so they are different figures. Preferring one
			// quietly would solve for something nobody asked for.
			name: "a genre and a player at once",
			then: func() {
				opts := s.opts()
				opts.Player = "matt-freeman"

				s.Require().ErrorIs(Tune(context.Background(), buffer(), opts), ErrOneTarget)
			},
		},
		{
			// A player with nowhere to measure them from. A genre's figures
			// ship in the binary and a player's cannot, because the recordings
			// are not in this repository.
			name: "a player and no corpus",
			then: func() {
				opts := s.opts()
				opts.Genre = ""
				opts.Player = "matt-freeman"
				opts.Corpus = ""

				s.Require().
					ErrorIs(Tune(context.Background(), buffer(), opts), ErrPlayerNeedsCorpus)
			},
		},
		{
			// A player the tree holds nothing for.
			name: "a player the corpus does not have",
			then: func() {
				s.players.EXPECT().
					MeasuredPlayers(gomock.Any(), gomock.Any()).Return(s.matt(), nil)

				opts := s.opts()
				opts.Genre = ""
				opts.Player = "somebody-else"

				s.Require().ErrorIs(Tune(context.Background(), buffer(), opts), ErrNoTarget)
			},
		},
		{
			// A player whose directory is there and whose records are not.
			// Refused rather than aimed at zero, which every axis would read as
			// a gap the whole way.
			name: "a player with no measured records",
			then: func() {
				s.players.EXPECT().
					MeasuredPlayers(gomock.Any(), gomock.Any()).
					Return([]audio.Player{{ID: "matt-freeman"}}, nil)

				opts := s.opts()
				opts.Genre = ""
				opts.Player = "matt-freeman"

				s.Require().ErrorIs(Tune(context.Background(), buffer(), opts), ErrNoTarget)
			},
		},
		{
			// A tree that will not read, asked for a player.
			name: "the corpus will not read for a player",
			then: func() {
				s.players.EXPECT().MeasuredPlayers(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("no recordings under that tree"))

				opts := s.opts()
				opts.Genre = ""
				opts.Player = "matt-freeman"

				err := Tune(context.Background(), buffer(), opts)
				s.Require().ErrorContains(err, "no recordings under that tree")
			},
		},
		{
			// A tree that is not there.
			name: "the corpus will not read",
			then: func() {
				s.genre.EXPECT().MeasuredGenres(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("no recordings under that tree"))

				err := Tune(context.Background(), buffer(), s.opts())
				s.Require().ErrorContains(err, "no recordings under that tree")
			},
		},
		{
			// A tag with no figures behind it.
			name: "a genre that measures as nothing",
			then: func() {
				s.genre.EXPECT().MeasuredGenres(gomock.Any(), gomock.Any()).
					Return([]audio.Genre{{Name: "punk", Slug: "punk"}}, nil)

				err := Tune(context.Background(), buffer(), s.opts())
				s.Require().ErrorIs(err, ErrNoTarget)
			},
		},
		{
			// Gear the catalog cannot realise.
			name: "a rig that will not build",
			then: func() {
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)
				s.pedal.EXPECT().
					Make(gomock.Any(), gomock.Any()).
					Return(sdk.Made{}, errors.New("over the DSP budget"))

				err := Tune(context.Background(), buffer(), s.opts())
				s.Require().ErrorContains(err, "over the DSP budget")
			},
		},
		{
			// A chain the solver cannot touch.
			//
			// A block the catalog does not carry contributes no control, so
			// the chain has nothing to turn. Refused rather than reported as
			// arrived: a request that cannot be acted on is not a request
			// that was satisfied.
			name: "a chain with no dial",
			then: func() {
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)
				s.pedal.EXPECT().
					Make(gomock.Any(), gomock.Any()).
					Return(sdk.Made{Plan: plan.Plan{Blocks: []plan.Block{{
						Model: catalog.ModelID("HD2_NoSuchBlock"),
					}}}}, nil)
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil)

				err := Tune(context.Background(), buffer(), s.opts())
				s.Require().ErrorIs(err, solve.ErrNoKnobs)
			},
		},
		{
			// A device that will not load it.
			name: "the pedal refuses the chain",
			then: func() {
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)
				s.pedal.EXPECT().
					Make(gomock.Any(), gomock.Any()).
					Return(sdk.Made{Plan: plan.Plan{Blocks: []plan.Block{{
						Model: catalog.ModelID("HD2_AmpSVBeastBrt"),
					}}}}, nil)
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).
					Return(errors.New("no reply to opcode 21"))

				err := Tune(context.Background(), buffer(), s.opts())
				s.Require().ErrorContains(err, "no reply to opcode 21")
			},
		},
		{
			// The bench giving up inside the takes rather than on the reading
			// before them. `steady` throws its first away, so a bench that fails
			// every call fails on that discard and never reaches the loop behind
			// it, which is where a run spends its time.
			name: "the bench stops answering part way through the takes",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Bench = &quits{after: 1}

				err := Tune(context.Background(), buffer(), opts)
				s.Require().ErrorContains(err, "the bench gave up mid take")
			},
		},
		{
			// A missing signal.
			name: "a reference that is not there",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Dry = "nowhere.wav"

				s.Require().Error(Tune(context.Background(), buffer(), opts))
			},
		},
		{
			// The guard.
			//
			// Every figure measured by pushing a guitar recording through a
			// bass rig describes the recording rather than the chain, so the
			// solve would spend its dials closing a gap that is the wrong
			// instrument rather than the wrong settings. Refused before a
			// single reading is taken.
			name: "tune refuses a reference for the other instrument",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				// The same recording under a name that says guitar, because the reference's
				// instrument is read off its filename: what is in the file is nobody's to
				// know and a path is what somebody typed.
				body, err := os.ReadFile(s.dry)
				s.Require().NoError(err)

				wrong := filepath.Join(s.T().TempDir(), "guitar-di.wav")
				s.Require().NoError(os.WriteFile(wrong, body, 0o600))

				opts := s.opts()
				opts.Dry = wrong

				err = Tune(context.Background(), buffer(), opts)

				s.Require().ErrorIs(err, ErrWrongInstrument)
				s.Require().ErrorContains(err, "Push a bass recording with --dry")
			},
		},
		{
			// --ask pointing nowhere.
			//
			// The ask is the only account of what was asked for, so a round
			// that solved and could not record it is a failure rather than a
			// note: the settings on the pedal last until the next preset is
			// selected and nothing else remembers why they are there.
			name: "tune reports an ask it cannot append to",
			then: func() {
				s.ready()
				s.pedal.EXPECT().Current(gomock.Any(), gomock.Any()).
					Return(sdk.Reading{Plan: routed()}, nil).AnyTimes()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Ask = filepath.Join(s.T().TempDir(), "nowhere", "ask.yaml")

				s.Require().Error(Tune(context.Background(), buffer(), opts))
			},
		},
		{
			// --out pointing nowhere.
			name: "tune reports somewhere it cannot write",
			then: func() {
				s.ready()
				s.pedal.EXPECT().Current(gomock.Any(), gomock.Any()).
					Return(sdk.Reading{Plan: routed()}, nil).AnyTimes()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Out = filepath.Join(s.T().TempDir(), "nowhere", "tuned.yaml")

				s.Require().Error(Tune(context.Background(), buffer(), opts))
			},
		},
		{
			// The read --out depends on.
			//
			// What is kept is the chain as the device reports it after the
			// dials moved, so a file written when that read failed would be a
			// plan claiming settings nobody read back.
			//
			// Only that read. A preset that will not read back is warned
			// about rather than fatal — offTheLoop says so and carries on —
			// which is TestItWarnsWhenItCannotPutTheOutputBack's subject.
			name: "keeping a tune needs the chain the device is playing",
			then: func() {
				s.ready()
				s.pedal.EXPECT().Current(gomock.Any(), gomock.Any()).
					Return(sdk.Reading{}, errors.New("would not say")).AnyTimes()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Out = filepath.Join(s.T().TempDir(), "tuned.yaml")

				s.Require().ErrorContains(
					Tune(context.Background(), buffer(), opts), "would not say")
			},
		},
		{
			// The device refusing a parameter.
			//
			// Aimed at a target it has to work for, because a loop that has
			// already arrived reads no slopes and so never touches a dial.
			name: "a dial that will not move",
			then: func() {
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.aimedHigh(), nil)
				s.pedal.EXPECT().
					Make(gomock.Any(), gomock.Any()).
					Return(sdk.Made{Plan: plan.Plan{Blocks: []plan.Block{{
						Model: catalog.ModelID("HD2_AmpSVBeastBrt"),
					}}}}, nil)
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil)
				// The lists are compared before any dial is read, so this refusal is only
				// reached once MidFreq has been walked.
				s.pedal.EXPECT().Choose(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).AnyTimes()
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("no reply to opcode 30 within 6s"))

				err := Tune(context.Background(), buffer(), s.opts())
				s.Require().ErrorContains(err, "opcode 30")
			},
		},
		{
			// A solve with nowhere to go.
			//
			// Every slope is zero because the fake bench answers the same
			// signal whatever moves, so no control can close the gap. Refused
			// rather than reported as arrived, because a request nothing can
			// act on is not one that was satisfied.
			name: "a target the chain cannot reach",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).
					Return([]audio.Genre{{
						Name: "punk", Slug: "punk",
						Across: audio.Across{
							Tracks:   12,
							Centroid: audio.Spread{Low: 7000, Mid: 8000, High: 9000},
						},
					}}, nil)

				err := Tune(context.Background(), buffer(), s.opts())
				s.Require().ErrorIs(err, solve.ErrNoKnobs)
			},
		},
		{
			// The applying half.
			//
			// A bench whose answer changes gives every control a slope, so
			// the solve has somewhere to go and the moves reach the pedal.
			// What is asserted is that they were sent, because whether they
			// were the right moves is a question only hardware answers.
			name: "it moves the dials it solved for",
			then: func() {
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.aimedHigh(), nil)
				s.pedal.EXPECT().
					Make(gomock.Any(), gomock.Any()).
					Return(sdk.Made{Plan: plan.Plan{Blocks: []plan.Block{{
						Model: catalog.ModelID("HD2_AmpSVBeastBrt"),
					}}}}, nil)
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil)

				s.pedal.EXPECT().Choose(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).AnyTimes()

				moved := 0
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(context.Context, sdk.Address, float32) error {
						moved++

						return nil
					}).AnyTimes()

				opts := s.opts()
				opts.Bench = &sloping{}
				opts.Passes = 1

				var buf bytes.Buffer
				_ = Tune(context.Background(), &buf, opts)

				s.Require().Positive(moved, "the dials were turned")
			},
		},
		{
			// The conversational half of the loop.
			//
			// A nudge lives on the ask rather than on a flag, because it is a
			// decision about how something should sound and it has to survive
			// the session that made it. The run says what moved, since a
			// target that shifted silently cannot be told from a chain that
			// drifted.
			name: "a nudge on the ask moves the target",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Ask = s.askWith("nudges:\n  - word: darker\n")

				var buf bytes.Buffer
				s.Require().NoError(Tune(context.Background(), &buf, opts))

				s.Require().Contains(buf.String(), `"darker" moves centroid`)
				s.Require().Contains(buf.String(), "of a tolerance")
			},
		},
		{
			// A first answer.
			name: "nothing said leaves the target alone",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Ask = s.askWith("")

				var buf bytes.Buffer
				s.Require().NoError(Tune(context.Background(), &buf, opts))

				s.Require().NotContains(buf.String(), "of a tolerance")
			},
		},
		{
			// Refusing rather than ignoring.
			//
			// Running on with the instruction dropped would report a tone
			// nobody asked for.
			name: "a word it cannot use stops the run",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Ask = s.askWith("nudges:\n  - word: chunky\n")

				err := Tune(context.Background(), buffer(), opts)

				s.Require().ErrorContains(err, "chunky")
			},
		},
		{
			// The path being wrong.
			name: "an ask that is not there is reported",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Ask = filepath.Join(s.T().TempDir(), "nowhere.tone.yaml")

				err := Tune(context.Background(), buffer(), opts)

				s.Require().ErrorContains(err, "nowhere.tone.yaml")
			},
		},
		{
			// Both halves of one word.
			//
			// "Punchier" is a tight low end and a hard attack. This target
			// constrains the low band and says nothing about the attack, so
			// one figure moves and the other is reported as free rather than
			// moved quietly or dropped in silence.
			//
			// It is also the comparative of a word ending in y, which
			// resolves back to "punchy" rather than being refused.
			name: "a word moves what it can and says what it cannot",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Ask = s.askWith("nudges:\n  - word: punchier\n")

				var buf bytes.Buffer
				s.Require().NoError(Tune(context.Background(), &buf, opts))

				s.Require().Contains(buf.String(), `"punchier" moves low`)
				s.Require().Contains(buf.String(), "which this genre leaves free")
			},
		},
		{
			// A file that is not a ToneSpec.
			name: "an ask it cannot read is reported",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				at := filepath.Join(s.T().TempDir(), "ask.yaml")
				s.Require().NoError(os.WriteFile(at, []byte("schema: Config\nversion: \"1.0.0\"\n"), 0o600))

				opts := s.opts()
				opts.Ask = at

				s.Require().Error(Tune(context.Background(), buffer(), opts))
			},
		},
		{
			// Growing, and the round being spent.
			//
			// The dials run out, the shortlist proposes a block, a document is
			// written for it and a second round is tuned from that document.
			// What is asserted is the loop running at all: the shortlist's own
			// sentence, then a second chain measured.
			name: "growing tunes a second chain from the block it proposed",
			then: func() {
				s.ready()
				// Far enough out that the dials cannot close it, while the
				// bench below still answers differently each call so the
				// slopes are real. Both are needed: a target it reaches ends
				// the loop on the first round, and slopes of zero refuse
				// before the loop compares anything.
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).
					Return([]audio.Genre{{
						Name: "punk", Slug: "punk",
						Across: audio.Across{
							Tracks:   12,
							Centroid: audio.Spread{Low: 8800, Mid: 9000, High: 9200},
						},
					}}, nil)
				opts := s.opts()
				opts.Grow = 1
				// A bench that answers differently each call, so the slopes
				// are not all zero and the solve has something to do.
				opts.Bench = &sloping{}

				var buf bytes.Buffer
				s.Require().NoError(Tune(context.Background(), &buf, opts))

				// The proposal, written where only the loop can see it.
				s.Require().Contains(buf.String(), "grow-0.yaml")
				s.Require().Contains(buf.String(), "Build it and tune it again")

				// And a second chain measured, which is the round being spent
				// rather than the shortlist being printed and abandoned.
				s.Require().Equal(2,
					strings.Count(buf.String(), "aimed at punk"),
					"two rounds, so the proposed block was actually tuned")
			},
		},
		{
			// Growing, and the block making it worse.
			//
			// The bench drifts further from this target on every reading, so
			// the second chain measures worse than the first however the
			// block was ranked. That is the rule the loop rests on: a block is
			// kept on a reading of the chain holding it, not on what it did
			// measured alone.
			name: "a block that measures worse is dropped and the chain put back",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).
					Return([]audio.Genre{{
						Name: "punk", Slug: "punk",
						Across: audio.Across{
							Tracks:   12,
							Centroid: audio.Spread{Low: 40, Mid: 50, High: 60},
						},
					}}, nil)

				opts := s.opts()
				opts.Grow = 1
				opts.Bench = &sloping{}

				var buf bytes.Buffer
				s.Require().NoError(Tune(context.Background(), &buf, opts))

				s.Require().Contains(buf.String(), "so it is dropped")
				s.Require().Contains(buf.String(), "the chain is back to")
			},
		},
		{
			// Growing, and the block making the chain oscillate.
			//
			// A squeal on a grown chain is the block's doing: the guard allows
			// a chain the brightness its own blocks account for, so what is
			// left is the chain feeding itself. Dropped like any other block
			// that failed to earn its place, rather than ending the run.
			name: "a block that makes the chain oscillate is dropped",
			then: func() {
				s.readyEndingInACab()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).
					Return(s.aimedHigh(), nil)

				opts := s.opts()
				opts.Grow = 1
				// Clean for the whole of the first round and squealing on the
				// second chain, which is the guard's own order: it refuses
				// before a dial is moved.
				//
				// 25 is how many readings the first round takes here. If that
				// changes the assertion below fails rather than the row
				// quietly passing for another reason, which is what keeps the
				// number honest.
				opts.Bench = &squealsOnceGrown{after: 25}

				var buf bytes.Buffer
				s.Require().NoError(Tune(context.Background(), &buf, opts))

				s.Require().Contains(buf.String(), "made the chain oscillate")
				s.Require().Contains(buf.String(), "the chain is back to")
			},
		},
		{
			// The statistics the shortlist needs.
			//
			// Reported rather than quietly ending the growing, because a run
			// that cannot read them did not establish that there was nothing
			// to add.
			name: "statistics the shortlist cannot read stop the run",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).
					Return([]audio.Genre{{
						Name: "punk", Slug: "punk",
						Across: audio.Across{
							Tracks:   12,
							Centroid: audio.Spread{Low: 8800, Mid: 9000, High: 9200},
						},
					}}, nil)

				was := grammarOf
				grammarOf = func() (*corpus.Stats, error) {
					return nil, errors.New("the packed statistics are truncated")
				}

				defer func() { grammarOf = was }()

				opts := s.opts()
				opts.Grow = 1
				opts.Bench = &sloping{}

				err := Tune(context.Background(), buffer(), opts)
				s.Require().ErrorContains(err, "truncated")
			},
		},
		{
			// No bench and no hardware to open one on.
			//
			// Opened once for the whole run rather than per chain, since which
			// device plays the reference does not change between rounds, so a
			// run that cannot open one says so before it builds anything.
			name: "hardware that cannot be opened is reported",
			then: func() {
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				opts.Bench = nil
				opts.Hardware = "no audio device is called this"

				s.Require().Error(Tune(context.Background(), buffer(), opts))
			},
		},
		{
			// The first reading of a chain.
			//
			// Before any guard and before a dial moves, so a bench that will
			// not answer ends the round rather than being read as a chain that
			// gave nothing back.
			name: "a bench that errors on the first reading is reported",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

				opts := s.opts()
				// Past the noise floor's own takes, so the failure lands on
				// the reading the guards are built on.
				opts.Bench = &failsAfter{after: opts.Takes + 1}

				err := Tune(context.Background(), buffer(), opts)
				s.Require().ErrorContains(err, "the converter stopped")
			},
		},
		{
			// The shortlist at the end of a run that did not grow.
			//
			// Without --grow the loop runs one chain and `--extend` is written
			// from whatever it settled on, so the statistics are read there
			// instead of inside the loop. Reported rather than passed over: a
			// run that could not read them did not establish there was nothing
			// to add.
			name: "statistics the final shortlist cannot read stop the run",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).
					Return([]audio.Genre{{
						Name: "punk", Slug: "punk",
						Across: audio.Across{
							Tracks:   12,
							Centroid: audio.Spread{Low: 8800, Mid: 9000, High: 9200},
						},
					}}, nil)

				was := grammarOf
				grammarOf = func() (*corpus.Stats, error) {
					return nil, errors.New("the packed statistics are truncated")
				}

				defer func() { grammarOf = was }()

				opts := s.opts()
				opts.Bench = &sloping{}
				opts.Extend = filepath.Join(s.T().TempDir(), "extended.yaml")

				err := Tune(context.Background(), buffer(), opts)
				s.Require().ErrorContains(err, "truncated")
			},
		},
		{
			// The clearing that keeps a stale proposal out.
			//
			// The document's name is built from the rig and the round, so it
			// is the same path every run and is cleared before the round that
			// writes it. A directory in its place cannot be cleared, and that
			// is said rather than passed over: the test for "did this round
			// propose a block" is the file being there, so a clearing that
			// failed would read a leftover as this run's answer.
			name: "a proposal that cannot be cleared is reported",
			then: func() {
				s.ready()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).
					Return([]audio.Genre{{
						Name: "punk", Slug: "punk",
						Across: audio.Across{
							Tracks:   12,
							Centroid: audio.Spread{Low: 8800, Mid: 9000, High: 9200},
						},
					}}, nil)

				// Not empty, so Remove refuses it.
				at := filepath.Join(os.TempDir(), "matt-freeman.grow-0.yaml")
				s.Require().NoError(os.RemoveAll(at))
				s.Require().NoError(os.MkdirAll(filepath.Join(at, "held"), 0o750))

				defer func() { _ = os.RemoveAll(at) }()

				opts := s.opts()
				opts.Grow = 1
				opts.Bench = &sloping{}

				err := Tune(context.Background(), buffer(), opts)
				s.Require().ErrorContains(err, "clearing")
			},
		},
		{
			// Growing, with nowhere to grow into.
			//
			// A chain that has filled the device is extend's answer rather than
			// this loop's, and it writes no document, so the round that would
			// have been spent building one is not spent.
			name: "a chain that has filled the device stops the loop",
			then: func() {
				full := make([]plan.Block, 0, 8)
				for i := range 8 {
					full = append(full, plan.Block{
						Model:   catalog.ModelID("HD2_AmpSVBeastBrt"),
						Pos:     i,
						Enabled: true,
					})
				}

				s.pedal.EXPECT().
					Make(gomock.Any(), gomock.Any()).
					Return(sdk.Made{Plan: plan.Plan{Blocks: full}}, nil).AnyTimes()
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).
					Return(nil).AnyTimes()
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).AnyTimes()
				s.pedal.EXPECT().Choose(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).AnyTimes()
				s.genre.EXPECT().
					MeasuredGenres(gomock.Any(), gomock.Any()).
					Return(s.aimedHigh(), nil)

				opts := s.opts()
				opts.Grow = 2
				opts.Bench = &sloping{}

				var buf bytes.Buffer
				s.Require().NoError(Tune(context.Background(), &buf, opts))

				s.Require().Contains(buf.String(), "all a HX Stomp has room for")
				s.Require().NotContains(buf.String(), "so it is dropped")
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

// buffer is somewhere for a run's report to go when nothing reads it.
func buffer() *bytes.Buffer { return &bytes.Buffer{} }

// sloping is a bench whose answer changes every time it is asked.
//
// Which is what makes a slope non-zero and so what makes the solver produce a
// move at all. The fake that answers identically is enough to test the
// arithmetic of arriving; nothing reaches the applying half without this.
// sloping is a bench whose answer changes every time it is asked.
//
// Which is what makes a slope non-zero, and so what makes the solver produce a
// move at all. A bench answering identically reads every slope as zero, which
// is enough for the paths that never solve and for nothing past them.
type sloping struct {
	calls int
	// quietAfter is when it starts answering near-silence, which is what a
	// control turned to its bottom stop does to a chain.
	quietAfter int
}

func (b *sloping) Through(
	ctx context.Context,
	signal []float32,
) ([]float32, error) {
	b.calls++

	if b.quietAfter > 0 && b.calls > b.quietAfter {
		return bench{quiet: true}.Through(ctx, signal)
	}

	out := make([]float32, len(signal))
	hz := 110 + float64(b.calls)*7

	for i := range out {
		out[i] = float32(0.2 * math.Sin(2*math.Pi*hz*float64(i)/sdk.Rate))
	}

	return out, nil
}

func (*sloping) Name() string { return "a bench that answers differently" }

// TestRestored covers restored, which puts a chain back without measuring it
// again.
//
// Its own method because the loop only reaches it when a longer chain measured
// worse, and that depends on what a bench answers. What matters here is what it
// does to the device, which does not.
//
// One method and one table, so a case is a row rather than a file.
func (s *TuneTestSuite) TestRestored() {
	best := func() attempted {
		knob := solve.Knob{
			Block: 0, Param: 1, Control: "HD2_AmpSVBeastBrt Drive",
			Setting: "Drive", Low: 0, High: 1,
		}

		return attempted{
			preset: "the-shorter-chain.hlx",
			knobs:  []solve.Knob{knob},
			made: sdk.Made{Plan: plan.Plan{Blocks: []plan.Block{
				{Model: catalog.ModelID("HD2_AmpSVBeastBrt"), Pos: 0},
				{Model: catalog.ModelID("HD2_Cab8x10SVBeast"), Pos: 1},
			}}},
			did: round{steps: []solve.Step{{Knob: knob, To: 0.42}}},
			out: 2.4,
		}
	}

	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The point of it.
			//
			// The device is left holding whatever the last round played, so a
			// loop that preferred the shorter chain and walked away would
			// leave the pedal on the longer one and every claim in the answer
			// would be about a chain the hardware is not playing.
			name: "the chain it kept is selected and its controls written again",
			then: func() {
				s.pedal.EXPECT().Play(gomock.Any(), "the-shorter-chain.hlx").
					Return(nil)
				s.pedal.EXPECT().
					Turn(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)

				var buf bytes.Buffer

				got, err := restored(
					context.Background(), &buf, s.opts(), best())

				s.Require().NoError(err)
				s.Require().Equal(2.4, got.out, "the reading it already had")
				s.Require().Contains(buf.String(), "back to 2 blocks")
			},
		},
		{
			// A preset the device will not select.
			name: "a device that will not play it is reported",
			then: func() {
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).
					Return(errors.New("no reply to opcode 17 within 6s"))

				_, err := restored(
					context.Background(), buffer(), s.opts(), best())

				s.Require().ErrorContains(err, "opcode 17")
			},
		},
		{
			// A dial it will not move.
			//
			// Reported rather than passed over, because a chain put back with
			// one control missing is not the chain that was measured.
			name: "a dial that will not move is reported",
			then: func() {
				s.pedal.EXPECT().Play(gomock.Any(), gomock.Any()).Return(nil)
				s.pedal.EXPECT().
					Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("no reply to opcode 30 within 6s"))

				_, err := restored(
					context.Background(), buffer(), s.opts(), best())

				s.Require().ErrorContains(err, "opcode 30")
			},
		},
	} {
		s.Run(tt.name, func() {
			s.SetupTest()

			tt.then()
		})
	}
}

// TestLand covers land, which applies a pass's moves and backs off if they
// muted the chain.
//
// One method and one table, so a case is a row rather than a file.
func (s *TuneTestSuite) TestLand() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The guard on silence.
			//
			// Called directly, because reaching it through a whole run means
			// counting how many readings a chain of eleven dials takes and a
			// test that knows that breaks when a block gains a parameter.
			//
			// The failure it exists for reported the solver working. A first
			// pass reached one tolerance out partly by taking the amplifier's
			// Master from 1.0 to 0.037, and the pass after it read 643
			// tolerances out because every figure was computed on hiss. Level
			// is not an axis any corpus states, so nothing in the target
			// defends it, and two takes of silence agree to the last digit so
			// the noise floor cannot catch it either.
			name: "land backs off when the moves spend the level",
			then: func() {
				tried := []float32{}
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, _ sdk.Address, to float32) error {
						tried = append(tried, to)

						return nil
					}).AnyTimes()

				knob := solve.Knob{Block: 0, Param: 6, Control: "Master", At: 1, Low: 0, High: 1}
				steps := []solve.Step{{Knob: knob, By: -0.96, To: 0.04}}

				var buf bytes.Buffer

				landed, err := land(context.Background(), &buf, s.opts(), bench{quiet: true},
					make([]float32, 64), []solve.Knob{knob}, steps, 0)

				s.Require().NoError(err, "a move that cannot land is not a failed run")
				s.Require().False(landed)
				s.Require().Contains(buf.String(), "spent the level")
				s.Require().Contains(buf.String(), "back where this pass found them")

				s.Require().Len(tried, backoffs+1,
					"it halved its move, tried again, and put the dial back")
				s.Require().InDelta(0.04, tried[0], 0.001, "the whole move first")
				s.Require().InDelta(0.52, tried[1], 0.001, "then half of it")
				s.Require().Greater(tried[2], tried[1], "and half again, from where it began")
				s.Require().InDelta(1, tried[backoffs], 0.001,
					"and last where the pass found it")
			},
		},
		{
			// The ordinary pass.
			name: "land accepts moves that keep the chain audible",
			then: func() {
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).Times(1)

				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}
				knobs := []solve.Knob{knob}
				steps := []solve.Step{{Knob: knob, By: 0.2, To: 0.6}}

				var buf bytes.Buffer

				landed, err := land(context.Background(), &buf, s.opts(), bench{},
					make([]float32, 64), knobs, steps, -200)

				s.Require().NoError(err)
				s.Require().True(landed)

				s.Require().InDelta(0.6, knobs[0].At, 0.001,
					"and the knob remembers where it landed")
			},
		},
		{
			// The revert itself failing.
			//
			// Reported rather than swallowed, because the whole point of putting
			// the dials back is that the chain is where the pass found it, and a
			// caller told that happened when it did not goes on to read the next
			// pass off a chain nobody knows the state of.
			name: "land reports a device that refuses to put the dials back",
			then: func() {
				gone := errors.New("device refused the request")

				gomock.InOrder(
					s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
						Return(nil).Times(backoffs),
					s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
						Return(gone),
				)

				knob := solve.Knob{Block: 0, Param: 6, Control: "Master", At: 1, Low: 0, High: 1}

				_, err := land(context.Background(), buffer(), s.opts(),
					bench{quiet: true}, make([]float32, 64), []solve.Knob{knob},
					[]solve.Step{{Knob: knob, By: -0.96, To: 0.04}}, 0)

				s.Require().ErrorIs(err, gone)
			},
		},
		{
			// The same, one layer up.
			name: "land reports a device that refuses",
			then: func() {
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("device refused the request"))

				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}

				var buf bytes.Buffer

				_, err := land(context.Background(), &buf, s.opts(), bench{},
					make([]float32, 64), []solve.Knob{knob},
					[]solve.Step{{Knob: knob, By: 0.2, To: 0.6}}, -200)

				s.Require().ErrorContains(err, "device refused")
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

// TestConverge covers converge, which runs the loop until the target is met
// or it stops improving.
//
// One method and one table, so a case is a row rather than a file.
func (s *TuneTestSuite) TestConverge() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The loop meeting its target and stopping.
			name: "converge arrives",
			then: func() {
				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}

				var buf bytes.Buffer

				// A tolerance wider than anything the bench can read, so the first pass is
				// already inside it.
				aims := map[audio.Figure]solve.Aim{
					audio.KeyCentroid: {Want: 0, Tol: 100000},
				}

				s.Require().NoError(second(converge(context.Background(), &buf, s.opts(),
					bench{}, make([]float32, 64), "preset.hlx", []solve.Knob{knob}, aims, -200)))

				s.Require().Contains(buf.String(), "pass 1")
				s.Require().NotContains(buf.String(), "pass 2", "it stopped when it arrived")
			},
		},
		{
			// A target out of reach.
			//
			// The bench's centroid climbs every reading and the target sits
			// below where it starts, so each pass is further out than the
			// last. Reported rather than run to the pass limit: a chain that
			// cannot reach a target says so, and the gear being wrong for the
			// sound is a real answer to somebody who owns that gear.
			name: "converge stops when it stops improving",
			then: func() {
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).AnyTimes()

				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}

				opts := s.opts()
				opts.Passes = 4

				var buf bytes.Buffer

				aims := map[audio.Figure]solve.Aim{
					audio.KeyCentroid: {Want: 10, Tol: 1},
				}

				s.Require().NoError(second(converge(context.Background(), &buf, opts,
					&sloping{}, make([]float32, 64), "preset.hlx", []solve.Knob{knob}, aims, -200)))

				s.Require().Contains(buf.String(), "stopped improving")
				s.Require().Contains(buf.String(), "will not reach this target")

				// And the dials go back to the pass that read best, because a
				// pass's residual is measured before its own moves: the pass
				// reporting worse is reporting what the last pass's moves did,
				// and `land` has already turned those dials.
				s.Require().Contains(buf.String(), "go back to this run's best reading")
			},
		},
		{
			// A convergence that read nothing has no best chain to go back to.
			//
			// No passes at all, which is a run somebody asked for zero of. It
			// reaches the same ending every other run does, so the ending has to
			// cope with there being nothing to restore.
			name: "converge with no passes keeps nothing",
			then: func() {
				opts := s.opts()
				opts.Passes = 0

				var buf bytes.Buffer

				did, err := converge(context.Background(), &buf, opts, bench{},
					make([]float32, 64), "preset.hlx", nil,
					map[audio.Figure]solve.Aim{audio.KeyCentroid: {Want: 10, Tol: 1}}, -200)

				s.Require().NoError(err)
				s.Require().Empty(did.steps)
				s.Require().NotContains(buf.String(), "go back to this run's best")
			},
		},
		{
			// Nothing to put back, because the best reading is the chain's own
			// dials. A reading can come back worse without a dial having moved,
			// so the restore has to cope with having no move to make.
			name: "keeping has nothing to put back",
			then: func() {
				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}

				did, err := keeping(context.Background(), buffer(), s.opts(),
					bench{}, make([]float32, 64), []solve.Knob{knob},
					map[audio.Figure]solve.Aim{audio.KeyCentroid: {Want: 9000, Tol: 1}},
					round{}, kept{worst: 0, at: []float64{0.4}})

				s.Require().NoError(err)
				s.Require().NotNil(did.read, "and it reports what it just read")
			},
		},
		{
			// The bench failing on that last reading.
			//
			// Reported rather than carried on from, because the whole point of
			// the reading is to decide between two chains, and a run that cannot
			// take it does not know which one it is holding.
			name: "keeping reports a bench that fails on the last reading",
			then: func() {
				gone := errors.New("the device stopped answering")

				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}

				_, err := keeping(context.Background(), buffer(), s.opts(),
					bench{err: gone}, make([]float32, 64), []solve.Knob{knob},
					map[audio.Figure]solve.Aim{audio.KeyCentroid: {Want: 9000, Tol: 1}},
					round{}, kept{worst: 1.5, at: []float64{0.9}})

				s.Require().ErrorIs(err, gone)
			},
		},
		{
			// The device refusing while the dials are put back.
			//
			// Reported rather than swallowed, because the caller is about to
			// write out the chain it believes the device holds, and a restore
			// that half happened is a plan describing settings nothing has.
			name: "keeping reports a device that refuses to put the dials back",
			then: func() {
				gone := errors.New("device refused the request")

				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(gone)

				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.9, Low: 0, High: 1}

				// A bench reading worse than the best, so the dials are put back
				// and the refusal is reached.
				_, err := keeping(context.Background(), buffer(), s.opts(),
					bench{}, make([]float32, 64), []solve.Knob{knob},
					map[audio.Figure]solve.Aim{audio.KeyCentroid: {Want: 9000, Tol: 1}},
					round{}, kept{worst: 1.5, at: []float64{0.4}})

				s.Require().ErrorIs(err, gone)
			},
		},
		{
			// The device refusing while the pass is being landed.
			//
			// Its own case rather than folded into the bench's failures, because
			// landing is the only place the loop writes to the device after the
			// slopes are read, and a refusal there leaves the chain half moved.
			name: "converge reports a device that refuses while landing",
			then: func() {
				gone := errors.New("device refused the request")

				// Two for the slope, read away from the knob and back, then the
				// first move of the pass itself.
				gomock.InOrder(
					s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
						Return(nil).Times(2),
					s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
						Return(gone),
				)

				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}

				aims := map[audio.Figure]solve.Aim{
					audio.KeyCentroid: {Want: 10, Tol: 1},
				}

				s.Require().ErrorIs(second(converge(context.Background(), buffer(),
					s.opts(), &sloping{}, make([]float32, 64), "preset.hlx",
					[]solve.Knob{knob}, aims, -200)), gone)
			},
		},
		{
			// The third way it gives up, and the one that keeps the chain.
			//
			// A pass whose moves cannot be made without spending the level is
			// not a pass. The dials go back where it found them and the loop
			// stops there, rather than running on over a chain quieter than the
			// target asked for: once the level is down, every figure the next
			// pass reads is measured on the damage.
			name: "converge stops when closing the target costs the level",
			then: func() {
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).AnyTimes()

				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}

				opts := s.opts()
				opts.Passes = 4

				var buf bytes.Buffer

				aims := map[audio.Figure]solve.Aim{
					audio.KeyCentroid: {Want: 10, Tol: 1},
				}

				// Loud enough to read a slope from, silent from the moment the
				// pass applies its moves. Settled at zero, which no reading of
				// this bench comes within `drift` of.
				did, err := converge(context.Background(), &buf, opts,
					&sloping{quietAfter: 2}, make([]float32, 64), "preset.hlx",
					[]solve.Knob{knob}, aims, 0)

				s.Require().NoError(err, "a chain that cannot be turned is a result")
				s.Require().Contains(buf.String(), "back where this pass found them")
				s.Require().Contains(buf.String(), "costs the level")
				s.Require().NotContains(buf.String(), "pass 2",
					"it stopped rather than reading the next pass off a quiet chain")
				s.Require().Empty(did.steps,
					"and kept no moves, because nothing holds them")
			},
		},
		{
			// The other way it gives up.
			name: "converge runs out of passes",
			then: func() {
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).AnyTimes()

				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}

				opts := s.opts()
				opts.Passes = 1

				var buf bytes.Buffer

				aims := map[audio.Figure]solve.Aim{
					audio.KeyCentroid: {Want: 9000, Tol: 1},
				}

				s.Require().NoError(second(converge(context.Background(), &buf, opts,
					&sloping{}, make([]float32, 64), "preset.hlx", []solve.Knob{knob}, aims, -200)))

				s.Require().Contains(buf.String(), "1 passes and still")
			},
		},
		{
			// The audio loop going away mid-run.
			//
			// Four places read from it, and every one of them has to say so
			// rather than carry on with whatever the last reading was. A
			// campaign that hangs or invents a figure on block two hundred
			// looks exactly like one still working.
			name: "the bench failing is reported",
			then: func() {
				gone := errors.New("the device stopped answering")

				knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}
				aims := map[audio.Figure]solve.Aim{audio.KeyCentroid: {Want: 400, Tol: 5}}

				s.Run("measuring the noise floor", func() {
					s.ready()
					s.genre.EXPECT().
						MeasuredGenres(gomock.Any(), gomock.Any()).Return(s.punk(), nil)

					opts := s.opts()
					opts.Bench = bench{err: gone}

					s.Require().ErrorIs(Tune(context.Background(), buffer(), opts), gone)
				})

				s.Run("reading where the chain sits", func() {
					s.Require().ErrorIs(second(converge(context.Background(), buffer(),
						s.opts(), bench{err: gone}, make([]float32, 64), "preset.hlx",
						[]solve.Knob{knob}, aims, -200)), gone)
				})

				s.Run("reading a slope", func() {
					s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
						Return(nil).AnyTimes()

					s.Require().ErrorIs(slopes(context.Background(), bench{err: gone},
						make([]float32, 64), s.opts(), []solve.Knob{knob},
						map[audio.Figure]float64{audio.KeyCentroid: 100}), gone)
				})

				s.Run("checking whether a pass muted the chain", func() {
					s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
						Return(nil).AnyTimes()

					_, err := land(context.Background(), buffer(), s.opts(),
						bench{err: gone}, make([]float32, 64), []solve.Knob{knob},
						[]solve.Step{{Knob: knob, By: 0.2, To: 0.6}}, -200)

					s.Require().ErrorIs(err, gone)
				})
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

// TestSlopes covers slopes, which reads what each control does from where the
// chain currently sits.
//
// One method and one table, so a case is a row rather than a file.
func (s *TuneTestSuite) TestSlopes() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// A control already at its maximum.
			//
			// Nudged away from whichever stop it is against, because a
			// control at its top cannot be pushed further and would otherwise
			// read as having no slope at all.
			name: "slopes reads downward from a top stop",
			then: func() {
				var asked []float32

				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, _ sdk.Address, to float32) error {
						asked = append(asked, to)

						return nil
					}).Times(2)

				knobs := []solve.Knob{
					{Block: 0, Param: 6, Control: "Master", At: 1, Low: 0, High: 1},
				}

				s.Require().NoError(slopes(context.Background(), &sloping{},
					make([]float32, 64), s.opts(), knobs,
					map[audio.Figure]float64{audio.KeyCentroid: 100}))

				s.Require().Len(asked, 2)
				s.Require().Less(asked[0], float32(1), "nudged down, not up past its stop")
				s.Require().InDelta(1, asked[1], 0.0001, "and put back where it was")
				s.Require().NotZero(knobs[0].Slope[audio.KeyCentroid],
					"a control at its stop still has a slope")
			},
		},
		{
			// The pedal saying no mid-read.
			name: "slopes reports a device that refuses",
			then: func() {
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("no reply to opcode 30 within 6s"))

				knobs := []solve.Knob{
					{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1},
				}

				err := slopes(context.Background(), &sloping{}, make([]float32, 64),
					s.opts(), knobs, map[audio.Figure]float64{audio.KeyCentroid: 100})

				s.Require().ErrorContains(err, "opcode 30")
			},
		},
		{
			// The second move failing.
			//
			// A control left where a slope was read is a control the next
			// reading is taken through, so failing to put one back skews
			// every figure after it.
			name: "slopes reports a control it cannot put back",
			then: func() {
				first := s.pedal.EXPECT().
					Turn(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
				s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("device refused the request")).After(first)

				knobs := []solve.Knob{
					{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1},
				}

				err := slopes(context.Background(), &sloping{}, make([]float32, 64),
					s.opts(), knobs, map[audio.Figure]float64{audio.KeyCentroid: 100})

				s.Require().ErrorContains(err, "device refused")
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

// TestApplyReportsADeviceThatRefuses covers a move the pedal will not take.
func (s *TuneTestSuite) TestApplyReportsADeviceThatRefuses() {
	s.pedal.EXPECT().Turn(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(errors.New("device refused the request"))

	knob := solve.Knob{Block: 0, Param: 1, Control: "Bass", At: 0.4, Low: 0, High: 1}

	err := apply(context.Background(), s.opts(), []solve.Knob{knob},
		[]solve.Step{{Knob: knob, By: 0.2, To: 0.6}})

	s.Require().ErrorContains(err, "device refused")
}

// second is the error from a call that also answers what it did, for a case
// that is only asserting the error.
func second(
	_ round,
	err error,
) error {
	return err
}

// TestAimed covers what a pass prints: the residual per axis and the moves.
//
// One method and one table, so a case is a row rather than a file.
func (s *TuneTestSuite) TestAimed() {
	step := func(capped bool) solve.Result {
		return solve.Result{
			Residual: map[audio.Figure]float64{
				audio.KeyCentroid: 2.4, audio.KeyLow: 0.3,
			},
			Steps: []solve.Step{{
				Knob: solve.Knob{
					Control: "HD2_AmpSVBeastBrt Master", At: 1, Low: 0, High: 1,
				},
				By: -0.1, To: 0.9, Capped: capped,
			}},
		}
	}

	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// An axis outside its tolerance is marked and an axis inside one
			// is not, and the moves follow in the order the solve gave them.
			name: "a pass prints its residuals worst first",
			then: func() {
				var buf bytes.Buffer

				aimed(&buf, 2, step(false), 2.4)

				out := buf.String()
				s.Require().Contains(out, "pass 2, 2.4 tolerances out")
				s.Require().Contains(out, "-> centroid")
				s.Require().Contains(out, "   low")
				s.Require().NotContains(out, "-> low",
					"an axis inside its tolerance is not marked")
				s.Require().Contains(out, "1.000 to    0.900")
				s.Require().NotContains(out, "slope carries")
			},
		},
		{
			// Task 253. A shortened move has to say so: it is as far as that
			// control's slope carries, and the rest of the distance is for the
			// next pass to re-measure. Somebody reading a pass that moved a
			// dial a third of what the arithmetic asked for should be able to
			// see why.
			name: "a capped move says it is as far as the slope carries",
			then: func() {
				var buf bytes.Buffer

				aimed(&buf, 1, step(true), 2.4)

				s.Require().Contains(buf.String(),
					"as far as its slope carries")
			},
		},
	} {
		s.Run(tt.name, func() {
			s.SetupTest()

			tt.then()
		})
	}
}

// keepOpts is a run that keeps nothing, which every row turns on for itself.
func (s *TuneTestSuite) keepOpts() TuneOptions {
	return TuneOptions{Player: "mike-dirnt", Corpus: "resources/music/bass"}
}

// TestKeepTakes covers writing the pair of readings out.
//
// The loop answers in ten figures and reduces everything else away. Ten figures
// can every one sit inside tolerance while the sound is plainly wrong, and the
// first run that kept the audio proved it: the figures said the loop was
// oscillating and the recording was a flat noise floor, which is the opposite
// fault with the opposite fix.
func (s *TuneTestSuite) TestKeepTakes() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// Off unless asked for, because a campaign is hundreds of readings.
			name: "keeping nothing writes nothing",
			then: func() {
				dir := s.T().TempDir()
				at := filepath.Join(dir, "unused")

				s.Require().NoError(keepTakes(buffer(), s.keepOpts(),
					make([]float32, 8), make([]float32, 8)))

				_, err := os.Stat(at)
				s.Require().Error(err, "nothing was written")
			},
		},
		{
			// Both halves, because one on its own says little: the dry file is
			// what every chain is measured with and the take is what this chain
			// did to it.
			name: "keeping writes what went in and what came back",
			then: func() {
				dir := s.T().TempDir()

				opts := s.keepOpts()
				opts.Keep = filepath.Join(dir, "listen")

				w := buffer()

				s.Require().NoError(keepTakes(w, opts,
					make([]float32, 64), make([]float32, 64)))

				for _, name := range []string{"mike-dirnt-dry.wav", "mike-dirnt-chain.wav"} {
					_, err := os.Stat(filepath.Join(opts.Keep, name))
					s.Require().NoError(err, "%s is there", name)
					s.Require().Contains(w.String(), name)
				}
			},
		},
		{
			// A genre names itself, because there is no player to name.
			name: "a genre run names itself",
			then: func() {
				opts := TuneOptions{Genre: "punk", Keep: filepath.Join(s.T().TempDir(), "k")}

				s.Require().NoError(keepTakes(buffer(), opts,
					make([]float32, 8), make([]float32, 8)))

				_, err := os.Stat(filepath.Join(opts.Keep, "punk-dry.wav"))
				s.Require().NoError(err)
			},
		},
		{
			// Somewhere to put them that will not take a file.
			name: "keeping reports a take it cannot write",
			then: func() {
				opts := s.keepOpts()
				opts.Keep = filepath.Join(s.T().TempDir(), "listen")

				// A directory standing where the first file has to go.
				s.Require().NoError(os.MkdirAll(
					filepath.Join(opts.Keep, "mike-dirnt-dry.wav"), 0o750))

				s.Require().Error(keepTakes(buffer(), opts,
					make([]float32, 8), make([]float32, 8)))
			},
		},
		{
			// Nowhere to put them.
			name: "keeping reports a directory it cannot make",
			then: func() {
				flat := filepath.Join(s.T().TempDir(), "file")
				s.Require().NoError(os.WriteFile(flat, []byte("x"), 0o600))

				opts := s.keepOpts()
				opts.Keep = filepath.Join(flat, "under-a-file")

				s.Require().Error(keepTakes(buffer(), opts,
					make([]float32, 8), make([]float32, 8)))
			},
		},
	} {
		s.Run(tt.name, func() { tt.then() })
	}
}

// TestDeadLoop covers reporting a loop that gave nothing back.
func (s *TuneTestSuite) TestDeadLoop() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The pair is kept first, because a refusal is when somebody most
			// wants to listen.
			name: "a dead loop keeps what it heard and says so",
			then: func() {
				opts := s.keepOpts()
				opts.Keep = filepath.Join(s.T().TempDir(), "listen")

				err := deadLoop(buffer(), opts, make([]float32, 8),
					make([]float32, 8), "66dB of loss")

				s.Require().ErrorIs(err, ErrNoReturn)
				s.Require().ErrorContains(err, "66dB of loss")

				_, statErr := os.Stat(filepath.Join(opts.Keep, "mike-dirnt-chain.wav"))
				s.Require().NoError(statErr, "and the take is on disk")
			},
		},
		{
			// Nowhere to keep it is reported instead, because a caller told the
			// loop is dead and not told the audio was lost has been told half.
			name: "a dead loop reports audio it could not keep",
			then: func() {
				flat := filepath.Join(s.T().TempDir(), "file")
				s.Require().NoError(os.WriteFile(flat, []byte("x"), 0o600))

				opts := s.keepOpts()
				opts.Keep = filepath.Join(flat, "under-a-file")

				err := deadLoop(buffer(), opts, make([]float32, 8),
					make([]float32, 8), "66dB of loss")

				s.Require().Error(err)
				s.Require().NotErrorIs(err, ErrNoReturn)
			},
		},
	} {
		s.Run(tt.name, func() { tt.then() })
	}
}

// TestKeepPlayed covers the reading taken at the end of a run.
func (s *TuneTestSuite) TestKeepPlayed() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			name: "keeping nothing takes no reading",
			then: func() {
				gone := errors.New("the bench would have been asked")

				s.Require().NoError(keepPlayed(context.Background(), buffer(),
					s.keepOpts(), bench{err: gone}, make([]float32, 64)))
			},
		},
		{
			name: "keeping takes one more reading",
			then: func() {
				opts := s.keepOpts()
				opts.Keep = filepath.Join(s.T().TempDir(), "listen")

				s.Require().NoError(keepPlayed(context.Background(), buffer(),
					opts, bench{}, make([]float32, 64)))

				_, err := os.Stat(filepath.Join(opts.Keep, "mike-dirnt-chain.wav"))
				s.Require().NoError(err)
			},
		},
		{
			name: "keeping reports a bench that will not answer",
			then: func() {
				gone := errors.New("the bench gave up")

				opts := s.keepOpts()
				opts.Keep = filepath.Join(s.T().TempDir(), "listen")

				s.Require().ErrorIs(keepPlayed(context.Background(), buffer(),
					opts, bench{err: gone}, make([]float32, 64)), gone)
			},
		},
	} {
		s.Run(tt.name, func() { tt.then() })
	}
}

// corpusWithStems builds the layout a measured player has on disk.
//
// Built rather than pointed at the real one, because the recordings are not in
// this repository and never will be: they are somebody's records, the tree says
// so, and a test that needs them passes here and fails everywhere else.
func (s *TuneTestSuite) corpusWithStems(
	player string,
	records ...string,
) string {
	root := s.T().TempDir()

	for _, record := range records {
		at := filepath.Join(root, player, "stems", "htdemucs", record)
		s.Require().NoError(os.MkdirAll(at, 0o750))
		s.Require().NoError(os.WriteFile(
			filepath.Join(at, "bass.wav"), []byte("not really audio"), 0o600))
	}

	return root
}

// TestHeard covers naming the bass a target was measured from.
func (s *TuneTestSuite) TestHeard() {
	for _, tt := range []struct {
		name string
		// player and records are the tree that gets built, where there is one.
		player  string
		records []string
		// who and where are what the run was aimed at.
		who   string
		genre string
		says  string
	}{
		{
			// The point of the pair: something to hold the two takes against.
			name:    "a player's own stems",
			player:  "mike-dirnt",
			records: []string{"longview", "holiday"},
			who:     "mike-dirnt",
			says:    "bass.wav",
		},
		{
			// A genre is the spread across every player who plays it, so there
			// is no one recording it can be held against.
			name:    "a genre names nothing",
			player:  "mike-dirnt",
			records: []string{"longview"},
			genre:   "punk",
		},
		{
			name:    "a player nobody has measured",
			player:  "mike-dirnt",
			records: []string{"longview"},
			who:     "nobody",
		},
	} {
		s.Run(tt.name, func() {
			opts := TuneOptions{Player: tt.who, Genre: tt.genre}
			if tt.player != "" {
				opts.Corpus = s.corpusWithStems(tt.player, tt.records...)
			}

			w := buffer()

			heard(w, opts)

			if tt.says == "" {
				s.Require().Empty(w.String())

				return
			}

			s.Require().Contains(w.String(), tt.says)
			s.Require().Contains(w.String(), "was measured from")

			for _, record := range tt.records {
				s.Require().Contains(w.String(), record, "every record is named")
			}
		})
	}
}

// TestHeardWithNoCorpus covers a run that cannot look anywhere.
func (s *TuneTestSuite) TestHeardWithNoCorpus() {
	w := buffer()

	heard(w, TuneOptions{Player: "mike-dirnt"})

	s.Require().Empty(w.String())
}

func TestTuneTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(TuneTestSuite))
}

// askWith writes a document carrying a nudges block and returns where it went.
//
// The nudges are the ask's, so they are indented with the rest of it.
func (s *TuneTestSuite) askWith(
	nudges string,
) string {
	at := filepath.Join(s.T().TempDir(), "ask.yaml")

	s.Require().NoError(os.WriteFile(at, []byte(`schema: ToneSpec
version: "4.0.0"
id: matt-freeman
ask:
  subject:
    kind: artist
    name: Matt Freeman
  instrument: bass
  genre: [punk]
`+nest(nudges)+`rig:
  instrument: bass
  chain:
    - {role: amp, gear: Ampeg SVT}
`), 0o600))

	return at
}

// nest moves an ask's own text under `ask:`. A blank line stays blank.
func nest(
	body string,
) string {
	if body == "" {
		return ""
	}

	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = "  " + line
		}
	}

	return strings.Join(lines, "\n") + "\n"
}

// TestKeepTuned covers every case keepTuned answers.
//
// One method and one table, so a case is a row rather than a file.
func (s *TuneTestSuite) TestKeepTuned() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// Which artifact --out produces.
			//
			// Both are on the reading, so writing either is one line, and the
			// choice is the point. A rig's settings are seven words shared
			// across every make of amplifier; the positions this loop just
			// solved for are device parameters at exact values, and only the
			// plan has anywhere to put them. Writing the rig would export the
			// chain and throw away the tuning, which is what the first
			// version of this did.
			name: "keep writes a plan rather than a rig",
			then: func() {
				s.pedal.EXPECT().Current(gomock.Any(), sdk.FormatRig).Return(sdk.Reading{
					Name: "matt-freeman",
					ID:   "matt-freeman",
					Plan: plan.Plan{Blocks: []plan.Block{{
						Model:   catalog.ModelID("HD2_AmpSVBeastBrt"),
						Pos:     0,
						Enabled: true,
						Params:  plan.Params{"Master": catalog.Float(0.62)},
					}}},
				}, nil)

				opts := s.opts()
				opts.Out = filepath.Join(s.T().TempDir(), "tuned.yaml")

				var buf bytes.Buffer

				s.Require().NoError(
					keepTuned(context.Background(), &buf, opts, "as-built.hlx"))

				f, err := os.Open(opts.Out)
				s.Require().NoError(err)

				defer func() { _ = f.Close() }()

				got, err := plan.Load(f)
				s.Require().NoError(err)

				s.Require().Len(got.Blocks, 1)
				at, ok := got.Blocks[0].Params["Master"].Float()
				s.Require().True(ok)
				s.Require().InDelta(0.62, at, 0.0001,
					"the knob the solve landed on has to survive being written")
			},
		},
		{
			// The measuring rig not leaking into the answer.
			//
			// The chain that was tuned had been sent to USB alone and turned
			// down 30dB so it would stop feeding itself down the measuring
			// lead. Keeping the preset as the device holds it writes both of
			// those into the plan, and the rig somebody then compiles is
			// silent at the quarter-inch socket and 30dB quiet everywhere
			// else.
			//
			// Neither is anything the solver decided, so neither survives.
			// The dials do.
			name: "keep puts the output back to what was compiled",
			then: func() {
				// What the device is playing: off the loop at USB alone, turned down.
				measuring := map[string]json.RawMessage{
					outputSlot: json.RawMessage(
						`{"@model":"HelixStomp_AppDSPFlowOutputMain",` +
							`"@output":10,"pan":0.5,"gain":-30}`),
				}

				s.pedal.EXPECT().Current(gomock.Any(), sdk.FormatRig).Return(sdk.Reading{
					Plan: plan.Plan{
						Blocks: []plan.Block{{
							Model: catalog.ModelID("HD2_AmpSVBeastBrt"), Pos: 0, Enabled: true,
							Params: plan.Params{"Master": catalog.Float(0.62)},
						}},
						Device: &rig.DeviceState{Routing: &measuring},
					},
				}, nil)

				// What the compiler produced is answered by the suite's own PresetFile,
				// which returns routed(): the entry a preset arrives with, on destination 1
				// at unity. That is what a kept plan should carry.

				opts := s.opts()
				opts.Out = filepath.Join(s.T().TempDir(), "tuned.yaml")

				var buf bytes.Buffer

				s.Require().NoError(
					keepTuned(context.Background(), &buf, opts, "as-built.hlx"))

				f, err := os.Open(opts.Out)
				s.Require().NoError(err)

				defer func() { _ = f.Close() }()

				got, err := plan.Load(f)
				s.Require().NoError(err)

				var fields map[string]any
				s.Require().NoError(
					json.Unmarshal((*got.Device.Routing)[outputSlot], &fields))

				s.Require().InDelta(1, fields["@output"], 0.001,
					"back on the destination the rig compiled to")
				s.Require().InDelta(0, fields["gain"], 0.001,
					"and without the measuring headroom")

				at, ok := got.Blocks[0].Params["Master"].Float()
				s.Require().True(ok)
				s.Require().InDelta(0.62, at, 0.0001, "the solve's own answer is kept")
			},
		},
		{
			// The empty --out.
			//
			// The message named a rig while the file was a plan, which is the
			// one place somebody decides what they are about to get.
			name: "keep says which artifact it would have written",
			then: func() {
				var buf bytes.Buffer

				s.Require().NoError(
					keepTuned(context.Background(), &buf, s.opts(), "as-built.hlx"))

				s.Require().Contains(buf.String(), "--out writes it as a plan")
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
