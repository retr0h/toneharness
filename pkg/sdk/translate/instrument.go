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

package translate

import (
	"fmt"
	"strings"

	"github.com/retr0h/toneharness/pkg/sdk/audio"
	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/config"
	"github.com/retr0h/toneharness/pkg/sdk/rig"
	"github.com/retr0h/toneharness/pkg/sdk/tone"
)

// likeTheirRig is the chain a named player already has researched, if anybody
// has.
//
// `like: { artist: Mike Dirnt }` is a request to sound like him, and somebody
// has read a magazine and written down what he played. Using that is not a
// shortcut around measuring: it is the stronger claim, because every piece of it
// carries a source and a measurement carries none.
//
// The name is slugged to find the rig, and handed over raw as well, because
// `rigs.Find` matches an identifier and the aliases beside it: "claypool" and
// "primus" both reach Les Claypool, and no slug of either produces the other.
//
// Only the roles that make a sound. A rig researched for somebody holds their
// amplifier and cabinet, and the request's own gear is layered over this by the
// caller, so what they named wins where the two overlap.
func likeTheirRig(
	spec tone.Ask,
	// wants is the instrument the chain is for. A rig researched for somebody
	// who plays another one is not gear for this chain, which is task 266.
	wants rig.Instrument,
	deps Deps,
	notes *Notes,
) ([]placed, bool) {
	if deps.RigNamed == nil || spec.Like == nil {
		return nil, false
	}

	who, kind := namedSubject(*spec.Like)
	if who == "" {
		return nil, false
	}

	found, ok := deps.RigNamed(who)
	if !ok {
		*notes = append(*notes, Note{
			About: who,
			Said: "no rig has been researched for that " + kind +
				", so nothing was taken from one",
		})

		return nil, false
	}

	// And only where they play the instrument this chain is for.
	//
	// Task 266. Nothing checked, so a guitar ask naming a bass player was
	// handed their Ampeg SVT and their 8x10: the gear is cited and it is
	// cited for a different instrument, which is a worse answer than none
	// because every claim on it is true.
	if found.Instrument != "" && wants != "" && found.Instrument != wants {
		*notes = append(*notes, Note{
			About: who,
			Said: fmt.Sprintf(
				"the rig researched for them is for %s and this is for %s, so "+
					"none of their gear was taken: an amplifier is for one "+
					"instrument or the other",
				found.Instrument, wants),
		})

		return nil, false
	}

	out := make([]placed, 0, len(found.Chain))
	for _, entry := range found.Chain {
		out = append(out, placed{entry: entry})
	}

	*notes = append(*notes, Note{
		About:    who,
		Said:     fmt.Sprintf("%d blocks came from the rig researched for them", len(out)),
		Honoured: true,
	})

	return out, len(out) > 0
}

