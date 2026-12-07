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

package compile

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/sdk/audio"
	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/measured"
	"github.com/retr0h/toneharness/pkg/sdk/plan"
	"github.com/retr0h/toneharness/pkg/sdk/rig"
)

// ResolveTestSuite covers the steps of resolve.go that the exported surface
// cannot reach one at a time.
type ResolveTestSuite struct {
	suite.Suite
}

// The aimed tests cover setting controls from a sweep toward a target.
//
// What task 268 was about. All 32 artist rigs named the amplifier a source
// puts somebody on and then carried the catalog's defaults on every control:
// `dee-dee-ramone` sat at Bass 0.41, Bias 0.74, ChVol 0.8 and Drive 0.6, which
// is the factory setting to the digit, while his three records sat on the
// document unread.

// aimedAmp is a bass amplifier with a float, an integer and a boolean control,
// which is the spread the swept drives hold: 163 floats, 20 integers and 16
// booleans.
func (s *ResolveTestSuite) aimedAmp() catalog.Block {
	return catalog.Block{
		ID: "HD2_AmpTestBass", Category: catalog.CategoryAmp,
		Subcategory: "Bass",
		Params: map[string]catalog.Param{
			"Drive":   {Type: catalog.ParamFloat, Min: 0, Max: 1},
			"MidFreq": {Type: catalog.ParamInt, Min: 0, Max: 4},
			"Bright":  {Type: catalog.ParamBool},
			// Modelled valve behaviour, which only an amplifier carries and
			// nothing may set on somebody's behalf. Swept like the rest, so
			// the only thing keeping it where the rig put it is the guard.
			"Sag": {Type: catalog.ParamFloat, Min: 0, Max: 1},
		},
	}
}

// aimedCurves is a sweep of that amplifier, plus a control it does not carry.
//
// Every curve runs the mid band from 10 to 40 against a noise floor of 0.1, so
// each one moves something and the nearest position is unambiguous. `Settled`
// is where every point sits, so the level window lets all of them through.
func (s *ResolveTestSuite) aimedCurves() measured.Curves {
	at := func(kind string, low, high float64) measured.Curve {
		return measured.Curve{
			Kind:    kind,
			Settled: -20,
			Noise:   map[audio.Figure]float64{audio.KeyMid: 0.1},
			Points: []measured.Point{
				{Value: low, Figures: measured.Figures{Mid: 10, Level: -20}},
				{Value: high, Figures: measured.Figures{Mid: 40, Level: -20}},
			},
		}
	}

	return measured.Curves{Instrument: "bass", Controls: map[string]measured.Curve{
		"Drive":   at("float", 0.25, 0.828986013986014),
		"MidFreq": at("int", 0, 3),
		"Bright":  at("bool", 0, 1),
		"Sag":     at("float", 0.25, 0.828986013986014),
		// A control the sweep read and this model does not carry, which is a
		// reading about a block this is not.
		"Elsewhere": at("float", 0, 1),
	}}
}

// playedOn is the same sweep taken on another instrument, or on one it cannot
// name. Task 290.
func (s *ResolveTestSuite) playedOn(
	instrument string,
) measured.Curves {
	out := s.aimedCurves()
	out.Instrument = instrument

	return out
}

// referencedBy is the same sweep with no instrument field and a reference
// recording whose filename says which one, which is the shape of the 8
// readings committed before the field existed.
func (s *ResolveTestSuite) referencedBy(
	reference string,
) measured.Curves {
	out := s.aimedCurves()
	out.Instrument = ""
	out.Reference = measured.Reference{File: reference}

	return out
}

