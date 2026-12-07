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
package compile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/internal/compile"
	"github.com/retr0h/toneharness/pkg/sdk/plan"
	"github.com/retr0h/toneharness/pkg/sdk/rig"
)

type ResolvePublicTestSuite struct {
	suite.Suite

	cat *catalog.Catalog
}

func (s *ResolvePublicTestSuite) SetupSuite() {
	s.cat = loadCatalog(&s.Suite)
}

// loadCatalog reads the fixture catalog every suite in this package builds
// against.
func loadCatalog(
	s *suite.Suite,
) *catalog.Catalog {
	f, err := os.Open(filepath.Join("testdata", "catalog.json"))
	s.Require().NoError(err)

	defer func() { s.Require().NoError(f.Close()) }()

	cat, err := catalog.Load(f)
	s.Require().NoError(err)

	return cat
}

// bassRig returns a bass rig naming amp, with optional cab and pedals.
//
// Pedals are written ahead of the amp because that is where the tests mean
// them to be: a chain is ordered by what the signal does, and nothing
// downstream reorders it.
//
// They carry the `other` role rather than a guess, because these fixtures do
// not say what the pedals are and stating a role they do not have would test
// the wrong thing.
func bassRig(
	amp string,
	cab string,
	pedals ...string,
) rig.Spec {
	spec := rig.Spec{
		Instrument: rig.InstrumentBass,
	}

	for _, p := range pedals {
		spec.Chain = append(spec.Chain,
			rig.ChainEntry{Role: rig.RoleOther, Gear: p})
	}

	spec.Chain = append(spec.Chain,
		rig.ChainEntry{Role: rig.RoleAmp, Gear: amp})

	if cab != "" {
		spec.Chain = append(spec.Chain,
			rig.ChainEntry{Role: rig.RoleCab, Gear: cab})
	}

	return spec
}

// miced is a bass rig whose cabinet states its own microphone and distance.
//
// The two fields the contract keeps beside `controls` rather than in it, which
// went into an attribute nothing on this device reads while the corpus decided
// the parameter: see `statedMicing`.
func miced(
	mic *int,
	distance *float64,
) rig.Spec {
	return rig.Spec{
		Instrument: rig.InstrumentBass,
		Chain: []rig.ChainEntry{
			{Role: rig.RoleAmp, Gear: "Ampeg SVT"},
			{
				Role: rig.RoleCab, Gear: "Fixture 2x12 Miced",
				Mic: mic, Distance: distance,
			},
		},
	}
}

// realised is the plan a rig fits to on the device a catalog describes.
//
// One block per chain entry, at factory settings, which is the chain the
// device-bound half of a test needs under whatever it is really asserting.
func realised(
	s *suite.Suite,
	spec rig.Spec,
	cat *catalog.Catalog,
) plan.Plan {
	made, _, err := compile.Realise("a-rig", spec, cat)
	s.Require().NoError(err)

	return made
}

// substituting names gear this catalog has no model for, and says what to put
// there instead.
func substituting(
	gear, instead string,
) rig.Spec {
	spec := bassRig("Ampeg SVT", "")
	spec.Chain[len(spec.Chain)-1] = rig.ChainEntry{
		Role: rig.RoleAmp,
		Gear: gear,
	}

	if instead != "" {
		spec.Chain[len(spec.Chain)-1].Substitute = &rig.Substitute{Gear: instead}
	}

	return spec
}