// likeTheirGenre is the gear most of a genre's players used.
//
// A genre names its players and each of them may have a researched rig, so the
// gear a genre used is answerable from documents rather than fitted to a
// figure. Task 244 established the answer is a real mode and not an average:
// three of punk's five resolved players name an Ampeg SVT, and a fourth names
// an Ampeg SVT-II Pro.
//
// Only the amplifier and the cabinet, and deliberately. Those are the two a
// genre's players really did share, and everything else they held is one
// person's pedal rather than the genre's: taking the mode of a drive across
// seven punk bassists would invent a pedalboard nobody owned. What goes in
// front is the character's to decide, which is the rest of the rule in
// build-a-rig's measuring.md.
//
// Counted per role rather than as an amplifier-and-cabinet pair. Pairing reads
// better, because a head and the cabinet behind it are one decision, and it
// throws the answer away: punk's five resolved players name three Ampeg SVTs
// behind two different spellings of an 8x10, so the amplifier has a majority
// of three and no pair has more than two.
//
// A role whose players reach no majority gets nothing from here and falls
// through to the measurements, which is the honest answer rather than a mode of
// one. `RigNamed` reaches the rigs that ship and the ones somebody wrote, so a
// player with no document is not counted, and the note says how many were.
func likeTheirGenre(
	spec tone.Ask,
	// wants is the instrument the chain is for, for the reason
	// [likeTheirRig] takes it: task 266.
	wants rig.Instrument,
	deps Deps,
	notes *Notes,
) ([]placed, bool) {
	if deps.RigNamed == nil || len(spec.Genre) == 0 {
		return nil, false
	}

	got, ok := audio.ShippedGenre(string(spec.Genre[0]))
	if !ok || !got.Usable || len(got.Who) == 0 {
		return nil, false
	}

	// And only where its players play the instrument this chain is for.
	//
	// The same guard [genreTarget] has on the figures, on the gear. It had
	// one and not the other, so a guitar ask naming hard-rock was refused its
	// figures with "bass sits about an octave from guitar" in the same breath
	// as being handed the Ampeg SVT three of its five players used.
	if got.Instrument != "" && wants != "" &&
		!strings.EqualFold(got.Instrument, string(wants)) {
		*notes = append(*notes, Note{
			About: string(spec.Genre[0]),
			Said: fmt.Sprintf(
				"its players are measured on %s and this is for %s, so none of "+
					"their gear was taken either",
				got.Instrument, wants),
		})

		return nil, false
	}

	// Collected per role before anything is counted, because deciding which
	// two names mean one box needs all of them.
	said := map[rig.Role][]rig.ChainEntry{}
	resolved := 0

	for _, who := range got.Who {
		found, has := deps.RigNamed(who)
		if !has {
			continue
		}

		// Counted once per player per role, so a rig naming two amplifiers
		// does not outvote a rig naming one.
		anything := false

		for _, role := range []rig.Role{rig.RoleAmp, rig.RoleCab} {
			for _, entry := range found.Chain {
				if entry.Role != role || entry.Gear == "" {
					continue
				}

				said[role] = append(said[role], entry)
				anything = true

				break
			}
		}

		if anything {
			resolved++
		}
	}

	out := []placed(nil)
	took := map[rig.Role]string{}

	for _, role := range []rig.Role{rig.RoleAmp, rig.RoleCab} {
		entry, count, ok := commonest(deps.Catalog, said[role], catalog.Category(role))

		// A majority rather than a plurality. Two players out of seven
		// agreeing is not what a genre used, and the measurements are a
		// better answer than a mode nobody holds.
		if !ok || count*2 <= resolved {
			continue
		}

		// The cabinet's own controls, set from its sweep.
		//
		// The amplifier's are left to the solve, which already tells the
		// genres apart: across the eleven it answers with ten distinct sets.
		// The cabinet's are not. Eight of the eleven arrived on the same
		// microphone at the same distance, because nothing chose them and the
		// corpus median is one answer for everybody, and that is what left
		// three genres sharing a preset after their amplifier and cabinet were
		// both taken from players who really did share them.
		//
		// The microphone is the biggest lever on this device and the last one
		// nobody pulled: across the twelve on one cabinet it moves the
		// centroid by a median of 32.7Hz where the whole choice of amplifier
		// for punk turned on 14Hz, and the harmonics from 6.6 to 21.4. Task
		// 242 measured it.
		//
		// A list rather than a dial, which is why it belongs here rather than
		// in the solve: `Mic` and `Position` are positions to pick and not
		// quantities to converge on, and task 253 is about the solver being
		// best at the controls that should not reach a target.
		if role == rig.RoleCab {
			chose(&entry, spec, deps, notes)
		}

		out = append(out, placed{entry: entry})
		took[role] = fmt.Sprintf("%s in %d of %d", entry.Gear, count, resolved)
	}

	if len(out) == 0 {
		*notes = append(*notes, Note{
			About: string(spec.Genre[0]),
			Said: fmt.Sprintf(
				"%d of its %d players have a researched rig and no amplifier or "+
					"cabinet is in most of them, so the gear was measured for instead",
				resolved, len(got.Who)),
		})

		return nil, false
	}

	for _, role := range []rig.Role{rig.RoleAmp, rig.RoleCab} {
		said, chose := took[role]
		if !chose {
			continue
		}

		*notes = append(*notes, Note{
			About:    string(spec.Genre[0]),
			Said:     said + " of its players with a researched rig, so it was taken rather than measured for",
			Honoured: true,
		})
	}

	return out, true
}

// namedSubject is who a request says to sound like, and what kind of thing they
// are.
//
// One of three, in the order a narrower claim beats a wider one: a song is one
// recording, an artist is a body of work, and a band is several people's. A
// request naming more than one is answered by the narrowest, because that is the
// one it was most specific about.
func namedSubject(
	like tone.Like,
) (string, string) {
	switch {
	case like.Song != nil && *like.Song != "":
		return *like.Song, "song"
	case like.Artist != nil && *like.Artist != "":
		return *like.Artist, "player"
	case like.Band != nil && *like.Band != "":
		return *like.Band, "band"
	}

	return "", ""
}