// TestAimed covers which blocks are aimed and which are left alone.
func (s *ResolveTestSuite) TestAimed() {
	// 15 points of mid, which is exactly how far every curve reaches above
	// the middle of its own positions, so a control that is aimed lands on
	// its upper position and one that is not keeps the plan's value.
	//
	// A displacement rather than a position. Reading it as the latter is what
	// task 272 records: the size of the ask is what decides how far a dial
	// goes, and 40 against a reach of 15 is an ask no control here can answer.
	high := measured.Figures{Mid: 15}

	cab := catalog.Block{
		ID: "HD2_CabTest", Category: catalog.CategoryCab,
		Params: map[string]catalog.Param{
			"LowCut": {Type: catalog.ParamFloat, Min: 20, Max: 500},
		},
	}

	tests := []struct {
		name   string
		blocks []catalog.Block
		built  plan.Plan
		intent Intent
		// wants is what each control must read afterwards, by block index.
		wants []plan.Params
		// on is the instrument the chain is for, where a bass is not the
		// point of the row.
		on string
	}{
		{
			// The ordinary answer for 11 of the 43 players nobody has
			// measured: the rig keeps the controls its sources justify.
			name:   "a rig nobody has records for is left alone",
			blocks: []catalog.Block{s.aimedAmp()},
			built: plan.Plan{Blocks: []plan.Block{{
				Model:  "HD2_AmpTestBass",
				Params: plan.Params{"Drive": catalog.Float(0.6)},
			}}},
			intent: Intent{Curves: s.sweptAs(s.aimedCurves())},
			wants:  []plan.Params{{"Drive": catalog.Float(0.6)}},
		},
		{
			// A release, where only the fingerprints are packed into the
			// binary and no curves ship beside them.
			name:   "no sweeps offered leaves every control where it was",
			blocks: []catalog.Block{s.aimedAmp()},
			built: plan.Plan{Blocks: []plan.Block{{
				Model:  "HD2_AmpTestBass",
				Params: plan.Params{"Drive": catalog.Float(0.6)},
			}}},
			intent: Intent{Aim: &high},
			wants:  []plan.Params{{"Drive": catalog.Float(0.6)}},
		},
		{
			// 436 of this device's 614 blocks, which the campaign never
			// reached.
			name:   "a block the campaign never swept keeps its default",
			blocks: []catalog.Block{s.aimedAmp()},
			built: plan.Plan{Blocks: []plan.Block{{
				Model:  "HD2_AmpTestBass",
				Params: plan.Params{"Drive": catalog.Float(0.6)},
			}}},
			intent: Intent{
				Aim: &high,
				Curves: func(_, _ catalog.ModelID) (measured.Curves, bool) {
					return measured.Curves{}, false
				},
			},
			wants: []plan.Params{{"Drive": catalog.Float(0.6)}},
		},
		{
			// Task 255's exploit. Letting a sweep set a whole cabinet sent
			// LowCut to 79.9Hz, above the fundamental of a bass's open E.
			name:   "the cabinet is not aimed",
			blocks: []catalog.Block{cab},
			built: plan.Plan{Blocks: []plan.Block{{
				Model:  "HD2_CabTest",
				Params: plan.Params{"LowCut": catalog.Float(37)},
			}}},
			intent: Intent{Aim: &high, Curves: func(
				_, _ catalog.ModelID,
			) (measured.Curves, bool) {
				return measured.Curves{Instrument: "bass", Controls: map[string]measured.Curve{
					"LowCut": {
						Kind:    "float",
						Settled: -20,
						Noise:   map[audio.Figure]float64{audio.KeyMid: 0.1},
						Points: []measured.Point{
							{Value: 37, Figures: measured.Figures{
								Mid: 10, Level: -20,
							}},
							{Value: 79.9, Figures: measured.Figures{
								Mid: 40, Level: -20,
							}},
						},
					},
				}}, true
			}},
			wants: []plan.Params{{"LowCut": catalog.Float(37)}},
		},
		{
			// The whole point. Every control the model carries and the sweep
			// read moves to the position nearest those records, in its own
			// kind, and the one the model does not carry is not written.
			name:   "a swept block is set to what the records measure as",
			blocks: []catalog.Block{s.aimedAmp()},
			built: plan.Plan{Blocks: []plan.Block{{
				Model: "HD2_AmpTestBass",
				Params: plan.Params{
					"Drive":   catalog.Float(0.6),
					"MidFreq": catalog.Int(2),
					"Bright":  catalog.Bool(false),
				},
			}}},
			intent: Intent{Aim: &high, Curves: s.sweptAs(s.aimedCurves())},
			wants: []plan.Params{{
				// Rounded to a thousandth of the control's travel: the digits
				// past that are interpolation between two swept positions
				// rather than anything measured.
				"Drive":   catalog.Float(0.829),
				"MidFreq": catalog.Int(3),
				"Bright":  catalog.Bool(true),
			}},
		},
		{
			// Task 277. The valve's guts are not this to decide, and this is
			// the place that did not know: a rig came out at Hum 0.875 and
			// BiasX 0.0 where its owner had set Sag and Hum to zero on
			// purpose.
			//
			// Sag is swept exactly as Drive is and reads the same lean, so
			// without the guard it lands on 0.829 beside it. A band share
			// closed by rebiasing the output valves closes just as well as
			// one closed with the tone stack, and only one of those is what
			// anybody meant.
			name:   "the valve's guts are left where the rig put them",
			blocks: []catalog.Block{s.aimedAmp()},
			built: plan.Plan{Blocks: []plan.Block{{
				Model: "HD2_AmpTestBass",
				Params: plan.Params{
					"Drive": catalog.Float(0.6),
					"Sag":   catalog.Float(0),
				},
			}}},
			intent: Intent{Aim: &high, Curves: s.sweptAs(s.aimedCurves())},
			wants: []plan.Params{{
				"Sag": catalog.Float(0),
				// Beside it, so the row says the guard is about this control
				// rather than about a sweep nothing read.
				"Drive": catalog.Float(0.829),
			}},
		},
		{
			// A chain shorter than the blocks it was built from, which is not
			// a state a resolve reaches and is a panic if it ever does.
			name:   "more blocks than the plan holds stops at the plan",
			blocks: []catalog.Block{s.aimedAmp(), s.aimedAmp()},
			built: plan.Plan{Blocks: []plan.Block{{
				Model:  "HD2_AmpTestBass",
				Params: plan.Params{"Drive": catalog.Float(0.6)},
			}}},
			intent: Intent{Aim: &high, Curves: s.sweptAs(s.aimedCurves())},
			wants:  []plan.Params{{"Drive": catalog.Float(0.829)}},
		},
		{
			// Task 290. The sweep has carried the instrument since
			// 2026-09-29 and this loop never read it, so a Marshall
			// JCM-800's controls were available to be set from a reading of
			// a bass through the pedal.
			name:   "a sweep taken on another instrument sets nothing",
			blocks: []catalog.Block{s.aimedAmp()},
			built: plan.Plan{Blocks: []plan.Block{{
				Model:  "HD2_AmpTestBass",
				Params: plan.Params{"Drive": catalog.Float(0.6)},
			}}},
			intent: Intent{Aim: &high, Curves: s.sweptAs(s.playedOn("guitar"))},
			wants:  []plan.Params{{"Drive": catalog.Float(0.6)}},
			on:     "bass",
		},
		{
			// A reading from before the field existed whose reference cannot
			// say either. "Probably bass, everything here is" is the
			// reasoning the guard exists to stop.
			name:   "a sweep that names no instrument sets nothing",
			blocks: []catalog.Block{s.aimedAmp()},
			built: plan.Plan{Blocks: []plan.Block{{
				Model:  "HD2_AmpTestBass",
				Params: plan.Params{"Drive": catalog.Float(0.6)},
			}}},
			intent: Intent{Aim: &high, Curves: s.sweptAs(s.playedOn(""))},
			wants:  []plan.Params{{"Drive": catalog.Float(0.6)}},
			on:     "bass",
		},
		{
			// And the reference recording answers where the field does not,
			// which is what keeps the 8 readings that predate it: every one
			// of them names `bass-di.wav`.
			name:   "a sweep whose reference names the instrument is used",
			blocks: []catalog.Block{s.aimedAmp()},
			built: plan.Plan{Blocks: []plan.Block{{
				Model:  "HD2_AmpTestBass",
				Params: plan.Params{"Drive": catalog.Float(0.6)},
			}}},
			intent: Intent{Aim: &high, Curves: s.sweptAs(s.referencedBy(
				filepath.Join("resources", "dry", "bass-di.wav")))},
			wants: []plan.Params{{"Drive": catalog.Float(0.829)}},
			on:    "bass",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			on := tt.on
			if on == "" {
				on = "bass"
			}

			aimed(tt.intent, tt.blocks, tt.built, on)

			for i, want := range tt.wants {
				for name, at := range want {
					s.Require().Equal(at, tt.built.Blocks[i].Params[name],
						"block %d's %s", i, name)
				}
			}
		})
	}
}

