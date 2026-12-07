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

package audio_test

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	goaudio "github.com/go-audio/audio"
	"github.com/go-audio/wav"
	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/sdk/audio"
)

// HandsPublicTestSuite covers holding one right hand against another.
//
// Synthesised notes rather than the dataset the committed figure came from.
// That audio is somebody else's, is not in the repository and is not in CI, so a
// test reading it would be a test that only ran here.
//
// The measurements that travel in the binary are held by the committed figure
// rather than the audio behind it: what has to keep working is the number
// anything downstream reads.
type HandsPublicTestSuite struct {
	suite.Suite

	root string
}

// note writes one, named the way IDMT-SMT-Bass names them.
func (s *HandsPublicTestSuite) note(
	dir, name string,
	hz float64,
) {
	at := filepath.Join(s.root, dir)
	s.Require().NoError(os.MkdirAll(at, 0o750))

	f, err := os.Create(filepath.Join(at, name)) //nolint:gosec // a path this test chose
	s.Require().NoError(err)

	enc := wav.NewEncoder(f, rate, 16, 1, 1)

	scale := math.Pow(2, 15) - 1
	samples := audio.Sine(hz, 0.5, rate, 0.8)
	data := make([]int, 0, len(samples))

	for _, v := range samples {
		data = append(data, int(v*scale))
	}

	s.Require().NoError(enc.Write(&goaudio.IntBuffer{
		Format:         &goaudio.Format{NumChannels: 1, SampleRate: rate},
		Data:           data,
		SourceBitDepth: 16,
	}))
	s.Require().NoError(enc.Close())
	s.Require().NoError(f.Close())
}

// measured holds the two directories against each other.
func (s *HandsPublicTestSuite) measured() audio.Hands {
	got, err := audio.HandsMeasured(
		os.DirFS(s.root), "fingers", "fingerstyle", "pick", "picked")
	s.Require().NoError(err)

	return got
}

