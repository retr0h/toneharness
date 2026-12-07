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

package asking_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/internal/asking"
	"github.com/retr0h/toneharness/pkg/sdk/internal/rigs"
	"github.com/retr0h/toneharness/pkg/sdk/internal/slug"
	"github.com/retr0h/toneharness/pkg/sdk/measured"
	"github.com/retr0h/toneharness/pkg/sdk/rig"
)

// AskingPublicTestSuite covers turning a request into the rig it describes.
//
// Against the real catalog and the real measurements, because choosing an
// amplifier by measuring is the half no reasoning about names can do, and a
// stubbed library would exercise the plumbing rather than the answer.
type AskingPublicTestSuite struct {
	suite.Suite

	cat *catalog.Catalog
	lib measured.Library
}

func (s *AskingPublicTestSuite) SetupSuite() {
	var err error

	s.cat, err = catalog.BuiltIn()
	s.Require().NoError(err)

	s.lib, err = measured.BuiltIn()
	s.Require().NoError(err)
}

// at is where the worked examples live, from this package.
func (s *AskingPublicTestSuite) at(
	name string,
) string {
	return filepath.Join(
		"..",
		"..",
		"testdata",
		"documents",
		name,
	)
}

// rigNamed is the shipped rigs, which is what the Client hands over.
//
// The real lookup rather than a double, because these cases are about an ask
// resolving end to end and the rigs ship in the binary: a stub would be
// asserting against itself.
func (s *AskingPublicTestSuite) rigNamed(
	name string,
) (rig.Spec, bool) {
	found, err := rigs.Find(rigs.Source{}, slug.Of(name))
	if err != nil {
		return rig.Spec{}, false
	}

	return found.Rig, true
}

// file writes a document and returns where it went.
func (s *AskingPublicTestSuite) file(
	name, body string,
) string {
	to := filepath.Join(s.T().TempDir(), name)
	s.Require().NoError(os.WriteFile(to, []byte(body), 0o600))

	return to
}

// TestResolve covers Resolve, which reads a request and answers with the rig
// it resolves to.
//
// One method and one table, so a case is a row rather than a file.
func (s *AskingPublicTestSuite) TestResolve() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// Holds the examples to the code.
			//
			// A worked example that stopped working is worse than none: it is
			// the first thing anybody runs, and it says the tool is broken
			// when the example is.
			name: "the worked example resolves",
			then: func() {
				got, err := asking.Resolve(context.Background(), asking.Ask{
					Spec:  s.at("like-a-record.yaml"),
					Setup: s.at("mine.config.yaml"),
				}, s.cat, s.lib, s.rigNamed, "", "")

				s.Require().NoError(err)
				s.Require().NotEmpty(got.Rig.Chain)
				s.Require().NotEmpty(got.Notes, "a resolution says what it made of the ask")
			},
		},
		{
			// A request that says nothing about what is owned.
			//
			// Somebody asking what a record sounds like has not necessarily
			// said what is in the room, and the answer says what it assumed
			// rather than refusing.
			name: "a setup is optional",
			then: func() {
				got, err := asking.Resolve(context.Background(), asking.Ask{
					Spec: s.at("like-a-record.yaml"),
				}, s.cat, s.lib, s.rigNamed, "", "")

				s.Require().NoError(err)
				s.Require().NotEmpty(got.Rig.Chain)
			},
		},
		{
			// Both paths that read a file.
			name: "a document that is not there is reported",
			then: func() {
				absent := filepath.Join(s.T().TempDir(), "nowhere.yaml")

				tests := []struct {
					name string
					in   asking.Ask
				}{
					{name: "the ask", in: asking.Ask{Spec: absent}},
					{
						name: "the setup",
						in:   asking.Ask{Spec: s.at("like-a-record.yaml"), Setup: absent},
					},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						_, err := asking.Resolve(context.Background(), tt.in, s.cat, s.lib, s.rigNamed, "", "")

						s.Require().Error(err)
						s.Require().ErrorContains(err, absent,
							"the error names the file somebody has to go and look at")
					})
				}
			},
		},
		{
			// The statistics, which resolving reads so that a block chosen by
			// measurement can be held against how many measured chains hold
			// one. A path that is not there is the person's to fix, and a
			// resolution that carried on would choose from a pool nothing
			// vetoed while reporting nothing.
			name: "statistics that are not there are reported",
			then: func() {
				absent := filepath.Join(s.T().TempDir(), "nowhere.json")

				_, err := asking.Resolve(context.Background(),
					asking.Ask{Spec: s.at("like-a-record.yaml")},
					s.cat, s.lib, s.rigNamed, "", absent)

				s.Require().Error(err)
				s.Require().ErrorContains(err, absent,
					"the error names the file somebody has to go and look at")
			},
		},
		{
			// A file that reads but is not a ToneSpec.
			name: "a document that is not one is reported",
			then: func() {
				tests := []struct {
					name string
					in   asking.Ask
				}{
					{
						name: "an ask that is not one",
						in:   asking.Ask{Spec: s.file("ask.yaml", "schema: Nonsense\n")},
					},
					{
						name: "a setup that is not one",
						in: asking.Ask{
							Spec:  s.at("like-a-record.yaml"),
							Setup: s.file("setup.yaml", "schema: Nonsense\n"),
						},
					},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						_, err := asking.Resolve(context.Background(), tt.in, s.cat, s.lib, s.rigNamed, "", "")

						s.Require().Error(err)
					})
				}
			},
		},
		{
			// Why both halves come back.
			//
			// A request that could not be honoured has usually said why in
			// the notes, and the error on its own is the half that does not
			// help.
			name: "notes travel with a failure",
			then: func() {
				got, err := asking.Resolve(context.Background(), asking.Ask{
					Spec: s.file("insisted.yaml", `schema: ToneSpec
version: "4.0.0"
id: insisted
ask:
  genre: [rock]
  gear:
    - gear: Ampeg B-15
      role: amp
      insist: true
rig:
  instrument: bass
  chain:
    - {role: amp, gear: Ampeg SVT}
`),
				}, s.cat, s.lib, s.rigNamed, "", "")

				s.Require().Error(err, "a request that insisted on gear the device has not")
				s.Require().NotEmpty(got.Notes, "and the notes say which gear, and why")
			},
		},
		{
			// The guard every operation carries.
			name: "a cancelled context is refused",
			then: func() {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()

				_, err := asking.Resolve(ctx, asking.Ask{
					Spec: s.at("like-a-record.yaml"),
				}, s.cat, s.lib, s.rigNamed, "", "")

				s.Require().ErrorIs(err, context.Canceled)
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

func TestAskingPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(AskingPublicTestSuite))
}