// TestChoseMic covers picking a cabinet's microphone by what it moves.
//
// Task 242. `translate` does this for a genre whose cabinet it names, and a
// cabinet the compiler adds never reaches it: 22 of the 43 shipped rigs sat on
// whatever microphone the corpus median gave their model, which is one answer
// for everybody.
//
// One method and one table, so a case is a row rather than a file.
func (s *ResolveTestSuite) TestChoseMic() {
	// Twelve microphones, which is what the device gives a mic'd cabinet.
	// Three of them read apart on the mid band and the rest sit at the median,
	// so the lean decides between the three and nothing else.
	twelve := func() measured.Curves {
		at := make([]measured.Point, 0, 12)
		for i := range 12 {
			mid := 20.0

			switch i {
			case 2:
				mid = 10
			case 7:
				mid = 30
			}

			at = append(at, measured.Point{
				Value:   float64(i),
				Figures: measured.Figures{Mid: mid, Level: -20},
			})
		}

		return measured.Curves{
			Instrument: "bass",
			Block:      "HD2_CabMicIr_Test",
			Controls: map[string]measured.Curve{"Mic": {
				Kind:    "int",
				Settled: -20,
				Noise:   map[audio.Figure]float64{audio.KeyMid: 0.1},
				Points:  at,
			}},
		}
	}

	cab := func(controls ...string) catalog.Block {
		out := catalog.Block{
			ID: "HD2_CabMicIr_Test", Category: catalog.CategoryCab,
			Params: map[string]catalog.Param{},
		}

		for _, name := range controls {
			out.Params[name] = catalog.Param{Type: catalog.ParamInt, Min: 0, Max: 11}
		}

		return out
	}

	tests := []struct {
		name   string
		blk    catalog.Block
		curves measured.Curves
		aim    measured.Figures
		// want is the microphone, and nil means the median stands.
		want *int
	}{
		{
			// A target leaning up on the mid band reaches the microphone with
			// most of it, which is the whole of the choosing.
			name:   "a target leaning up reaches the brightest of the twelve",
			blk:    cab("Mic"),
			curves: twelve(),
			aim:    measured.Figures{Mid: 5},
			want:   s.mic(7),
		},
		{
			name:   "and leaning down reaches the darkest",
			blk:    cab("Mic"),
			curves: twelve(),
			aim:    measured.Figures{Mid: -5},
			want:   s.mic(2),
		},
		{
			// A target that leans nowhere on any weighed axis. Five of the
			// eleven genres earn no term at all, so their displacement is the
			// middle of their own range and may lean nowhere: the corpus
			// median then stands, which is what it was there for.
			name:   "a target leaning nowhere leaves the median alone",
			blk:    cab("Mic"),
			curves: twelve(),
			aim:    measured.Figures{},
		},
		{
			// Four of the 43 rigs hold a cabinet this device models once, with
			// no microphone to choose between.
			name:   "a cabinet with no microphone is left alone",
			blk:    cab("LowCut"),
			curves: twelve(),
			aim:    measured.Figures{Mid: 5},
		},
		{
			// A cabinet swept before the microphone was, which is most of
			// them: 14 of the device's 133 carry a swept Mic.
			name:   "a cabinet whose sweep has no microphone is left alone",
			blk:    cab("Mic"),
			curves: measured.Curves{Block: "HD2_CabMicIr_Test", Instrument: "bass"},
			aim:    measured.Figures{Mid: 5},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			// The median the corpus put there, which is what a choice
			// replaces and what stands where there is none.
			const median = 3

			params := plan.Params{"Mic": catalog.Int(median)}

			choseMic(tt.curves, tt.blk, params, tt.aim, "bass")

			got, held := params["Mic"].Int()
			s.Require().True(held, "the control stopped being an integer")

			if tt.want == nil {
				s.Require().Equal(int64(median), got,
					"it replaced the median with nothing better")

				return
			}

			s.Require().Equal(int64(*tt.want), got)
		})
	}
}