// TestResolve covers Resolve, which turns a rig, the ask beside it and a
// catalog into a chain.
//
// One method and one table, so a case is a row rather than a file.
func (s *ResolvePublicTestSuite) TestResolve() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// Turns gear a person names into models a device has.
			//
			// "Ampeg SVT" names neither the normal nor the bright channel, so
			// which of the two comes back is arbitrary. It is pinned here
			// because a row wants a value, and TestResolveIsDeterministic is
			// what guards that it stays put.
			name: "resolve",
			then: func() {
				tests := []struct {
					name   string
					spec   rig.Spec
					models []catalog.ModelID
					err    string
				}{
					{
						name:   "an amp brings the cabinet it was voiced with",
						spec:   bassRig("Ampeg SVT", ""),
						models: []catalog.ModelID{"HD2_AmpSVBeastBrt", "HD2_Cab8x10SVBeast"},
					},
					{
						name: "the chain keeps the order it was written in",
						spec: bassRig("Ampeg SVT", "", "Klon Centaur"),
						models: []catalog.ModelID{
							"HD2_DistMinotaur",
							"HD2_AmpSVBeastBrt",
							"HD2_Cab8x10SVBeast",
						},
					},
					{
						// **The cabinet goes straight after the amplifier, not
						// at the end.** Task 278.
						//
						// A rig naming an equaliser after its amplifier used to
						// come back as amp, eq, cab: the implied cabinet was
						// appended, so the equaliser worked on the amplifier's
						// raw output with the speaker simulation behind it.
						// The corpus then filled a compressor and a reverb
						// around that and what reached the pedal was
						// drive, comp, amp, eq, verb, cab.
						//
						// It was audible before it was measurable — "sounds
						// like a guitar, muddy and not clear" — and it moved
						// every block after the amplifier one place, which is
						// what made three footswitches look bound to the wrong
						// blocks. Only rigs naming no cabinet of their own
						// reach this, which is exactly the three genres that
						// were wrong on the pedal.
						name: "the cabinet lands behind its amp and ahead of what follows",
						spec: rig.Spec{
							Instrument: rig.InstrumentBass,
							Chain: []rig.ChainEntry{
								{Role: rig.RoleAmp, Gear: "Ampeg SVT"},
								{Role: rig.RoleOther, Gear: "Klon Centaur"},
							},
						},
						models: []catalog.ModelID{
							"HD2_AmpSVBeastBrt",
							"HD2_Cab8x10SVBeast",
							"HD2_DistMinotaur",
						},
					},
					{
						// Two pedals, descriptions of equal length. The identifier
						// decides, so the answer does not depend on map iteration order.
						name:   "the identifier breaks a tie",
						spec:   bassRig("Ampeg SVT", "", "Tied Pedal"),
						models: []catalog.ModelID{"HD2_TieA", "HD2_AmpSVBeastBrt", "HD2_Cab8x10SVBeast"},
					},
					{
						// "Fuzz Face" matches both the Fuzz Face and the Fuzz Face
						// Germanium Reissue. The shorter description is the closer answer.
						name:   "the closer description wins",
						spec:   bassRig("Ampeg SVT", "", "Fuzz Face"),
						models: []catalog.ModelID{"HD2_Short", "HD2_AmpSVBeastBrt", "HD2_Cab8x10SVBeast"},
					},
					{
						name:   "a cabinet the rig names beats the amp's own",
						spec:   bassRig("Ampeg SVT", "Ampeg SVT 410HLF"),
						models: []catalog.ModelID{"HD2_AmpSVBeastBrt", "HD2_CabNamed"},
					},
					{
						// A rig outlives any one device, so it goes on naming what was
						// really played and says separately what this device can do.
						name:   "gear nobody models, with a stand-in the rig names",
						spec:   substituting("Orange AD200B", "Ampeg SVT"),
						models: []catalog.ModelID{"HD2_AmpSVBeastBrt", "HD2_Cab8x10SVBeast"},
					},
					{
						name: "a stand-in nobody models either",
						spec: substituting("Orange AD200B", "Also Not A Thing"),
						err:  `"Also Not A Thing" stands in for "Orange AD200B"`,
					},
					{
						// Substituting an amplifier is not a detail, so without one the
						// build fails rather than picking something.
						name: "gear nobody models and no stand-in",
						spec: substituting("Orange AD200B", ""),
						err:  `no amp in this device's bass amps emulates "Orange AD200B"`,
					},
					{
						// Line 6 does not describe every cabinet in terms of real gear,
						// so one it cannot name is not a reason to refuse to build.
						name:   "a cabinet nobody models falls back to the amp's",
						spec:   bassRig("Ampeg SVT", "Some Cabinet Nobody Models"),
						models: []catalog.ModelID{"HD2_AmpSVBeastBrt", "HD2_Cab8x10SVBeast"},
					},
					{
						name:   "a partial name reaching the other channel",
						spec:   bassRig("Ampeg SVT (bright", ""),
						models: []catalog.ModelID{"HD2_AmpSVBeastBrt", "HD2_Cab8x10SVBeast"},
					},
					{
						name:   "an amp that names none at all",
						spec:   bassRig("Cabless Bass Head", ""),
						models: []catalog.ModelID{"HD2_AmpNoCab"},
					},
					{
						name:   "an amp naming a cabinet this device lacks",
						spec:   bassRig("Dangling Bass Head", ""),
						models: []catalog.ModelID{"HD2_AmpDanglingCab"},
					},
					{
						// The instrument narrows the search and does not decide it.
						//
						// A bass request prefers the half Line 6 tag Bass, and reaches
						// the rest only where that half emulates nothing by the name.
						// The tag says who a model is sold to rather than what it is:
						// Line 6 tag the Fender Bassman a guitar amplifier, which is
						// what it is used for now and not what Fender built it for, so
						// refusing a named Bassman to a bassist answers a question
						// nobody asked.
						//
						// The cost is that a bassist who names a guitar amplifier by
						// mistake gets it rather than a refusal. A rig naming gear has
						// made a claim, and this honours it.
						name:   "a name the instrument's own half cannot answer reaches the rest",
						spec:   bassRig("Marshall JCM-800", ""),
						models: []catalog.ModelID{"HD2_AmpGuitarOnly"},
					},
					{
						// A cabinet miss is only recoverable because the amplifier names
						// the one it was voiced with. One that names none leaves nothing
						// to substitute.
						name: "a cabinet miss with nothing to fall back to",
						spec: bassRig("Cabless Bass Head", "Some Cabinet Nobody Models"),
						err:  "Some Cabinet Nobody Models",
					},
					{
						name: "gear no model emulates",
						spec: bassRig("Orange Rockerverb", ""),
						err:  "Orange Rockerverb",
					},
					{
						name: "a pedal no model emulates",
						spec: bassRig("Ampeg SVT", "", "Nonexistent Fuzz"),
						err:  "Nonexistent Fuzz",
					},
					{
						// A user IR block carries a slot index, not audio. Generating one
						// would point at whatever happened to be loaded in that slot.
						name: "a block needing the owner's own impulse response",
						spec: bassRig("Slotted Cab", ""),
						err:  "Slotted Cab",
					},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						got, _, _, _, err := compile.Resolve("test", tt.spec, compile.Intent{}, s.cat, nil)

						if tt.err != "" {
							s.Require().ErrorIs(err, compile.ErrNoSuchGear)
							s.Require().Contains(err.Error(), tt.err)

							return
						}

						s.Require().NoError(err)
						s.Require().Equal("test", got.Name,
							"no ask names it, so the rig's identifier does")
						s.Require().Equal(tt.models, models(got))
					})
				}
			},
		},
		{
			// Where the name on the screen comes from.
			//
			// The subject is the ask's, and it is what somebody wants to read
			// on the device: "Mike Dirnt" rather than "mike-dirnt". A document
			// with no ask has no subject to be named after, so its identifier
			// stands in, which beats a blank heading.
			name: "the ask names the preset",
			then: func() {
				tests := []struct {
					name   string
					intent compile.Intent
					want   string
				}{
					{
						name:   "the ask names the subject",
						intent: compile.Intent{Name: "Test Player"},
						want:   "Test Player",
					},
					{
						name: "no ask at all",
						want: "a-rig",
					},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						got, _, _, _, err := compile.Resolve(
							"a-rig", bassRig("Ampeg SVT", ""), tt.intent, s.cat, nil)

						s.Require().NoError(err)
						s.Require().Equal(tt.want, got.Name)
					})
				}
			},
		},
		{
			// A property rather than a case.
			//
			// "Ampeg SVT" names neither the normal nor the bright channel.
			// Whichever is chosen, it must not change because the catalog was
			// regenerated or because a map iterated in a different order.
			name: "resolve is deterministic",
			then: func() {
				first, _, _, _, err := compile.Resolve("a-rig", bassRig("Ampeg SVT", ""), compile.Intent{}, s.cat, nil)
				s.Require().NoError(err)

				for range 20 {
					again, _, _, _, err := compile.Resolve("a-rig", bassRig("Ampeg SVT", ""), compile.Intent{}, s.cat, nil)

					s.Require().NoError(err)
					s.Require().Equal(models(first), models(again))
				}
			},
		},
		{
			// The second return, which is what a person is told about
			// decisions made on their behalf.
			name: "resolve names what it chose for you",
			then: func() {
				_, added, _, _, err := compile.Resolve(
					"a-rig", bassRig("Ampeg SVT", "Some Cabinet Nobody Models"),
					compile.Intent{}, s.cat, nil)

				s.Require().NoError(err)
				s.Require().NotEmpty(added, "a substitution is a choice made for somebody")
				s.Require().Contains(added[0].Reason, "Some Cabinet Nobody Models")
				s.Require().Zero(added[0].Share, "a substitution is not a measurement")
			},
		},
		{
			// The values a block starts at.
			name: "resolve sets parameters",
			then: func() {
				tests := []struct {
					name  string
					spec  rig.Spec
					check func(plan.Block)
				}{
					{
						name: "every parameter starts at what Line 6 states",
						spec: bassRig("Ampeg SVT", ""),
						check: func(b plan.Block) {
							blk, ok := s.cat.Block(b.Model)
							s.Require().True(ok)

							want, ok := blk.Params["Drive"].Default.Float()
							s.Require().True(ok)

							got, ok := b.Params["Drive"].Float()
							s.Require().True(ok)
							s.Require().InDelta(want, got, 1e-9)
						},
					},
					{
						// A value with no kind produces a preset the device rejects.
						name: "a parameter with no stated default is skipped",
						spec: bassRig("Ampeg SVT", "", "Nothing Real"),
						check: func(b plan.Block) {
							s.Require().Empty(b.Params)
						},
					},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						got, _, _, _, err := compile.Resolve("test", tt.spec, compile.Intent{}, s.cat, nil)

						s.Require().NoError(err)
						s.Require().NotEmpty(got.Blocks)

						tt.check(got.Blocks[0])
					})
				}
			},
		},
		{
			// A word landing on the amplifier's own
			// controls, and a chain with no amplifier to land on.
			//
			// One method and one table, so a case is a row rather than a file.
			name: "words reach the amplifier",
			then: func() {
				for _, tt := range []struct {
					name string
					then func()
				}{
					{
						// A word turning a real knob.
						//
						// Drive, because it is the one control every amplifier in this
						// fixture carries. Which parameter each axis moves is covered
						// against a block built for it in move_test.go; what this proves
						// is that a rig's words reach the amplifier at all.
						name: "words reach the amplifier",
						then: func() {
							tests := []struct {
								name string
								term string
								up   bool
							}{
								{name: "pushed harder", term: "saturated", up: true},
								{name: "backed off", term: "clean"},
							}

							for _, tt := range tests {
								s.Run(tt.name, func() {
									plain, _, _, _, err := compile.Resolve(
										"a-rig", bassRig("Ampeg SVT", ""),
										compile.Intent{},
										s.cat,
										nil,
									)
									s.Require().NoError(err)

									got, _, moved, _, err := compile.Resolve(
										"a-rig", bassRig("Ampeg SVT", ""), described(tt.term), s.cat, nil)
									s.Require().NoError(err)

									s.Require().Len(moved, 1)
									s.Require().True(moved[0].Acted())
									s.Require().Equal("Drive", moved[0].Param)

									was := s.paramOf(plain, "Drive")
									now := s.paramOf(got, "Drive")

									if tt.up {
										s.Require().Greater(now, was)

										return
									}

									s.Require().Less(now, was)
								})
							}
						},
					},
					{
						// An ask describing a sound the rig has nowhere to make.
						//
						// The words are still what somebody asked for, so they are
						// reported as moving nothing rather than dropped.
						name: "words survive a chain with no amplifier",
						then: func() {
							spec := rig.Spec{
								Instrument: rig.InstrumentBass,
								Chain: []rig.ChainEntry{
									{Role: rig.RoleOther, Gear: "Klon Centaur"},
								},
							}

							_, _, moved, _, err := compile.Resolve("a-rig", spec, described("mid-forward"), s.cat, nil)

							s.Require().NoError(err)
							s.Require().Len(moved, 1)
							s.Require().False(moved[0].Acted())
						},
					},
				} {
					s.Run(tt.name, func() {
						// A row gets the same fresh state a method used to get.
						s.cat = loadCatalog(&s.Suite)

						tt.then()
					})
				}
			},
		},
		{
			// The silent case.
			//
			// The zero Intent, which is also what a rig read off disk is built with: it
			// carries settings somebody already applied, so there is nothing for a word to
			// decide.
			name: "an ask that says nothing moves nothing",
			then: func() {
				_, _, moved, _, err := compile.Resolve(
					"a-rig",
					bassRig("Ampeg SVT", ""),
					compile.Intent{},
					s.cat,
					nil,
				)

				s.Require().NoError(err)
				s.Require().Empty(moved)
			},
		},
		{
			// An ask answering one question
			// twice.
			name: "two words for one axis move nothing",
			then: func() {
				plain, _, _, _, err := compile.Resolve(
					"a-rig",
					bassRig("Ampeg SVT", ""),
					compile.Intent{},
					s.cat,
					nil,
				)
				s.Require().NoError(err)

				got, _, moved, _, err := compile.Resolve(
					"a-rig", bassRig("Ampeg SVT", ""),
					described("minimal-drive", "grit-on-attack"), s.cat, nil)
				s.Require().NoError(err)

				s.Require().Len(moved, 2)

				for _, m := range moved {
					s.Require().True(m.Contested())
					s.Require().Equal("drive", m.Against)
				}

				s.Require().InDelta(
					s.paramOf(plain, "Drive"), s.paramOf(got, "Drive"), 1e-9)
			},
		},
		{
			// Which of two answers to one
			// question stands, by who said it.
			//
			// One method and one table, so a case is a row rather than a file.
			name: "who yields on an axis two words answer",
			then: func() {
				for _, tt := range []struct {
					name string
					// written is what somebody put on the ask, derived what a genre earned
					// by measuring. Both land in the same Words, which is the arrangement
					// the precedence has to be read out of.
					written []string
					derived []string
					// acted is every term that moved a control, and yielded every term
					// that stood aside for one somebody wrote. Everything named in neither
					// is contested, which is the third outcome.
					acted     []string
					yielded   map[string]string
					contested []string
				}{
					{
						// The case this method exists for. `clean` is what punk measures as
						// and `grit-on-attack` is what the person asked for; both answer
						// drive. Counting them together cancelled the person's own word
						// against a measurement of records they never mentioned.
						name:    "a word somebody wrote beats one a genre earned",
						written: []string{"grit-on-attack"},
						derived: []string{"clean"},
						acted:   []string{"grit-on-attack"},
						yielded: map[string]string{"clean": "grit-on-attack"},
					},
					{
						// Unchanged, and the reason the rule is about standing rather than
						// about order: this cannot know which half they meant.
						name:      "two words somebody wrote still contradict",
						written:   []string{"minimal-drive", "grit-on-attack"},
						contested: []string{"minimal-drive", "grit-on-attack"},
					},
					{
						// Two genres disagreeing is still a contradiction, and still
						// nothing this can resolve, so nothing written means nothing wins.
						name:      "two genres disagreeing still contradict",
						derived:   []string{"clean", "saturated"},
						contested: []string{"clean", "saturated"},
					},
					{
						// A derived word on an axis nobody else answered is an ordinary
						// word. Yielding is about being outranked, not about provenance.
						name:    "a genre's word on an axis nobody contested",
						derived: []string{"grit-on-attack"},
						acted:   []string{"grit-on-attack"},
					},
					{
						// A word outside the vocabulary answers no axis, so it outranks
						// nothing. `chunky` must not silence what a genre measured: it
						// reaches no control, and a measurement standing aside for it would
						// leave the axis answered by neither.
						name:    "a word nothing defines does not outrank a measurement",
						written: []string{"chunky"},
						derived: []string{"clean"},
						acted:   []string{"clean"},
					},
					{
						// The mirror of it. A derived term nothing defines answers no axis
						// either, so it has nothing to stand aside from.
						name:    "a measurement of a word nothing defines",
						written: []string{"grit-on-attack"},
						derived: []string{"chunky"},
						acted:   []string{"grit-on-attack"},
					},
				} {
					s.Run(tt.name, func() {
						words := make([]compile.Word, 0, len(tt.written)+len(tt.derived))
						for _, t := range tt.written {
							words = append(words, compile.Word{Term: t})
						}

						for _, t := range tt.derived {
							words = append(words, compile.Word{Term: t, Derived: true})
						}

						_, _, moved, _, err := compile.Resolve(
							"a-rig", bassRig("Ampeg SVT", ""), compile.Intent{Words: words}, s.cat, nil)
						s.Require().NoError(err)

						by := map[string]compile.Moved{}
						for _, m := range moved {
							by[m.Term] = m
						}

						for _, term := range tt.acted {
							s.Require().True(by[term].Acted(), "%s moved nothing", term)
						}

						for term, to := range tt.yielded {
							s.Require().True(by[term].Yielded(), "%s did not yield", term)
							s.Require().Equal(to, by[term].YieldedTo)
						}

						for _, term := range tt.contested {
							s.Require().True(by[term].Contested(), "%s was not contested", term)
							s.Require().False(by[term].Yielded(),
								"a contradiction is not a word standing aside")
						}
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

// TestGear resolves one name, the way both halves of this project now do.
//
// Lowering a rig into a preset used to answer this question itself, with a map
// range that took whatever matched first. Two resolvers cannot both be right
// about which Ampeg SVT is meant, and the one that ignored the role would
// answer with a cabinet.
// TestResolveTakesAStatedMicrophoneAndRefusesABadOne covers the two values a
// cabinet keeps in fields of its own.
//
// The contract puts `mic` and `distance` beside `controls` rather than in it,
// on the reasoning that the device stores them as attributes and the catalog
// carries no range. That holds for the legacy cabinets and not for the mic'd
// impulse responses every rig here builds with, so a stated microphone went
// into `@mic`, which nothing on this device reads, and the parameter kept
// whatever wrote it last: a document asking for microphone 4 built one on 11.
//
// Through `Resolve` rather than against `statedMicing` directly, because what
// was broken was the wiring rather than the arithmetic.
func (s *ResolvePublicTestSuite) TestResolveTakesAStatedMicrophoneAndRefusesABadOne() {
	at := func(i int) *int { return &i }
	to := func(f float64) *float64 { return &f }

	got, _, _, _, err := compile.Resolve(
		"test", miced(at(4), to(2.5)), compile.Intent{}, s.cat, nil)
	s.Require().NoError(err)

	var cab *plan.Block

	for i := range got.Blocks {
		if got.Blocks[i].Model == "HD2_CabMicIr_Miced" {
			cab = &got.Blocks[i]
		}
	}

	s.Require().NotNil(cab, "the miced cabinet is in the chain")
	s.Require().Equal(catalog.Int(4), cab.Params["Mic"])
	s.Require().Equal(catalog.Float(2.5), cab.Params["Distance"])

	// And a figure the control cannot take is refused and named, rather than
	// reaching a device that would refuse the whole preset.
	_, _, _, _, err = compile.Resolve(
		"test", miced(nil, to(99)), compile.Intent{}, s.cat, nil)
	s.Require().ErrorContains(err, "Distance")
}

func (s *ResolvePublicTestSuite) TestGear() {
	tests := []struct {
		name       string
		gear       string
		role       rig.Role
		instrument string
		// holds names controls the document states, which decide between models
		// sharing a name.
		holds []string
		want  catalog.ModelID
		err   error
	}{
		{
			name:       "an amplifier by name",
			gear:       "Ampeg SVT (normal",
			role:       rig.RoleAmp,
			instrument: "bass",
			want:       "HD2_AmpSVBeastNrm",
		},
		{
			// The role is half the question: this catalog holds a cabinet
			// whose name matches an amplifier's, and asking for one must not
			// answer with the other.
			//
			// Which cabinet is the second half, and it is the one the gear map
			// describes. Two answer here: HD2_CabNamed, which the map holds as
			// an `Ampeg SVT 410HLF`, and HD2_Cab8x10SVBeast, which it holds as
			// nothing and which matches on Line 6's own name alone. A model
			// nothing is known about is not the closest description of an
			// Ampeg SVT, so it sorts last.
			//
			// This fixture's only described cabinet is a 4x10, which is why
			// that is the answer here. On the device it is the mic'd 8x10,
			// described as an `8x10" Ampeg SVT-810AV`, and that is the point
			// of the rule: it carries Mic, Position and Angle, costs 2.5% of
			// the chip against 7.2%, and was unreachable by any name a person
			// would type.
			name:       "a cabinet the gear map describes, over one it does not",
			gear:       "Ampeg SVT",
			role:       rig.RoleCab,
			instrument: "bass",
			want:       "HD2_CabNamed",
		},
		{
			// Line 6's own spelling still reaches their own model. Nothing
			// else matches it, so the rule above never gets a say, which is
			// what keeps a document naming a Line 6 block from being quietly
			// moved to another one.
			name:       "a cabinet by the name only Line 6 use",
			gear:       "8x10 Ampeg SVT-E",
			role:       rig.RoleCab,
			instrument: "bass",
			want:       "HD2_Cab8x10SVBeast",
		},
		{
			// Two models answer to this name and only one carries these
			// controls, so the controls decide. Without that, three models
			// called `1x12 US Deluxe` meant the shortest name won and the
			// build refused the document's own values against it.
			name:       "the controls decide between models sharing a name",
			gear:       "Ampeg SVT",
			role:       rig.RoleAmp,
			instrument: "bass",
			holds:      []string{"Bass", "Treble", "Drive"},
			want:       "HD2_AmpSVBeastNrm",
		},
		{
			// One control nothing carries must not discard the ones that do.
			//
			// `Typo` is on neither model, so no model carries every control and
			// the exact pass finds nothing. Ranking by how many each carries
			// still answers: three of four against one of four. Dropping
			// straight to the name instead picked the bright channel, which
			// holds a Drive and neither a Bass nor a Treble, and the document's
			// own values were then refused against it.
			name:       "one control nothing carries",
			gear:       "Ampeg SVT",
			role:       rig.RoleAmp,
			instrument: "bass",
			holds:      []string{"Bass", "Treble", "Drive", "Typo"},
			want:       "HD2_AmpSVBeastNrm",
		},
		{
			// And where no control matches at all, the name is the only
			// evidence there is, which is a rig somebody typed rather than one
			// lifted off a preset.
			name:       "no control matches anything",
			gear:       "Ampeg SVT",
			role:       rig.RoleAmp,
			instrument: "bass",
			holds:      []string{"Typo"},
			want:       "HD2_AmpSVBeastBrt",
		},
		{
			name:       "gear for the other instrument",
			gear:       "Guitar Only",
			role:       rig.RoleAmp,
			instrument: "bass",
			err:        compile.ErrNoSuchGear,
		},
		{
			name:       "gear nothing emulates",
			gear:       "Nonesuch 900",
			role:       rig.RoleAmp,
			instrument: "bass",
			err:        compile.ErrNoSuchGear,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			// Twice, because the answer used to depend on which way a map
			// ranged.
			for range 2 {
				got, err := compile.Gear(
					s.cat, tt.gear, tt.role, tt.instrument, tt.holds)

				if tt.err != nil {
					s.Require().ErrorIs(err, tt.err)

					continue
				}

				s.Require().NoError(err)
				s.Require().Equal(tt.want, got.ID)
			}
		})
	}
}

// TestFitKeepsTheKeysALiftGave covers which entry a block is filed under, which a
// fit used to flatten.
//
// A preset files each block under a `blockN` key, and that key is not the slot the
// block sits in: 4,437 processors in the corpus have a set of keys that is not the
// set of slots. Renumbering the keys moves every block in the file to a different
// entry, so a preset exported and built again had its amplifier filed where its
// drive had been and 187 of its 494 values read as changed.
//
// One method and one table, so a case is a row rather than a file.
func (s *ResolvePublicTestSuite) TestFitKeepsTheKeysALiftGave() {
	for _, tt := range []struct {
		name string
		// in is where each block says it is filed, -1 for a block that says
		// nothing, which is every block of a chain built from gear.
		in []int
		// want is where each has to end up.
		want []int
	}{
		{
			// A chain built from gear: nobody has filed these, so they take the
			// keys in order, which is what a fit always did.
			name: "a chain that says nothing takes the keys in order",
			in:   []int{-1, -1, -1},
			want: []int{0, 1, 2},
		},
		{
			// A chain lifted off a preset, with the keys the device used. Sparse
			// and out of order, and kept exactly.
			name: "a lifted chain keeps its own keys",
			in:   []int{2, 0, 7},
			want: []int{2, 0, 7},
		},
		{
			// A block the corpus filled in beside blocks that were lifted. It
			// takes the lowest key nothing else claims.
			name: "a block with no key takes the lowest one free",
			in:   []int{1, -1, 0},
			want: []int{1, 2, 0},
		},
		{
			// Two asking for one key. The first keeps it, because two blocks
			// cannot be the same entry, and the other moves to the lowest free.
			name: "two blocks asking for one key",
			in:   []int{3, 3, 3},
			want: []int{3, 0, 1},
		},
	} {
		s.Run(tt.name, func() {
			spec := plan.Plan{}
			for _, at := range tt.in {
				spec.Blocks = append(spec.Blocks, plan.Block{
					Model: "HD2_AmpSVBeastBrt", Pos: at,
				})
			}

			got := compile.Fit(spec, s.cat, twoChips(95.0))

			at := make([]int, 0, len(got.Blocks))
			for _, b := range got.Blocks {
				at = append(at, b.Pos)
			}

			s.Require().Equal(tt.want, at)
		})
	}
}

// TestFit covers Fit, which drops what a device has no room for.
//
// One method and one table, so a case is a row rather than a file.
func (s *ResolvePublicTestSuite) TestFit() {
	for _, tt := range []struct {
		name string
		then func()
	}{
		{
			// Places a chain across the processors a device has.
			name: "fit",
			then: func() {
				tests := []struct {
					name    string
					spec    rig.Spec
					limits  plan.Limits
					spilled bool
				}{
					{
						name:   "a small chain stays on the first processor",
						spec:   bassRig("Ampeg SVT", ""),
						limits: twoChips(95.0),
					},
					{
						// 60 + 60 + 26.67 + 7.2 cannot fit under 95 on one chip.
						name:    "overflow moves to the second",
						spec:    bassRig("Ampeg SVT", "", "Heavy Thing", "Heavy Thing"),
						limits:  twoChips(95.0),
						spilled: true,
					},
					{
						// 50 stereo + 26.67 + 7.2 overflows 80; 5 mono and the rest
						// would not, so this is the stereo figure being charged.
						name:    "a stereo block costs its stereo figure",
						spec:    bassRig("Ampeg SVT", "", "Wide Thing"),
						limits:  twoChips(80.0),
						spilled: true,
					},
					{
						// Regression: overflow was moved to dsp1 unconditionally. An HX
						// Stomp has one signal path — no preset in a corpus of 714 has a
						// second — so a block put there produces a file the device cannot
						// load. A chain that does not fit stays put and is rejected by
						// validation instead.
						name:   "a device with one path has nowhere to put overflow",
						spec:   bassRig("Ampeg SVT", "", "Wide Thing"),
						limits: oneChip(80.0),
					},
				}

				for _, tt := range tests {
					s.Run(tt.name, func() {
						spec, _, _, _, err := compile.Resolve("a-rig", tt.spec, compile.Intent{}, s.cat, nil)
						s.Require().NoError(err)

						fitted := compile.Fit(spec, s.cat, tt.limits)

						var second int

						for _, b := range fitted.Blocks {
							if b.DSP == 1 {
								second++
							}
						}

						if tt.spilled {
							s.Require().Positive(second, "something must move")

							return
						}

						s.Require().Zero(second, "nothing should have moved")
					})
				}
			},
		},
		{
			// The second processor having a ceiling of its own.
			//
			// Before this, everything that overflowed the first went onto the
			// second whatever it already held: three heavy blocks put 180 on
			// a chip with room for 95, and the chain was rejected by
			// validation rather than laid out.
			name: "fit budgets each processor",
			then: func() {
				spec, _, _, _, err := compile.Resolve(
					"a-rig", bassRig("Ampeg SVT", "", "Heavy Thing", "Heavy Thing", "Heavy Thing"),
					compile.Intent{}, s.cat, nil)
				s.Require().NoError(err)

				used := map[int]float64{}

				for _, b := range compile.Fit(spec, s.cat, twoChips(95.0)).Blocks {
					blk, ok := s.cat.Block(b.Model)
					s.Require().True(ok)

					used[b.DSP] += blk.DSP.Mono
				}

				// Two of the three heavy blocks have somewhere to go, one on each
				// processor. The third has nowhere, so it stays where it is and
				// validation is what refuses the chain.
				s.Require().Greater(used[0], 95.0,
					"the block nothing had room for is still counted against a processor")
				s.Require().LessOrEqual(used[1], 95.0,
					"the second processor is not a place to put whatever did not fit")
			},
		},
		{
			// A property of the whole result rather than of any one chain.
			name: "fit numbers each processor from zero",
			then: func() {
				spec, _, _, _, err := compile.Resolve(
					"a-rig", bassRig("Ampeg SVT", "", "Heavy Thing", "Heavy Thing"),
					compile.Intent{}, s.cat, nil)
				s.Require().NoError(err)

				seen := map[int]map[int]bool{}

				for _, b := range compile.Fit(spec, s.cat, twoChips(95.0)).Blocks {
					if seen[b.DSP] == nil {
						seen[b.DSP] = map[int]bool{}
					}

					s.Require().False(seen[b.DSP][b.Pos],
						"position %d used twice on chip %d", b.Pos, b.DSP)
					seen[b.DSP][b.Pos] = true
				}

				for dsp, positions := range seen {
					for i := range positions {
						s.Require().True(positions[i], "chip %d has a gap at %d", dsp, i)
					}
				}
			},
		},
		{
			// Keeps a catalog from another release from dropping blocks on
			// the floor.
			name: "fit ignores a block the catalog lacks",
			then: func() {
				spec, _, _, _, err := compile.Resolve("a-rig", bassRig("Ampeg SVT", ""), compile.Intent{}, s.cat, nil)
				s.Require().NoError(err)

				spec.Blocks[0].Model = "HD2_NotInThisCatalog"

				s.Require().Len(
					compile.Fit(spec, s.cat, twoChips(95.0)).Blocks, len(spec.Blocks))
			},
		},
	} {
		s.Run(tt.name, func() {
			tt.then()
		})
	}
}

// TestNoSuchGearError covers what somebody reads when nothing matched.
func (s *ResolvePublicTestSuite) TestNoSuchGearError() {
	tests := []struct {
		name string
		err  *compile.NoSuchGearError
		want string
	}{
		{
			name: "a miss inside one instrument's half of the catalog",
			err:  &compile.NoSuchGearError{Gear: "Orange", Kind: "amp", Instrument: "bass"},
			want: "bass amps",
		},
		{
			name: "one with nowhere left to look",
			err:  &compile.NoSuchGearError{Gear: "Orange", Kind: "block"},
			want: "this device's catalog",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Contains(tt.err.Error(), tt.want)
			s.Require().ErrorIs(tt.err, compile.ErrNoSuchGear)
		})
	}
}

// models names what a chain resolved to, in order.
func models(
	c plan.Plan,
) []catalog.ModelID {
	out := make([]catalog.ModelID, 0, len(c.Blocks))
	for _, b := range c.Blocks {
		out = append(out, b.Model)
	}

	return out
}

// described is the ask beside a rig, saying how it should sound.
//
// Beside rather than on it: the rig from rig is unchanged whatever words go
// with it, which is the split these tests are checking.
func described(
	terms ...string,
) compile.Intent {
	words := make([]compile.Word, 0, len(terms))
	for _, t := range terms {
		words = append(words, compile.Word{Term: t})
	}

	return compile.Intent{Words: words}
}

// paramOf reads one control off whichever block is the amplifier.
func (s *ResolvePublicTestSuite) paramOf(
	built plan.Plan,
	key string,
) float64 {
	for _, b := range built.Blocks {
		blk, ok := s.cat.Block(b.Model)
		if !ok || blk.Category != catalog.CategoryAmp {
			continue
		}

		v, ok := b.Params[key].Float()
		s.Require().True(ok, "the amplifier has no %s", key)

		return v
	}

	s.Require().Fail("no amplifier in the chain")

	return 0
}

func TestResolvePublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ResolvePublicTestSuite))
}

// twoChips is a device with somewhere to put overflow.
func twoChips(
	ceiling float64,
) plan.Limits {
	return plan.Limits{MaxBlocks: 8, Paths: 2, ChipCeiling: ceiling}
}

// oneChip is a device with a single signal path, like the HX Stomp.
func oneChip(
	ceiling float64,
) plan.Limits {
	return plan.Limits{MaxBlocks: 8, Paths: 1, ChipCeiling: ceiling}
}