// TestHandsMeasured covers pairing two directories of notes and taking the
// difference.
//
// One method and one table, so a case is a row rather than a file.
func (s *HandsPublicTestSuite) TestHandsMeasured() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// A higher note under the picked name, so the centroid moves up and
			// the direction is the one a plectrum reads on the real notes.
			name: "the same note two ways is one pair",
			then: func() {
				s.note("fingerstyle", "BS_1_EQ_1_FS_NO_1_0.wav", 110)
				s.note("picked", "BS_1_EQ_1_PK_NO_1_0.wav", 220)

				got := s.measured()

				s.Require().Equal(1, got.Pairs)
				s.Require().Equal(1, got.Agreed)
				s.Require().Equal("fingers", got.From)
				s.Require().Equal("pick", got.To)
				s.Require().Positive(got.Figures[audio.KeyCentroid].Mean,
					"the picked side reads higher, so the difference is positive")
			},
		},
		{
			// Pairing is on everything but the hand. A note either side has no
			// partner for is dropped, because the whole point is that nothing
			// else differs.
			name: "a note with no partner is not a pair",
			then: func() {
				s.note("fingerstyle", "BS_1_EQ_1_FS_NO_1_0.wav", 110)
				s.note("fingerstyle", "BS_1_EQ_1_FS_NO_1_1.wav", 110)
				s.note("picked", "BS_1_EQ_1_PK_NO_1_0.wav", 220)

				s.Require().Equal(1, s.measured().Pairs)
			},
		},
		{
			// A different bass or a different pickup setting is a different
			// recording, so it pairs with nothing.
			name: "another bass is another note",
			then: func() {
				s.note("fingerstyle", "BS_1_EQ_1_FS_NO_1_0.wav", 110)
				s.note("picked", "BS_2_EQ_1_PK_NO_1_0.wav", 220)

				s.Require().Zero(s.measured().Pairs)
			},
		},
		{
			// A file from somewhere else is skipped rather than guessed at. A
			// wrong pairing would compare two different notes and report the
			// difference as a hand.
			name: "a name this does not recognise is skipped",
			then: func() {
				s.note("fingerstyle", "take-one.wav", 110)
				s.note("picked", "take-one.wav", 220)

				s.Require().Zero(s.measured().Pairs)
			},
		},
		{
			// Nothing paired is not an error. Somebody holding one dataset and
			// not another gets no comparison rather than a failure.
			name: "nothing in common answers with nothing",
			then: func() {
				s.note("fingerstyle", "BS_1_EQ_1_FS_NO_1_0.wav", 110)
				s.note("picked", "BS_1_EQ_1_PK_NO_9_9.wav", 220)

				got := s.measured()

				s.Require().Zero(got.Pairs)
				s.Require().Empty(got.Figures)
			},
		},
		{
			// Agreement is counted on the centroid, and it is the useful half
			// of the claim: a mean every pair agreed with says the direction is
			// not in doubt however wide the spread is.
			name: "a pair moving the other way does not agree",
			then: func() {
				s.note("fingerstyle", "BS_1_EQ_1_FS_NO_1_0.wav", 110)
				s.note("picked", "BS_1_EQ_1_PK_NO_1_0.wav", 880)
				s.note("fingerstyle", "BS_1_EQ_1_FS_NO_2_0.wav", 880)
				s.note("picked", "BS_1_EQ_1_PK_NO_2_0.wav", 870)

				got := s.measured()

				s.Require().Equal(2, got.Pairs)
				s.Require().Equal(1, got.Agreed, "one of the two moved the other way")
			},
		},
		{
			name: "a directory that is not there is an error",
			then: func() {
				_, err := audio.HandsMeasured(
					os.DirFS(s.root), "fingers", "nowhere", "pick", "picked")

				s.Require().ErrorContains(err, "nowhere")
			},
		},
		{
			// The second directory, which is read after the first and so has
			// its own branch.
			name: "the other directory not being there is also an error",
			then: func() {
				s.note("fingerstyle", "BS_1_EQ_1_FS_NO_1_0.wav", 110)

				_, err := audio.HandsMeasured(
					os.DirFS(s.root), "fingers", "fingerstyle", "pick", "nowhere")

				s.Require().ErrorContains(err, "nowhere")
			},
		},
		{
			// A name that matches and a file that will not decode. Reported
			// rather than skipped: a note this cannot read is a note missing
			// from a pair, and a pair silently short is a figure measured on
			// fewer notes than it claims.
			name: "a note that is not audio is an error",
			then: func() {
				at := filepath.Join(s.root, "fingerstyle")
				s.Require().NoError(os.MkdirAll(at, 0o750))
				s.Require().NoError(os.WriteFile(
					filepath.Join(at, "BS_1_EQ_1_FS_NO_1_0.wav"),
					[]byte("not a wav"), 0o600))
				s.note("picked", "BS_1_EQ_1_PK_NO_1_0.wav", 220)

				_, err := audio.HandsMeasured(
					os.DirFS(s.root), "fingers", "fingerstyle", "pick", "picked")

				s.Require().ErrorContains(err, "BS_1_EQ_1_FS_NO_1_0.wav")
			},
		},
		{
			// A directory inside a directory of notes is not a note.
			name: "a directory among the notes is skipped",
			then: func() {
				s.note("fingerstyle", "BS_1_EQ_1_FS_NO_1_0.wav", 110)
				s.Require().NoError(os.MkdirAll(
					filepath.Join(s.root, "picked", "BS_1_EQ_1_PK_NO_1_0.wav"), 0o750))

				s.Require().Zero(s.measured().Pairs)
			},
		},
	} {
		s.Run(tt.name, func() {
			// Per row, because SetupTest runs once for the method and the notes
			// a row writes would otherwise pair with the next row's.
			s.root = s.T().TempDir()

			tt.then()
		})
	}
}

// TestTheMeasuredHandsLoad covers the embedded file parsing and saying
// something.
func (s *HandsPublicTestSuite) TestTheMeasuredHandsLoad() {
	all, err := audio.MeasuredHands()
	s.Require().NoError(err)
	s.Require().NotEmpty(all, "a hand is measured and ships")

	for _, got := range all {
		s.Run(got.From+" against "+got.To, func() {
			s.Require().NotEmpty(got.From)
			s.Require().NotEmpty(got.To)
			s.Require().NotEqual(got.From, got.To, "a hand against itself says nothing")
			s.Require().Positive(got.Pairs)
			s.Require().LessOrEqual(got.Agreed, got.Pairs,
				"more pairs agreed than were measured")
			s.Require().NotEmpty(got.Figures)
		})
	}
}