// mic is a microphone number a table row may compare against nil.
func (s *ResolveTestSuite) mic(
	at int,
) *int {
	return &at
}

// TestSet covers writing one swept position in its control's own kind.
//
// Separately from aimed, because the kinds are what a document refuses: the
// Kinky Boost's `Bright` is a boolean and a preset carrying 1.0 on it will not
// load, which is how 4 of the 11 genre rigs stopped compiling.
func (s *ResolveTestSuite) TestSet() {
	blk := s.aimedAmp()

	tests := []struct {
		name    string
		control string
		at      measured.Setting
		// want is what the control must read, and nil means not written.
		want *catalog.ParamValue
	}{
		{
			name:    "a float is written as a float, rounded",
			control: "Drive",
			at:      measured.Setting{Value: 0.828986013986014, Kind: "float"},
			want:    s.value(catalog.Float(0.829)),
		},
		{
			name:    "an integer is written as an integer",
			control: "MidFreq",
			at:      measured.Setting{Value: 3, Kind: "int"},
			want:    s.value(catalog.Int(3)),
		},
		{
			name:    "a boolean is written as a boolean",
			control: "Bright",
			at:      measured.Setting{Value: 1, Kind: "bool"},
			want:    s.value(catalog.Bool(true)),
		},
		{
			name:    "a boolean at zero is false rather than absent",
			control: "Bright",
			at:      measured.Setting{Value: 0, Kind: "bool"},
			want:    s.value(catalog.Bool(false)),
		},
		{
			// A kind no sweep records, which would otherwise be dropped
			// silently. A number is the thing a control almost always is.
			name:    "a kind nothing recorded is written as a number",
			control: "Drive",
			at:      measured.Setting{Value: 0.5},
			want:    s.value(catalog.Float(0.5)),
		},
		{
			name:    "a control the model does not carry is not written",
			control: "Elsewhere",
			at:      measured.Setting{Value: 1, Kind: "float"},
			want:    nil,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			params := plan.Params{}

			set(params, blk, tt.control, tt.at)

			if tt.want == nil {
				s.Require().NotContains(params, tt.control)

				return
			}

			s.Require().Equal(*tt.want, params[tt.control])
		})
	}
}

