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
package measured_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/sdk/audio"
	"github.com/retr0h/toneharness/pkg/sdk/measured"
)

// CurvesPublicTestSuite covers what every control of one block does.
type CurvesPublicTestSuite struct {
	suite.Suite
}

// at is one measured position of a control.
func at(
	value, centroid float64,
) measured.Point {
	return measured.Point{
		Value:   value,
		Figures: measured.Figures{Centroid: centroid},
	}
}

// TestFitted covers Fitted, which is the slope of one figure across a
// control's measured positions.
//
// One method and one table, so a case is a row rather than a file.
func (s *CurvesPublicTestSuite) TestFitted() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The ordinary case.
			name: "fitted reads a straight line",
			then: func() {
				got := measured.Fitted([]measured.Point{
					at(0, 100), at(0.5, 600), at(1, 1100),
				}, "centroid")

				s.Require().InDelta(1000, got.PerTurn, 0.001,
					"a thousand hertz across a full turn")
				s.Require().InDelta(1, got.Straight, 0.001,
					"a line accounts for all of a line")
			},
		},
		{
			// What keeps a slope honest.
			//
			// This amplifier's Master leaps from 130Hz to 10,795Hz over one
			// step and then falls steadily to 3,769Hz. No single slope is
			// true anywhere along it, and the average of a rise and a fall
			// describes neither.
			name: "fitted says when a curve is not a line",
			then: func() {
				got := measured.Fitted([]measured.Point{
					at(0.125, 130), at(0.25, 10795), at(0.5, 8220),
					at(0.75, 5055), at(1, 3769),
				}, "centroid")

				s.Require().Less(got.Straight, 0.3,
					"a line explains almost none of a rise followed by a fall")
			},
		},
		{
			// A curve with one point.
			name: "fitted refuses to guess from too little",
			then: func() {
				for _, tt := range []struct {
					name   string
					points []measured.Point
				}{
					{name: "one position", points: []measured.Point{at(0.5, 100)}},
					{name: "none at all"},
					{
						// Every reading at the same setting is not a sweep. A slope
						// through them is a division by zero wearing a number.
						name:   "the same position twice",
						points: []measured.Point{at(0.5, 100), at(0.5, 200)},
					},
				} {
					s.Run(tt.name, func() {
						got := measured.Fitted(tt.points, "centroid")

						s.Require().Zero(got.PerTurn)
						s.Require().InDelta(1, got.Straight, 0.001)
					})
				}
			},
		},
		{
			// Transient and decay.
			//
			// A transient needs a note starting and a decay needs one ending,
			// so a reading can hold neither. Counting an absence as zero
			// would put a step in the curve that nothing measured.
			name: "fitted ignores a figure that is absent",
			then: func() {
				known := 0.5
				points := []measured.Point{
					{Value: 0, Figures: measured.Figures{Transient: &known}},
					{Value: 0.5, Figures: measured.Figures{}},
					{Value: 1, Figures: measured.Figures{Transient: &known}},
				}

				got := measured.Fitted(points, "transient")

				s.Require().Zero(got.PerTurn, "two equal readings have no slope between them")
			},
		},
		{
			// A flat curve.
			name: "fitted on a figure that does not move",
			then: func() {
				got := measured.Fitted([]measured.Point{
					at(0, 100), at(0.5, 100), at(1, 100),
				}, "centroid")

				s.Require().Zero(got.PerTurn)
				s.Require().InDelta(1, got.Straight, 0.001,
					"a figure with no shape to miss is not a line the fit got wrong")
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestApart covers Apart, which is how far a figure's readings sit from each
// other.
//
// One method and one table, so a case is a row rather than a file.
func (s *CurvesPublicTestSuite) TestApart() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// A categorical control.
			name: "apart is what a list has instead of a slope",
			then: func() {
				got, ok := measured.Apart([]measured.Point{
					at(0, 146.9), at(1, 133.7), at(6, 125.9), at(11, 134.7),
				}, "centroid")

				s.Require().True(ok)
				s.Require().InDelta(21, got, 0.001, "146.9 down to 125.9")
			},
		},
		{
			// A figure absent everywhere.
			name: "apart says when nothing answered",
			then: func() {
				_, ok := measured.Apart([]measured.Point{at(0, 100)}, "decay")

				s.Require().False(ok,
					"no reading carried a decay, which is not a spread of zero")
			},
		},
		{
			// An unknown name.
			name: "a figure nobody named is not invented",
			then: func() {
				_, ok := measured.Apart([]measured.Point{at(0, 1), at(1, 2)}, "loudness")

				s.Require().False(ok)
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestWander covers Wander, which is how far a figure's readings sit from
// each other once the one furthest from the middle is thrown away.
//
// One method and one table, so a case is a row rather than a file.
func (s *CurvesPublicTestSuite) TestWander() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The noise floor.
			//
			// The real numbers: six takes of one untouched chain read the low
			// band at 19.35 once and then 31.56 to 31.73 five times over.
			// Apart called that a wander of twelve points of a band when five
			// of the six agreed to three decimal places.
			name: "wander ignores the one reading that disagrees",
			then: func() {
				takes := []measured.Point{
					at(0, 19.3455), at(1, 31.6200), at(2, 31.6314),
					at(3, 31.7295), at(4, 31.5585), at(5, 31.7011),
				}

				apart, ok := measured.Apart(takes, "centroid")
				s.Require().True(ok)
				s.Require().InDelta(12.384, apart, 0.001, "the outlier sets both ends")

				got, ok := measured.Wander(takes, "centroid")
				s.Require().True(ok)
				s.Require().InDelta(0.171, got, 0.001, "31.5585 to 31.7295, without the first")
			},
		},
		{
			// The outlier not being first.
			//
			// The settling take always is, and it is discarded before these
			// are taken. What is left is a reading that came back odd for
			// some other reason, and where it sits in the set is not knowable
			// in advance.
			name: "wander throws away one reading whichever it is",
			then: func() {
				tests := []struct {
					name string
					of   []measured.Point
				}{
					{"first", []measured.Point{at(0, 99), at(1, 10), at(2, 11), at(3, 12)}},
					{"in the middle", []measured.Point{at(0, 10), at(1, 99), at(2, 11), at(3, 12)}},
					{"last", []measured.Point{at(0, 10), at(1, 11), at(2, 12), at(3, 99)}},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						got, ok := measured.Wander(tt.of, "centroid")

						s.Require().True(ok)
						s.Require().InDelta(2, got, 0.001, "10 to 12, whichever one was 99")
					})
				}
			},
		},
		{
			// What the loop actually asks for.
			//
			// Three takes is the default, so this is the ordinary case rather
			// than an edge of it: one reading is thrown away and the two that
			// agree are the floor.
			name: "wander on three readings",
			then: func() {
				got, ok := measured.Wander([]measured.Point{
					at(0, 31.60), at(1, 31.70), at(2, 19.35),
				}, "centroid")

				s.Require().True(ok)
				s.Require().InDelta(0.1, got, 0.001, "31.60 to 31.70, without the odd one")
			},
		},
		{
			// Too few readings to throw one away.
			//
			// With two there is no middle for one of them to be furthest
			// from, and discarding either would leave a spread of nothing and
			// call it certainty.
			name: "wander keeps both of two",
			then: func() {
				got, ok := measured.Wander([]measured.Point{at(0, 10), at(1, 14)}, "centroid")

				s.Require().True(ok)
				s.Require().InDelta(4, got, 0.001)
			},
		},
		{
			// A figure absent everywhere.
			name: "wander says when nothing answered",
			then: func() {
				_, ok := measured.Wander([]measured.Point{at(0, 100)}, "decay")

				s.Require().False(ok,
					"no reading carried a decay, which is not a spread of zero")
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestEveryNamedFigureCanBeRead holds the list to the type.
//
// A figure named here and unreadable there is a column of zeroes in every
// curve, which reads as a control that moves nothing.
func (s *CurvesPublicTestSuite) TestEveryNamedFigureCanBeRead() {
	known := 1.0
	full := measured.Point{Value: 1, Figures: measured.Figures{
		Centroid: 1, Level: 1, Low: 1, Mid: 1, High: 1,
		Dynamics: &known, Harmonics: &known, Lean: &known,
		Transient: &known, Decay: &known,
	}}

	for _, name := range measured.Named() {
		s.Run(string(name), func() {
			got, ok := measured.Apart([]measured.Point{full, full}, name)

			s.Require().True(ok, "%s cannot be read off a point", name)
			s.Require().Zero(got)
		})
	}

	s.Require().Len(measured.Named(), 10)
}

// TestLoadCurves covers LoadCurves, which reads what every control of one
// block does.
//
// One method and one table, so a case is a row rather than a file.
func (s *CurvesPublicTestSuite) TestLoadCurves() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// The older sweeps.
			//
			// Dynamics, harmonics and lean were added after the first curves
			// were measured, so a file taken before that carries five figures
			// where the type names ten. Decoded into plain numbers they came
			// back as zero and could not be told from a control that
			// genuinely does not move one: a whole column of zeroes fits a
			// perfectly straight line, and Fitted would report the slope with
			// a straightness of one.
			name: "a figure no reading carried is absent rather than zero",
			then: func() {
				older, err := measured.LoadCurves(strings.NewReader(`{
      "controls": {"Bass": {"index": 1, "control": "Bass", "points": [
        {"value": 0, "centroid": 100, "level": -20, "low": 90, "mid": 8, "high": 2},
        {"value": 1, "centroid": 200, "level": -18, "low": 80, "mid": 15, "high": 5}
      ]}}
    }`))
				s.Require().NoError(err)

				points := older.Controls["Bass"].Points

				for _, name := range []audio.Figure{
					audio.KeyDynamics, audio.KeyHarmonics, audio.KeyLean,
				} {
					s.Run(string(name), func() {
						_, ok := measured.Apart(points, name)

						s.Require().False(ok,
							"%s was never measured here, which is not a move of zero", name)
					})
				}

				// The five that were measured still read, so the guard is about what is
				// missing rather than about the file being old.
				for _, name := range []audio.Figure{
					audio.KeyCentroid, audio.KeyLevel, audio.KeyLow,
					audio.KeyMid, audio.KeyHigh,
				} {
					s.Run(string(name), func() {
						_, ok := measured.Apart(points, name)

						s.Require().True(ok)
					})
				}
			},
		},
		{
			// The round trip.
			name: "load curves reads what was written",
			then: func() {
				got, err := measured.LoadCurves(strings.NewReader(`{
				  "device":"HX Stomp","gear":"2x15 Brute","block":"HD2_CabMicIr_2x15Brute",
				  "slot":1,"isolated":true,
				  "controls":{"Mic":{"index":0,"kind":"int","control":"Mic",
				    "points":[{"value":0,"centroid":146.9}]}}
				}`))

				s.Require().NoError(err)
				s.Require().True(got.Isolated)
				s.Require().Equal("int", got.Controls["Mic"].Kind)
			},
		},
		{
			// The two ways reading fails.
			name: "load curves refuses what is not curves",
			then: func() {
				for _, tt := range []struct{ name, give, want string }{
					{name: "not JSON", give: "{", want: "decoding the curves"},
					{
						// A document that parses and names nothing is worse than one
						// that fails: every lookup against it answers "that control was
						// not measured" rather than "there are no curves here".
						name: "no controls",
						give: `{"device":"HX Stomp"}`,
						want: "name no controls",
					},
				} {
					s.Run(tt.name, func() {
						_, err := measured.LoadCurves(strings.NewReader(tt.give))

						s.Require().ErrorContains(err, tt.want)
					})
				}
			},
		},
		{
			// The reader itself failing.
			name: "load curves reports a read failure",
			then: func() {
				_, err := measured.LoadCurves(broken{})

				s.Require().ErrorContains(err, "reading the curves")
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestCarries covers Carries, which is how far a slope read off a control may
// be taken.
//
// Task 253: the controls a least-squares solve models best are the ones that
// reach a figure by removing signal, and the ones that matter musically are
// the ones it models worst. A drive's MinFreq reads 0.99 straight over
// 2,399Hz; an equaliser's Mode reads 0.00 over 1,463Hz.
//
// One method and one table, so a case is a row rather than a file.
func (s *CurvesPublicTestSuite) TestCarries() {
	fits := func(straight ...float64) map[audio.Figure]measured.Fit {
		keys := []audio.Figure{
			audio.KeyCentroid, audio.KeyLow, audio.KeyMid, audio.KeyHigh,
		}

		out := map[audio.Figure]measured.Fit{}
		for i, v := range straight {
			out[keys[i]] = measured.Fit{PerTurn: 1, Straight: v}
		}

		return out
	}

	tests := []struct {
		name  string
		curve measured.Curve
		// figures is the axes being solved. Empty reads every fit.
		figures []audio.Figure
		// want is the fraction, and fitted whether there was one to give.
		want   float64
		fitted bool
	}{
		{
			// A filter, which is what a solve models well and what nobody
			// reaches for to voice a chain.
			name:   "a control that is a line carries almost its whole range",
			curve:  measured.Curve{Fits: fits(0.99)},
			want:   0.99,
			fitted: true,
		},
		{
			// A voicing control. A slope read here is true where it was read
			// and nowhere else, which is the whole of this task.
			name:   "a control that is not a line carries nothing",
			curve:  measured.Curve{Fits: fits(0)},
			want:   0,
			fitted: true,
		},
		{
			// The worst figure, which is the choice Reach makes for the same
			// reason: a solve puts every axis in one matrix, so a control that
			// is a line for the centroid and a hairpin for the mid band is not
			// a control whose slope carries.
			name:   "the worst figure decides",
			curve:  measured.Curve{Fits: fits(0.98, 0.95, 0.02, 0.9)},
			want:   0.02,
			fitted: true,
		},
		{
			// Straight is 1 minus a ratio of sums of squares, so it goes
			// negative where the line misses by more than the readings' own
			// spread. A negative fraction of a range is not a shorter
			// distance, it is no distance.
			name:   "a line that misses by more than the spread carries nothing",
			curve:  measured.Curve{Fits: fits(-3.4)},
			want:   0,
			fitted: true,
		},
		{
			// Clamped the other way too, because nothing may be moved further
			// than its own range on the strength of a rounding.
			name:   "straightness above one is still one range",
			curve:  measured.Curve{Fits: fits(1.2)},
			want:   1,
			fitted: true,
		},
		{
			// No figures named, which is a caller asking about the control
			// rather than about a target. Every fit counts, and the decay a
			// drive's Bass moved by less than its own noise is one of them.
			name:   "no figures named reads every fit",
			curve:  measured.Curve{Fits: fits(0.98, 0.95, 0.02, 0.9)},
			want:   0.02,
			fitted: true,
		},
		{
			// A figure this control has no fit for, which answers the same
			// way a list does: there is nothing to carry a slope over.
			name:    "a figure with no fit carries nothing",
			curve:   measured.Curve{Fits: fits(0.98)},
			figures: []audio.Figure{audio.KeyDecay},
			fitted:  false,
		},
		{
			// Every list. A list has no order, so a line through it is
			// meaningless by construction and there is no distance to carry a
			// slope over: a cabinet's twelve microphones are compared rather
			// than solved.
			name:   "a list has no fit and no carry",
			curve:  measured.Curve{Spread: map[audio.Figure]float64{audio.KeyCentroid: 11}},
			fitted: false,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, fitted := tt.curve.Carries(tt.figures...)

			s.Require().Equal(tt.fitted, fitted)
			s.Require().InDelta(tt.want, got, 1e-9)
		})
	}
}

func TestCurvesPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(CurvesPublicTestSuite))
}