// TestCurvesIn reads a sweep, or says there is none.
func (s *AskingPublicTestSuite) TestCurvesIn() {
	dir := s.T().TempDir()

	// A real sweep, copied so the test does not depend on the committed tree
	// having any particular block in it.
	swept := filepath.Join(dir, "HD2_DistTeemah.json")
	s.Require().NoError(os.WriteFile(swept, []byte(`{
		"device": "HX Stomp",
		"gear": "Teemah!",
		"block": "HD2_DistTeemah",
		"controls": {"Drive": {"index": 1, "control": "Drive", "points": []}}
	}`), 0o600))

	// And a file that is not one, because a tree somebody points at is not a
	// tree somebody curated.
	s.Require().NoError(os.WriteFile(
		filepath.Join(dir, "HD2_DistBroken.json"), []byte("not json"), 0o600))

	tests := []struct {
		name string
		// dir is the tree to read, and model the block to look for.
		dir   string
		model string
		// found is whether a sweep came back.
		found bool
		// nothing is whether no accessor is handed out at all, which is how a
		// caller tells "no sweeps were offered" from "that block is not in
		// them".
		nothing bool
	}{
		{
			name: "a block the campaign reached",
			dir:  dir, model: "HD2_DistTeemah", found: true,
		},
		{
			// 179 of the device's 614 blocks are swept, so this is the
			// ordinary answer rather than an error.
			name: "a block it did not",
			dir:  dir, model: "HD2_DistNotSwept", found: false,
		},
		{
			name: "a file that will not decode",
			dir:  dir, model: "HD2_DistBroken", found: false,
		},
		{
			name: "no tree at all", dir: "", model: "HD2_DistTeemah",
			nothing: true,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			read := asking.CurvesIn(tt.dir)

			if tt.nothing {
				s.Require().Nil(read)

				return
			}

			s.Require().NotNil(read)

			got, ok := read(asking.ModelID(tt.model), "")
			s.Require().Equal(tt.found, ok)

			if tt.found {
				s.Require().Equal("Teemah!", got.Gear)
			}
		})
	}
}