// sweptAs answers with the same curves for every model asked about.
func (s *ResolveTestSuite) sweptAs(
	curves measured.Curves,
) func(_, _ catalog.ModelID) (measured.Curves, bool) {
	return func(_, _ catalog.ModelID) (measured.Curves, bool) {
		return curves, true
	}
}

// value is a control reading as something a table may compare against nil.
func (s *ResolveTestSuite) value(
	at catalog.ParamValue,
) *catalog.ParamValue {
	return &at
}

// The micing tests cover the two values a cabinet keeps in fields of its own.
//
// The contract puts `mic` and `distance` beside `controls` rather than in it,
// on the reasoning that the device stores them as attributes and the catalog
// carries no range. That is true of the legacy cabinets and false of the mic'd
// impulse responses every rig here builds with, so a stated microphone went
// into an attribute nothing reads while the corpus decided the parameter: a
// document asking for microphone 4 built one on microphone 11.
//
// Both shapes are fixtures here, because the fix has to leave the legacy
// cabinet alone.

// cabs is a mic'd impulse response carrying both as parameters, and the legacy
// cabinet of the same speaker carrying only one.
func (s *ResolveTestSuite) cabs() []catalog.Block {
	return []catalog.Block{
		{
			ID: "MicIr", Category: catalog.CategoryCab,
			Params: map[string]catalog.Param{
				micControl: {
					Key: micControl, Type: catalog.ParamInt,
					Min: 0, Max: 11, Default: catalog.Int(3),
				},
				distanceControl: {
					Key: distanceControl, Type: catalog.ParamFloat,
					Min: 1, Max: 12, Default: catalog.Float(5),
				},
			},
		},
		{
			// No microphone of its own, which is the legacy shape.
			ID: "Legacy", Category: catalog.CategoryCab,
			Params: map[string]catalog.Param{
				distanceControl: {
					Key: distanceControl, Type: catalog.ParamFloat,
					Min: 1, Max: 12, Default: catalog.Float(1),
				},
			},
		},
	}
}