// curve builds one swept control out of the readings given.
//
// Settled at -20dB and every point at -20 unless a case says otherwise, so a
// case has to opt in to the level window mattering.
func (s *CurvesPublicTestSuite) curve(
	name string,
	noise float64,
	at ...measured.Point,
) measured.Curves {
	for i := range at {
		if at[i].Level == 0 {
			at[i].Level = -20
		}
	}

	return measured.Curves{
		Controls: map[string]measured.Curve{
			name: {
				Control:     name,
				Settled:     -20,
				SilentBelow: -50,
				Noise:       map[audio.Figure]float64{audio.KeyMid: noise},
				Points:      at,
			},
		},
	}
}

// at is a control's swept positions reading these mids, at working level and
// evenly spaced across the control's range.
func (s *CurvesPublicTestSuite) at(
	mids ...float64,
) []measured.Point {
	out := make([]measured.Point, 0, len(mids))

	for i, mid := range mids {
		out = append(out, measured.Point{
			Value:   float64(i) / float64(len(mids)-1),
			Figures: measured.Figures{Mid: mid, Level: -20},
		})
	}

	return out
}

// harmonics is a figure with a reading of harmonics on it.
func (s *CurvesPublicTestSuite) harmonics(
	harmonics float64,
) measured.Figures {
	held := harmonics

	return measured.Figures{Harmonics: &held}
}