// TestUnpackHands covers reading the measured hands, and a file somebody edited.
//
// One method and one table, so a case is a row rather than a file.
func (s *HandsPublicTestSuite) TestUnpackHands() {
	for _, tt := range []struct {
		name string
		body string
		// pairs is how many comparisons the body holds, where it parses.
		pairs int
		// err is a fragment the message must carry. It names the measured hands
		// rather than a line of JSON, because a generated file somebody has been
		// into by hand is the case where knowing which file matters.
		err string
	}{
		{
			name: "what the generator writes",
			body: `[{"from":"fingers","to":"pick","pairs":468,` +
				`"figures":{"mid":{"mean":0.17}}}]`,
			pairs: 1,
		},
		{
			// An empty list is a corpus holding no pair of hands anybody has
			// measured, which is what a checkout with no audio generates.
			name: "nothing measured yet",
			body: "[]",
		},
		{
			name: "a file somebody edited",
			body: "not json",
			err:  "reading the measured hands",
		},
	} {
		s.Run(tt.name, func() {
			got, err := audio.UnpackHands([]byte(tt.body))

			if tt.err != "" {
				s.Require().ErrorContains(err, tt.err)

				return
			}

			s.Require().NoError(err)
			s.Require().Len(got, tt.pairs)
		})
	}
}

// TestHandsBetween covers the lookup, in both directions.
//
// One method and one table, so a case is a row rather than a file.
func (s *HandsPublicTestSuite) TestHandsBetween() {
	for _, tt := range []struct {
		name string
		// from and to are the hands asked for.
		from, to string
		// found says whether anybody has measured them.
		found bool
		// mids is the sign expected of the mid band's mean, where there is one.
		// A pick puts more energy in the mids than fingers do, so the figure is
		// positive in that direction and negative in the other.
		mids float64
	}{
		{
			// The direction the file stores.
			name: "the way it was measured",
			from: "fingers", to: "pick",
			found: true,
			mids:  1,
		},
		{
			// And the other way, which is that one negated rather than a thing
			// nobody measured. A caller should not have to know which way round
			// the file happens to hold it.
			name: "the other way round",
			from: "pick", to: "fingers",
			found: true,
			mids:  -1,
		},
		{
			// Nobody has held a thumb against a plectrum. Absent rather than
			// guessed: a rank would be invented and the whole point of the
			// figure is that it was measured.
			name: "two hands nobody has measured",
			from: "thumb", to: "pick",
		},
		{
			name: "a hand against itself",
			from: "pick", to: "pick",
		},
		{
			name: "a hand nothing names",
			from: "fingers", to: "",
		},
	} {
		s.Run(tt.name, func() {
			got, ok := audio.HandsBetween(tt.from, tt.to)

			s.Require().Equal(tt.found, ok)

			if !tt.found {
				return
			}

			s.Require().Equal(tt.from, got.From)
			s.Require().Equal(tt.to, got.To)

			mid := got.Figures[audio.KeyMid]

			if tt.mids > 0 {
				s.Require().Positive(mid.Mean)
			} else {
				s.Require().Negative(mid.Mean)
			}

			s.Require().Positive(mid.Spread,
				"a spread is reported beside the mean, not folded into it")

			// Reading it reversed must not change what it holds. The negation is
			// a view over the measurement rather than an edit to it, so the pairs
			// are the same pairs and a spread has no direction to reverse.
			back, ok := audio.HandsBetween(tt.to, tt.from)
			s.Require().True(ok)

			again, ok := audio.HandsBetween(tt.from, tt.to)
			s.Require().True(ok)

			s.Require().Equal(got, again)
			s.Require().Equal(got.Pairs, back.Pairs)
			s.Require().Equal(mid.Spread, back.Figures[audio.KeyMid].Spread)
		})
	}
}

func TestHandsPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(HandsPublicTestSuite))
}