// asked is one chain entry stating a microphone, a distance, or neither.
func (s *ResolveTestSuite) asked(
	mic *int,
	distance *float64,
) []*wanted {
	return []*wanted{
		{entry: &rig.ChainEntry{Mic: mic, Distance: distance}},
		{entry: &rig.ChainEntry{Mic: mic, Distance: distance}},
	}
}

// micedBuilt is two blocks at whatever the catalog says, which is what the corpus
// and the defaults would have left.
func (s *ResolveTestSuite) micedBuilt() []plan.Block {
	return []plan.Block{
		{Model: "MicIr", Params: plan.Params{
			micControl:      catalog.Int(11),
			distanceControl: catalog.Float(1),
		}},
		{Model: "Legacy", Params: plan.Params{
			distanceControl: catalog.Float(1),
		}},
	}
}

// TestStatedMicing covers what a document's own microphone and distance do.
//
// One method and one table, so a case is a row rather than a file.
func (s *ResolveTestSuite) TestStatedMicing() {
	at := func(i int) *int { return &i }
	to := func(f float64) *float64 { return &f }

	for _, tt := range []struct {
		name string
		mic  *int
		dist *float64
		// micIr and legacy are what each block should hold afterwards, by
		// control name.
		micIr  map[string]catalog.ParamValue
		legacy map[string]catalog.ParamValue
		says   string
	}{
		{
			// The bug. Stated 4, built 11, and every `settings:` field beside
			// it survived, so nothing looked wrong.
			name: "a stated microphone beats what the corpus left",
			mic:  at(4),
			micIr: map[string]catalog.ParamValue{
				micControl: catalog.Int(4),
			},
		},
		{
			name: "and a stated distance",
			dist: to(2.5),
			micIr: map[string]catalog.ParamValue{
				distanceControl: catalog.Float(2.5),
			},
			legacy: map[string]catalog.ParamValue{
				distanceControl: catalog.Float(2.5),
			},
		},
		{
			name: "both at once",
			mic:  at(0),
			dist: to(12),
			micIr: map[string]catalog.ParamValue{
				micControl:      catalog.Int(0),
				distanceControl: catalog.Float(12),
			},
		},
		{
			// A cabinet with no microphone of its own is not an error. The
			// attribute still carries it for whatever reads that, which is
			// what happened before this existed.
			name: "a cabinet with no microphone keeps its distance and says nothing",
			mic:  at(4),
			dist: to(3),
			legacy: map[string]catalog.ParamValue{
				distanceControl: catalog.Float(3),
			},
		},
		{
			// A float past the end of its control is refused here and named,
			// because a device handed one refuses the whole preset and
			// finding that out from the pedal is worse than from a message.
			name: "a distance the control cannot take is refused",
			dist: to(99),
			says: distanceControl,
		},
		{
			// An integer is not, and that is `within`'s doing rather than
			// this file's: it reads a value as a float and an int answers no,
			// so it returns without comparing. The build still refuses the
			// preset — `plan.Validate` says `parameter "Mic": 20 out of range
			// [0, 11]` — so nothing reaches a device, and the message names
			// the control either way. Recorded rather than changed, because
			// `statedControls` leans on the same gap and widening `within`
			// belongs with that rather than here.
			name: "an integer past its range is left to the budget check",
			mic:  at(20),
			micIr: map[string]catalog.ParamValue{
				micControl: catalog.Int(20),
			},
		},
		{
			// Which is every rig the marketplace ships: none of them states
			// either, so nothing here moves for them.
			name: "a document stating neither changes nothing",
			micIr: map[string]catalog.ParamValue{
				micControl:      catalog.Int(11),
				distanceControl: catalog.Float(1),
			},
		},
	} {
		s.Run(tt.name, func() {
			built := s.micedBuilt()

			err := statedMicing(built, s.cabs(), s.asked(tt.mic, tt.dist))

			if tt.says != "" {
				s.Require().ErrorContains(err, tt.says)

				return
			}

			s.Require().NoError(err)

			for name, want := range tt.micIr {
				s.Require().Equal(want, built[0].Params[name], "MicIr's %s", name)
			}

			for name, want := range tt.legacy {
				s.Require().Equal(want, built[1].Params[name], "Legacy's %s", name)
			}
		})
	}
}