// TestToward reads the value of each control that leans the way a target asks.
//
// **A lean rather than a position, which is task 254's correction.** Scoring a
// swept position's own figures against the target directly is only sound while
// both sides came out of the same run, and they do not: the target is built
// over the fingerprint run's baseline and the points come from this block's own
// sweep, two runs that differ by a median 20.6Hz of centroid and 5.5dB of level
// for the same block. So each control is answered by its distance from its own
// median instead.
func (s *CurvesPublicTestSuite) TestToward() {
	tests := []struct {
		name   string
		curves measured.Curves
		want   measured.Figures
		by     measured.Weights
		// set is the controls that must come back, at these values.
		set map[string]float64
	}{
		{
			// A target asking for as much mid as the control has reaches the
			// end of it. The size is read and not only the sign, so this is
			// the ask meeting the reach rather than every ask doing so.
			name: "a target leaning up reaches the top of the control",
			curves: s.curve("Tone", 0.1,
				measured.Point{Value: 0, Figures: measured.Figures{Mid: 1}},
				measured.Point{Value: 0.5, Figures: measured.Figures{Mid: 10}},
				measured.Point{Value: 1, Figures: measured.Figures{Mid: 20}},
			),
			want: measured.Figures{Mid: 9},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{"Tone": 1},
		},
		{
			// And the other way, which is what makes this a reading of the
			// target rather than of the control's range.
			name: "a target leaning down reaches the bottom",
			curves: s.curve("Tone", 0.1,
				measured.Point{Value: 0, Figures: measured.Figures{Mid: 1}},
				measured.Point{Value: 0.5, Figures: measured.Figures{Mid: 10}},
				measured.Point{Value: 1, Figures: measured.Figures{Mid: 20}},
			),
			want: measured.Figures{Mid: -9},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{"Tone": 0},
		},
		{
			// The bug the level window guards. Matching figures cannot tell a
			// quieter block from a differently voiced one, and the first run
			// of this pinned an equaliser's Level at -60dB against a block
			// that settles at -21dB, which would have silenced the chain the
			// moment somebody stepped on it.
			//
			// With one position left inside the window there is no lean to
			// read, so the control is left where the corpus put it rather
			// than set from the one reading that survived.
			name: "a position far below where the block settles is not offered",
			curves: s.curve("Level", 0.1,
				measured.Point{
					Value:   -60,
					Figures: measured.Figures{Mid: 9, Level: -45},
				},
				measured.Point{
					Value:   0,
					Figures: measured.Figures{Mid: 20, Level: -20},
				},
			),
			want: measured.Figures{Mid: 9},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{},
		},
		{
			// A control whose whole range moved the figure less than that
			// figure wandered between repeat takes moved nothing anybody can
			// demonstrate, so setting it spends a control on noise.
			name: "a control that moves less than its own noise is left alone",
			curves: s.curve("Hum", 5,
				measured.Point{Value: 0, Figures: measured.Figures{Mid: 10}},
				measured.Point{Value: 1, Figures: measured.Figures{Mid: 12}},
			),
			want: measured.Figures{Mid: 20},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{},
		},
		{
			name: "a figure carrying no weight decides nothing",
			curves: s.curve("Tone", 0.1,
				measured.Point{Value: 0, Figures: measured.Figures{Mid: 10}},
				measured.Point{Value: 1, Figures: measured.Figures{Mid: 20}},
			),
			want: measured.Figures{Mid: 20},
			by:   measured.Weights{High: 1},
			set:  map[string]float64{},
		},
		{
			// A target that leans nowhere on the axis being weighed. Nothing
			// says which end of the control would be more like it.
			name: "a target asking for no displacement decides nothing",
			curves: s.curve("Tone", 0.1,
				measured.Point{Value: 0, Figures: measured.Figures{Mid: 10}},
				measured.Point{Value: 1, Figures: measured.Figures{Mid: 20}},
			),
			want: measured.Figures{},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{},
		},
		{
			// The fix for task 272. The size of the ask decides how far the
			// control goes, so an ask well inside what the control can do
			// lands part way rather than against the stop. A ten-band
			// equaliser came out with six of its bands at 15dB because every
			// ask read as the full extent of the control.
			name: "an ask inside the control's reach lands part way",
			curves: s.curve("Tone", 0.1,
				measured.Point{Value: 0, Figures: measured.Figures{Mid: 1}},
				measured.Point{Value: 0.5, Figures: measured.Figures{Mid: 10}},
				measured.Point{Value: 1, Figures: measured.Figures{Mid: 20}},
			),
			want: measured.Figures{Mid: 2},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{"Tone": 0.5},
		},
		{
			// And an ask beyond it is not an ask for this control. The 16kHz
			// band of this device's ten-band moves a bass's midrange by 0.001
			// of a point against genres asking for two to twenty-two, and it
			// sat at 15dB delivering nothing.
			name: "an ask beyond the control's reach leaves it alone",
			curves: s.curve("Tone", 0.1,
				measured.Point{Value: 0, Figures: measured.Figures{Mid: 1}},
				measured.Point{Value: 0.5, Figures: measured.Figures{Mid: 10}},
				measured.Point{Value: 1, Figures: measured.Figures{Mid: 20}},
			),
			want: measured.Figures{Mid: 40},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{},
		},
		{
			// The reach is measured on the side being asked, because a control
			// is rarely symmetric about its middle. One equaliser band here
			// adds 17.5 points of midrange and takes away 2.3, so a single
			// spread is the boost side and asked to cut, every cut in the
			// sweep read as too little and the deepest one won.
			//
			// This control adds 10 and takes away 1. An ask to cut by 2 is
			// beyond the cut side however far the boost side goes.
			name: "the reach is the side being asked for",
			curves: s.curve("Tone", 0.1,
				measured.Point{Value: 0, Figures: measured.Figures{Mid: 9}},
				measured.Point{Value: 0.5, Figures: measured.Figures{Mid: 10}},
				measured.Point{Value: 1, Figures: measured.Figures{Mid: 20}},
			),
			want: measured.Figures{Mid: -2},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{},
		},
		{
			// A sweep moves one control and leaves the rest where they sat, so
			// asking every dial for the whole displacement asks for one thing
			// as many times as there are dials. Two here, so each is asked for
			// half, and half of 16 is inside what one of them reaches.
			//
			// Without the split both would go to their stops and the block
			// would deliver 16 twice over.
			name: "the ask is shared among the dials that can answer it",
			curves: measured.Curves{Controls: map[string]measured.Curve{
				"Bass": {
					Control: "Bass", Settled: -20, SilentBelow: -50,
					Noise:  map[audio.Figure]float64{audio.KeyMid: 0.1},
					Points: s.at(1, 10, 20),
				},
				"Treble": {
					Control: "Treble", Settled: -20, SilentBelow: -50,
					Noise:  map[audio.Figure]float64{audio.KeyMid: 0.1},
					Points: s.at(1, 10, 20),
				},
			}},
			want: measured.Figures{Mid: 16},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{"Bass": 1, "Treble": 1},
		},
		{
			// A control whose whole range moves the figure less than that
			// figure's own noise is not counted into the share, because
			// counting it would give a real dial a smaller one on the
			// strength of a reading that says nothing.
			name: "a dial that moves nothing takes no share",
			curves: measured.Curves{Controls: map[string]measured.Curve{
				"Tone": {
					Control: "Tone", Settled: -20, SilentBelow: -50,
					Noise:  map[audio.Figure]float64{audio.KeyMid: 0.1},
					Points: s.at(1, 10, 20),
				},
				"Output": {
					Control: "Output", Settled: -20, SilentBelow: -50,
					Noise:  map[audio.Figure]float64{audio.KeyMid: 0.1},
					Points: s.at(10, 10.05, 10),
				},
			}},
			want: measured.Figures{Mid: 9},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{"Tone": 1},
		},
		{
			// A list is chosen by direction whatever the size, which is the
			// distinction `solve.Choice` and `solve.Knob` are built on. There
			// is no twelfth of a microphone to ask for, and the sizes are not
			// comparable either: 126Hz across a population of records against
			// 22Hz across one cabinet's microphones.
			name: "a list is still reached by direction alone",
			curves: measured.Curves{Controls: map[string]measured.Curve{
				"Mic": {
					Control: "Mic", Kind: "int", Settled: -20, SilentBelow: -50,
					Noise:  map[audio.Figure]float64{audio.KeyMid: 0.1},
					Points: s.at(1, 10, 20),
				},
			}},
			want: measured.Figures{Mid: 400},
			by:   measured.Weights{Mid: 1},
			set:  map[string]float64{"Mic": 1},
		},
		{
			name:   "a block with nothing swept sets nothing",
			curves: measured.Curves{},
			want:   measured.Figures{Mid: 9},
			by:     measured.Weights{Mid: 1},
			set:    map[string]float64{},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got := tt.curves.Toward(tt.want, tt.by)

			s.Require().Len(got, len(tt.set))

			for name, want := range tt.set {
				s.Require().InDelta(want, got[name].Value, 1e-9, name)
			}
		})
	}
}