// instrumentFor is what the rig is played on.
//
// The setup first, because what somebody owns is a fact and what they want
// changes every time they ask. A setup naming several says which to assume.
//
// **Then the ask, which is task 266.** This read the setup and nothing else,
// so a request carrying `instrument: guitar` and no setup was answered "the
// setup names none, so this is for bass" and built a bass rig: a guitar ask
// naming hard-rock was handed an Ampeg SVT, because that is what three of
// hard-rock's five documented players used and nothing checked what they
// played it on. The contract's own description of the field is "what this is
// for, where the request asserts it rather than leaving it to the Setup",
// which is exactly the case the setup cannot answer.
//
// A bass where neither says, and it says so.
func instrumentFor(
	spec tone.Ask,
	setup config.Config,
	notes *Notes,
) rig.Instrument {
	// The setup's instrument, where its name actually says which kind it is.
	//
	// Asked before the request, because somebody who wrote down what they own
	// has said something more specific than a genre, and asked only for the
	// certain answer: a name that does not say is a guess, and a guess must
	// not outrank the request. It did. A setup naming a Rickenbacker 4001 or
	// a Fender Jazz answered guitar over an ask that said bass in as many
	// words, because the guess came first and the request was never reached.
	held, told := heldIsFor(setup)
	if told {
		kind, certain := gearIsFor(held, notes)
		if certain {
			return kind
		}
	}

	if spec.Instrument != nil && *spec.Instrument != "" {
		*notes = append(*notes, Note{
			About: "instrument",
			Said: fmt.Sprintf(
				"the setup names none and the request asks for %s, so that is "+
					"what this is for", *spec.Instrument),
			Honoured: true,
		})

		return rig.Instrument(*spec.Instrument)
	}

	// The guess, now that the request has had its say. A name that says
	// neither is still evidence of something: a Stratocaster in a setup and
	// nothing in the ask is a guitar, and answering bass there would be worse
	// than answering from the name.
	if told {
		kind, _ := gearIsFor(held, notes)

		return kind
	}

	// Honoured, because an assumption that was made is a thing that happened.
	// It read "could not" beside the device note saying the same thing about
	// the same absent setup, which told somebody the tool had failed at
	// something it had in fact decided.
	*notes = append(*notes, Note{
		About:    "instrument",
		Said:     "neither the setup nor the request names one, so this is for bass",
		Honoured: true,
	})

	return rig.InstrumentBass
}

// heldIsFor is the instrument a setup speaks for, where it names one.
//
// The default where one is marked, and the first otherwise, which is the order
// [instrumentFor] always read them in. Lifted out because that order is now
// consulted twice: once for what the name says for certain, and once for the
// guess after the request has been heard.
func heldIsFor(
	setup config.Config,
) (config.Held, bool) {
	if setup.Instruments == nil {
		return config.Held{}, false
	}

	for _, held := range *setup.Instruments {
		if held.Default != nil && *held.Default {
			return held, true
		}
	}

	if len(*setup.Instruments) > 0 {
		return (*setup.Instruments)[0], true
	}

	return config.Held{}, false
}

// gearIsFor is which kind of instrument a setup entry describes, and whether
// the name said so or was guessed at.
//
// The second answer is the point. "Bass" in the name is certain and so is a
// bass somebody would name without the word, and everything else is a guess
// that must not outrank a request saying which instrument this is for.
// [instrumentFor] asks twice on that basis.
//
// pkg/cli's referenceIsFor asks the same shape of question of a reference
// recording's filename and answers nothing where it cannot tell: a
// measurement may claim no instrument, and a rig's instrument field may not be
// empty. Neither is named for the question they share, because merging them
// would make one of the two answers wrong.
func gearIsFor(
	held config.Held,
	notes *Notes,
) (rig.Instrument, bool) {
	name := strings.ToLower(held.Gear)

	if strings.Contains(name, "bass") {
		return rig.InstrumentBass, true
	}

	for _, one := range bassesByName {
		if !strings.Contains(name, one) {
			continue
		}

		*notes = append(*notes, Note{
			About:    held.Gear,
			Said:     "read as a bass, which is what that name is",
			Honoured: true,
		})

		return rig.InstrumentBass, true
	}

	*notes = append(*notes, Note{
		About:    held.Gear,
		Said:     "read as a guitar rather than a bass",
		Honoured: true,
	})

	return rig.InstrumentGuitar, false
}

// bassesByName are basses whose names do not carry the word.
//
// A list is not a thing to enjoy and the alternative is worse. The catalog
// cannot answer this: it models amplifiers and effects, and a Rickenbacker
// 4001 is neither. So the names come from the one place this repository has
// evidence of what people play, the gear its own artist rigs cite: a
// Precision, a Jazz Bass, a Rickenbacker 4001, a Stingray, a Spector, a Music
// Man, a Lakland, a Thunderbird.
//
// Incomplete on purpose rather than by accident. A name this does not know
// falls through to the request, which is the half of the fix that does not
// depend on a list being right: only a setup naming a bass with no request to
// fall back on needs this to recognise it.
//
// Lower case, because the comparison is.
var bassesByName = []string{
	"precision", "jazz bass", "rickenbacker", "stingray", "sting ray",
	"thunderbird", "spector", "music man", "musicman", "lakland",
	"sadowsky", "warwick", "fodera", "dingwall", "modulus", "alembic",
	"höfner", "hofner", "jaco", "p-bass", "pbass", "jbass",
}