// TestStatedMicingSkipsWhatItCannotRead covers the rows that are not a chain
// entry at all.
func (s *ResolveTestSuite) TestStatedMicingSkipsWhatItCannotRead() {
	built := s.micedBuilt()
	at := 4

	// A nil row, a row with no entry, and more rows than there are blocks:
	// none is a state a resolve reaches, and each is a panic if it ever does.
	s.Require().NoError(statedMicing(built, s.cabs(), []*wanted{
		nil,
		{},
		{entry: &rig.ChainEntry{Mic: &at}},
	}))

	s.Require().Equal(catalog.Int(11), built[0].Params[micControl],
		"a nil row writes nothing")
}

// The outlived tests cover marking the words something wrote over.
//
// The report exists so somebody hand-editing a document can see what their edit
// did, and it printed the step before the edit. A rig stating `Drive` outright
// beats a word, by design and in that order, and a build said "grit-on-attack —
// Drive 0.60 to 0.72" while writing 0.88 into the file.

// outlivedBuilt is a two-block chain whose controls can be set per case.
func (s *ResolveTestSuite) outlivedBuilt(
	drive float64,
	treble float64,
) plan.Plan {
	return plan.Plan{Blocks: []plan.Block{
		{Model: "AmpOne", Params: plan.Params{"Drive": catalog.Float(drive)}},
		{Model: "AmpTwo", Params: plan.Params{"Drive": catalog.Float(treble)}},
	}}
}