// TestAsks covers whether a displacement asks for anything at all.
//
// One method and one table, so a case is a row rather than a file. The
// distinction it draws is between "no control of this block reaches what was
// asked" and "nothing was asked", which are two different answers and only one
// of them is about the block.
func (s *CurvesPublicTestSuite) TestAsks() {
	for _, tt := range []struct {
		name  string
		asked measured.Figures
		by    measured.Weights
		want  bool
	}{
		{
			name:  "a displacement on a figure the weights carry",
			asked: measured.Figures{Mid: 9},
			by:    measured.Weights{Mid: 1},
			want:  true,
		},
		{
			// What three of the eleven genres are in on a bass, where
			// SpectralFor drops the low and high bands: the only figure
			// displaced is one nothing is weighed on.
			name:  "a displacement only on a figure they do not",
			asked: measured.Figures{Low: 9},
			by:    measured.Weights{Mid: 1, Centroid: 1.0 / 1000.0},
			want:  false,
		},
		{
			name:  "a weighed figure displaced by nothing",
			asked: measured.Figures{Mid: 0},
			by:    measured.Weights{Mid: 1},
			want:  false,
		},
		{
			// hard-rock, which displaces the centroid by zero and the
			// midrange by zero, and is the reason this exists.
			name:  "nothing displaced at all",
			asked: measured.Figures{},
			by:    measured.Weights{Mid: 1, Centroid: 1.0 / 1000.0},
			want:  false,
		},
		{
			name:  "the centroid alone",
			asked: measured.Figures{Centroid: 40},
			by:    measured.Weights{Centroid: 1.0 / 1000.0},
			want:  true,
		},
		{
			name:  "the high band alone",
			asked: measured.Figures{High: 4},
			by:    measured.Weights{High: 1},
			want:  true,
		},
		{
			name:  "the low band alone",
			asked: measured.Figures{Low: 4},
			by:    measured.Weights{Low: 1},
			want:  true,
		},
		{
			name:  "no weights to carry anything",
			asked: measured.Figures{Mid: 9, Centroid: 40},
			want:  false,
		},
		// Harmonics alone. hard-rock displaces nothing a bass is weighed
		// on, and a genre displacing harmonics and nothing else would read
		// the same way without these rows.
		{
			name:  "harmonics alone is still an ask",
			asked: s.harmonics(-6.33),
			by:    measured.SpectralFor("bass"),
			want:  true,
		},
		{
			name:  "a displacement of none of it is not",
			asked: s.harmonics(0),
			by:    measured.SpectralFor("bass"),
		},
		{
			name:  "nor is no reading of it",
			asked: measured.Figures{},
			by:    measured.SpectralFor("bass"),
		},
		{
			// What it read as before task 276 weighed it.
			name:  "and nor is it where nothing weighs it",
			asked: s.harmonics(-6.33),
			by:    measured.Weights{Centroid: 1.0 / 1000.0, Mid: 1},
		},
	} {
		s.Run(tt.name, func() {
			s.Require().Equal(tt.want, tt.asked.Asks(tt.by))
		})
	}
}

// TestTowardRefusesAnIsolatedAmplifier covers the other half of task 254.
//
// A sweep of an amplifier alone has no cabinet in front of it and so no
// speaker rolloff, and what comes back is the buzz a cabinet exists to absorb:
// 43 of the 121 usable curves hold a position reading more than half its energy
// above 2kHz and all 43 are amplifiers. `Reach.Alone` records the size of it,
// and the part a lean cannot survive is that **four of eleven controls changed
// sign** in a real chain. `StartAt` has always refused one; this is the same
// refusal in the same package, which until now disagreed with itself.
func (s *CurvesPublicTestSuite) TestTowardRefusesAnIsolatedAmplifier() {
	tests := []struct {
		name     string
		block    string
		isolated bool
		// set is whether any control comes back.
		set bool
	}{
		{
			name:  "an amplifier swept alone sets nothing",
			block: "HD2_AmpSVBeastBrt", isolated: true, set: false,
		},
		{
			// The front half of an amplifier with no cabinet after it, which
			// is the same hazard for the same reason.
			name:  "a preamp swept alone sets nothing either",
			block: "HD2_PreampSVT4Pro", isolated: true, set: false,
		},
		{
			// What task 271 would produce. A reading taken through a cabinet
			// describes a chain, and the refusal is about the isolation
			// rather than about the kind of block.
			name:  "an amplifier swept through a cabinet is read",
			block: "HD2_AmpSVBeastBrt", isolated: false, set: true,
		},
		{
			// Everything else, and that is the evidence rather than a line
			// drawn for tidiness: the inverted curves are all amplifiers, and
			// no drive, compressor or equaliser swept alone reads upside
			// down.
			name:  "a drive swept alone is read",
			block: "HD2_DistKinkyBoost", isolated: true, set: true,
		},
		{
			// A file written before the block identifier was recorded says
			// nothing about what it swept, and a prefix nothing matches is
			// not an amplifier.
			name:  "a sweep that does not say what it swept is read",
			block: "", isolated: true, set: true,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			curves := s.curve("Tone", 0.1,
				measured.Point{Value: 0, Figures: measured.Figures{Mid: 1}},
				measured.Point{Value: 1, Figures: measured.Figures{Mid: 20}},
			)
			curves.Block, curves.Isolated = tt.block, tt.isolated

			got := curves.Toward(
				measured.Figures{Mid: 9}, measured.Weights{Mid: 1})

			if !tt.set {
				s.Require().Empty(got,
					"an amplifier's controls have to stay where the corpus "+
						"medians put them")

				return
			}

			s.Require().Len(got, 1)
		})
	}
}