// TestOutlived covers which words are marked and which are left alone.
func (s *ResolveTestSuite) TestOutlived() {
	for _, tt := range []struct {
		name  string
		in    []Moved
		built plan.Plan

		overridden bool
		held       float64
	}{
		{
			// The case this was written for: the word moved it and the
			// document moved it back.
			name:       "a word something wrote over",
			in:         []Moved{{Term: "grit-on-attack", At: 0, Param: "Drive", From: 0.6, To: 0.72}},
			built:      s.outlivedBuilt(0.88, 0.5),
			overridden: true,
			held:       0.88,
		},
		{
			// Still where the word left it, so there is nothing to say and
			// the ordinary line stands.
			name:  "a word nothing wrote over",
			in:    []Moved{{Term: "grit-on-attack", At: 0, Param: "Drive", From: 0.6, To: 0.72}},
			built: s.outlivedBuilt(0.72, 0.5),
		},
		{
			// By block, not by name. Two blocks carrying a control of the
			// same name is ordinary, and reading the wrong one would mark a
			// word overridden because a different block moved.
			name:  "a control of the same name on another block",
			in:    []Moved{{Term: "grit-on-attack", At: 1, Param: "Drive", From: 0.5, To: 0.5}},
			built: s.outlivedBuilt(0.88, 0.5),
		},
		{
			// A word that moved nothing has nothing to be written over.
			name:  "a word that moved nothing",
			in:    []Moved{{Term: "short-decay"}},
			built: s.outlivedBuilt(0.88, 0.5),
		},
		{
			// A block index past the chain, which the fit can produce by
			// dropping what a device has no room for. Passed over rather
			// than read, because reading it would panic.
			name:  "a block the chain no longer has",
			in:    []Moved{{Term: "grit-on-attack", At: 9, Param: "Drive", To: 0.72}},
			built: s.outlivedBuilt(0.88, 0.5),
		},
		{
			// A control that is no longer a number, which a switch is. Not a
			// value to compare, so nothing is claimed about it.
			name: "a control holding something that is not a number",
			in:   []Moved{{Term: "grit-on-attack", At: 0, Param: "Bright", To: 0.72}},
			built: plan.Plan{Blocks: []plan.Block{{
				Model:  "AmpOne",
				Params: plan.Params{"Bright": catalog.Bool(true)},
			}}},
		},
	} {
		s.Run(tt.name, func() {
			got := append([]Moved(nil), tt.in...)

			outlived(got, tt.built)

			s.Require().Equal(tt.overridden, got[0].Overridden)
			s.Require().Equal(tt.overridden, got[0].Beaten())

			if !tt.overridden {
				s.Require().Zero(got[0].Held)

				return
			}

			s.Require().InDelta(tt.held, got[0].Held, 1e-9)
		})
	}
}

// TestAfterTheAmp covers the implied cabinet, which is the one an amplifier
// names when a rig names none.
func (s *ResolveTestSuite) TestAfterTheAmp() {
	for _, tt := range []struct {
		name  string
		chain []catalog.Category
		// wants is how many entries the parallel slice holds. Shorter than
		// the chain is what a caller that has added blocks of its own leaves,
		// and the gap is then appended rather than indexed.
		wants int
		want  []catalog.Category
	}{
		{
			name:  "ahead of everything the rig wrote after its amplifier",
			chain: []catalog.Category{catalog.CategoryAmp, catalog.CategoryEQ},
			wants: 2,
			want: []catalog.Category{
				catalog.CategoryAmp, catalog.CategoryCab, catalog.CategoryEQ,
			},
		},
		{
			name:  "a settings slice shorter than the chain",
			chain: []catalog.Category{catalog.CategoryDrive, catalog.CategoryAmp},
			wants: 0,
			want: []catalog.Category{
				catalog.CategoryDrive, catalog.CategoryAmp, catalog.CategoryCab,
			},
		},
	} {
		s.Run(tt.name, func() {
			got, kept := afterTheAmp(
				chainOf(tt.chain...),
				make([]*wanted, tt.wants),
				catalog.Block{Category: catalog.CategoryCab})

			s.Require().Equal(tt.want, kinds(got))
			s.Require().Len(kept, tt.wants+1)
		})
	}
}

func TestResolveTestSuite(
	t *testing.T,
) {
	t.Parallel()
	suite.Run(t, new(ResolveTestSuite))
}