// TestSharedSplitsHarmonics covers the apportionment reading it too.
//
// A sweep moves one control and leaves the rest where they sat, so asking
// every dial for the whole displacement asks for one thing as many times as
// there are dials. The figure being a pointer is why it cannot join the table
// the other four are in.
func (s *CurvesPublicTestSuite) TestSharedSplitsHarmonics() {
	at := func(mids ...float64) []measured.Point {
		out := make([]measured.Point, 0, len(mids))
		for i, mid := range mids {
			held := mid

			out = append(out, measured.Point{
				Value: float64(i) / float64(len(mids)-1),
				Figures: measured.Figures{
					Mid: mid, Level: -20, Harmonics: &held,
				},
			})
		}

		return out
	}

	curves := measured.Curves{Controls: map[string]measured.Curve{
		"Bass": {
			Control: "Bass", Settled: -20, SilentBelow: -50,
			Noise:  map[audio.Figure]float64{audio.KeyHarmonics: 0.1},
			Points: at(1, 10, 20),
		},
		"Treble": {
			Control: "Treble", Settled: -20, SilentBelow: -50,
			Noise:  map[audio.Figure]float64{audio.KeyHarmonics: 0.1},
			Points: at(1, 10, 20),
		},
	}}

	// Two dials move it past their own noise, so each is asked for half.
	got := measured.Shared(
		curves, s.harmonics(16), measured.Weights{Harmonics: 1})

	s.Require().NotNil(got.Harmonics)
	s.Require().InDelta(8.0, *got.Harmonics, 1e-9)

	// And the caller's own figures are untouched, because the two point at
	// the same number until one of them is replaced.
	want := s.harmonics(16)
	_ = measured.Shared(curves, want, measured.Weights{Harmonics: 1})
	s.Require().InDelta(16.0, *want.Harmonics, 1e-9)

	// Nothing to split where one dial alone can answer, which is the common
	// case and the one every drive on this device is in.
	one := measured.Curves{Controls: map[string]measured.Curve{
		"Tone": curves.Controls["Bass"],
	}}

	got = measured.Shared(one, s.harmonics(16), measured.Weights{Harmonics: 1})
	s.Require().InDelta(16.0, *got.Harmonics, 1e-9)

	// And nothing where it is not weighed at all.
	got = measured.Shared(curves, s.harmonics(16), measured.Weights{Mid: 1})
	s.Require().InDelta(16.0, *got.Harmonics, 1e-9)
}

// TestTowardAcrossEveryWeighedAxis covers a control read on each figure.
//
// `moves` walks the four weighed axes and answers on the first that moved more
// than its own noise, so a control that moves only the centroid, or only the
// high band, has to be read as moving.
func (s *CurvesPublicTestSuite) TestTowardAcrossEveryWeighedAxis() {
	for _, tt := range []struct {
		name string
		at   []measured.Point
		by   measured.Weights
		want measured.Figures
		set  bool
	}{
		{
			name: "a control that only moves the centroid",
			at: []measured.Point{
				{Value: 0, Figures: measured.Figures{Centroid: 100, Level: -20}},
				{Value: 1, Figures: measured.Figures{Centroid: 400, Level: -20}},
			},
			by:   measured.Weights{Centroid: 1.0 / 1000.0},
			want: measured.Figures{Centroid: 50},
			set:  true,
		},
		{
			name: "a control that only moves the low band",
			at: []measured.Point{
				{Value: 0, Figures: measured.Figures{Low: 90, Level: -20}},
				{Value: 1, Figures: measured.Figures{Low: 70, Level: -20}},
			},
			by:   measured.Weights{Low: 1},
			want: measured.Figures{Low: -5},
			set:  true,
		},
		{
			name: "a control that only moves the high band",
			at: []measured.Point{
				{Value: 0, Figures: measured.Figures{High: 1, Level: -20}},
				{Value: 1, Figures: measured.Figures{High: 9, Level: -20}},
			},
			by:   measured.Weights{High: 1},
			want: measured.Figures{High: 2},
			set:  true,
		},
		{
			// Every position below where the block settles, so there is
			// nothing to choose between and the defaults stand.
			name: "a control swept entirely below working level",
			at: []measured.Point{
				{Value: 0, Figures: measured.Figures{Mid: 10, Level: -60}},
				{Value: 1, Figures: measured.Figures{Mid: 20, Level: -55}},
			},
			by:   measured.Weights{Mid: 1},
			want: measured.Figures{Mid: 5},
			set:  false,
		},
	} {
		s.Run(tt.name, func() {
			got := measured.Curves{
				Controls: map[string]measured.Curve{
					"It": {Control: "It", Settled: -20, SilentBelow: -50, Points: tt.at},
				},
			}.Toward(tt.want, tt.by)

			if !tt.set {
				s.Require().Empty(got)

				return
			}

			s.Require().Len(got, 1)
		})
	}
}

// TestTowardFrom covers choosing a position by what it moves rather than by
// where it sits.
//
// The failure it exists for: a genre is measured off finished records and a
// cabinet off a dry signal through one block, so comparing the two directly
// sends every genre to whichever end of the control is closest. Eleven genres
// all chose the same microphone that way, and letting the same reading set the
// rest of the cabinet sent Distance to its maximum and LowCut to 79.9Hz.
func (s *CurvesPublicTestSuite) TestTowardFrom() {
	// Three positions: one below the median on the centroid, one at it, one
	// above. A genre leaning either way should reach the matching end.
	twelve := measured.Curves{
		Controls: map[string]measured.Curve{
			"Mic": {
				Control: "Mic", Kind: "int", Settled: -20, SilentBelow: -50,
				Points: []measured.Point{
					{Value: 0, Figures: measured.Figures{
						Centroid: 90, Low: 97, High: 0.1, Level: -20,
					}},
					{Value: 1, Figures: measured.Figures{
						Centroid: 118, Low: 95, High: 0.4, Level: -20,
					}},
					{Value: 2, Figures: measured.Figures{
						Centroid: 140, Low: 91, High: 0.9, Level: -20,
					}},
				},
			},
		},
	}

	tests := []struct {
		name string
		// asked is the displacement the genre was given, and by the weights
		// it is read under. Empty weights read the centroid alone.
		asked measured.Figures
		by    measured.Weights
		want  float64
		ok    bool
	}{
		{
			// A genre brighter than the other genres reaches the microphone
			// brighter than the others on its cabinet. The sizes are not
			// comparable and are not compared: 126Hz across a population of
			// records against 22Hz across one box.
			name:  "a brighter genre reaches a brighter microphone",
			asked: measured.Figures{Centroid: 126},
			want:  2, ok: true,
		},
		{
			name:  "and a darker one a darker microphone",
			asked: measured.Figures{Centroid: -25},
			want:  0, ok: true,
		},
		{
			// Nothing asked for on a weighed axis, so there is nothing to lean
			// toward and the default stands.
			name:  "a genre asking for nothing chooses nothing",
			asked: measured.Figures{},
			ok:    false,
		},
		{
			// The low and high bands, read the same way, so each axis the
			// weights carry is exercised rather than only the centroid.
			name:  "the low band leans the other way from the centroid",
			asked: measured.Figures{Low: -9},
			by:    measured.Weights{Low: 1},
			want:  2, ok: true,
		},
		{
			name:  "and the high band",
			asked: measured.Figures{High: 4},
			by:    measured.Weights{High: 1},
			want:  2, ok: true,
		},
		{
			// A figure the weights carry but the sweep does not move. Every
			// position reads the same mid, so that axis offers no lean and the
			// centroid decides alone.
			name:  "an axis the positions do not move is passed over",
			asked: measured.Figures{Centroid: 126, Mid: 9},
			by:    measured.Weights{Centroid: 1.0 / 1000.0, Mid: 1},
			want:  2, ok: true,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			by := tt.by
			if by == (measured.Weights{}) {
				by = measured.Weights{Centroid: 1.0 / 1000.0}
			}

			got, ok := twelve.TowardFrom("Mic", tt.asked, by)

			s.Require().Equal(tt.ok, ok)

			if tt.ok {
				s.Require().InDelta(tt.want, got, 1e-9)
			}
		})
	}
}

// TestTowardFromRefuses covers the sweeps that offer no choice.
func (s *CurvesPublicTestSuite) TestTowardFromRefuses() {
	at := func(points ...measured.Point) measured.Curves {
		return measured.Curves{Controls: map[string]measured.Curve{
			"Mic": {
				Control: "Mic", Settled: -20, SilentBelow: -50, Points: points,
			},
		}}
	}

	by := measured.Weights{Centroid: 1.0 / 1000.0}
	asked := measured.Figures{Centroid: 50}

	for _, tt := range []struct {
		name   string
		curves measured.Curves
		on     string
	}{
		{name: "a control nobody swept", curves: at(), on: "Mic"},
		{
			name:   "a control with one position",
			curves: at(measured.Point{Value: 0, Figures: measured.Figures{Centroid: 90, Level: -20}}),
			on:     "Mic",
		},
		{
			// Every position below working level, so there is nothing to
			// choose between: a quieter block reads as a close match to
			// anything.
			name: "positions all below working level",
			curves: at(
				measured.Point{Value: 0, Figures: measured.Figures{Centroid: 90, Level: -60}},
				measured.Point{Value: 1, Figures: measured.Figures{Centroid: 140, Level: -55}},
			),
			on: "Mic",
		},
		{
			// Every position reading alike offers no choice either.
			name: "positions that all read the same",
			curves: at(
				measured.Point{Value: 0, Figures: measured.Figures{Centroid: 118, Level: -20}},
				measured.Point{Value: 1, Figures: measured.Figures{Centroid: 118, Level: -20}},
			),
			on: "Mic",
		},
		{name: "a control the block does not have", curves: at(), on: "Distance"},
	} {
		s.Run(tt.name, func() {
			_, ok := tt.curves.TowardFrom(tt.on, asked, by)
			s.Require().False(ok)
		})
	}
}
