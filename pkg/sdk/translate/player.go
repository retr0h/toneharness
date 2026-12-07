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
	"github.com/retr0h/toneharness/pkg/sdk/internal/slug"
	"github.com/retr0h/toneharness/pkg/sdk/measured"
	"github.com/retr0h/toneharness/pkg/sdk/tone"
)

// genreTarget is the middle of a genre's records, for an ask that names no
// recording.
//
// This is what lets a request made of nothing but a genre and some adjectives
// resolve. It used to be refused with "nothing in it can be measured against",
// which was true of the code and not of the data: the figures a genre is measured
// to are the same four [measured.Nearest] ranks the device's amplifiers on, and
// they already ship.
//
// The first genre that can answer, in the order the ask names them, so a sound
// that is both punk and pop-punk aims at the one it was named for first. Taking
// the mean of two populations would invent a third that nobody measured.
//
// Two guards, both the ones genreWords already applies. Under the threshold is
// reported and never computed from: eight records from three players, or the
// genre is one band's sound wearing a genre's name. And a genre measured on
// another instrument is refused rather than used weakly, because a bass
// centroid sits an octave below a guitar's and the nearest amplifier to the
// wrong octave is not a weaker answer, it is a different question.
func genreTarget(
	spec tone.Ask,
	deps Deps,
	notes *Notes,
) (aim, bool) {
	wants := ""
	if spec.Instrument != nil {
		wants = string(*spec.Instrument)
	}

	// No guard against an empty name. The contract holds each genre to
	// `minLength: 1` and `pattern: "\S"`, so a blank one does not load, and a
	// branch no document can reach is a branch nothing can test.
	for _, named := range spec.Genre {
		got, ok := audio.ShippedGenre(slug.Of(named))
		if !ok || !got.Usable {
			continue
		}

		if wants != "" && got.Instrument != "" && wants != got.Instrument {
			*notes = append(*notes, Note{
				About: named,
				Said: fmt.Sprintf("is measured on %s and this is for %s, so its "+
					"figures aim at nothing here", got.Instrument, wants),
			})

			continue
		}

		// No second check on the comparison population. Usable carries it, so a
		// genre that passed the test above has somewhere else to be measured
		// against by construction.
		earned := make([]string, 0, len(got.Terms))
		for _, term := range got.Terms {
			earned = append(earned, term.Term)
		}

		return aim{
			figures: displacedTo(got, deps.Measured.Baseline),
			named:   named,
			read:    got.Across.Measured(),
			records: got.Records,
			players: got.Players,
			earned:  earned,
			// The same caveat for every genre, because it is about the method
			// rather than about the genre: it says what measuring finished
			// records cannot separate, and that the answer moves when the
			// corpus gains players.
			caveat: "A genre measured off finished records, so the figures " +
				"carry the amplifier, the microphone, the desk and the master " +
				"of every one of them. This block is what sits nearest " +
				"those figures, not one anybody is known to have used. It " +
				"also moves: a genre is measured against the players who play " +
				"none of it, so this answer changes when the corpus gains " +
				"players, and it is worth rebuilding rather than trusting " +
				"indefinitely.",
		}, true
	}

	return aim{}, false
}

// playerTarget is what one player's own records measure as.
//
// A displacement, like a genre's and for the same reason: a player's figures
// come off finished records and a block's off a dry signal through one block,
// so the only comparable thing is how far each sits from its own normal.
// `Player.Elsewhere` is what the other players measure as and is packed
// beside the figures for this.
//
// **The median rather than the edge of their range, which is the opposite of a
// genre.** A genre aims at its edge because the middle is what every genre
// shares, and ten of the eleven displace less than 6.4 points from one
// baseline. One player's records are a much tighter distribution describing one
// person, so their middle is the thing being aimed at rather than the thing
// that hides them. Where a player's own records disagree more than players
// disagree with each other, `Scattered` says so and the figures describe none
// of their sounds; that is reported rather than aimed at.
//
// Answers false where nobody is named, where the name is not a player, or
// where the pack does not carry them, and the caller then falls through to the
// genre. A rig for somebody nobody has measured keeps the controls its sources
// justify, which is the honest answer.
func playerTarget(
	spec tone.Ask,
	deps Deps,
	notes *Notes,
) (aim, bool) {
	// The person the ask says to sound like, and only that.
	//
	// **Not `subject`**, which says who the ask is *for*. A subject-only ask
	// refuses and names `like` instead, deliberately: a rig for Mike Dirnt
	// resolving itself from the rig researched for Mike Dirnt is circular, and
	// `TestAnAskMayNameAPlayer` holds that refusal with the note that explains
	// which field somebody wanted.
	//
	// Reading a subject here broke that: a target made the measurements
	// answer, so a refusal became a build. The two are separable in principle,
	// since a rig for somebody aiming at their own records is not circular, and
	// separating them means changing where the refusal is decided rather than
	// quietly removing it.
	//
	// So an artist rig's own records are not reached from here. The gear in one
	// is authored and the resolve never passes through `chainFor`, so the
	// target it needs belongs on the resolve path where the document's own
	// identifier is known. Task 268 carries that.
	if spec.Like == nil || spec.Like.Artist == nil || *spec.Like.Artist == "" {
		return aim{}, false
	}

	who := slug.Of(*spec.Like.Artist)

	got, ok := audio.ShippedPlayer(who)
	if !ok {
		*notes = append(*notes, Note{
			About: who,
			Said: "no records of theirs are measured, so their controls are " +
				"whatever their sources justify rather than aimed at anything",
		})

		return aim{}, false
	}

	wants := ""
	if spec.Instrument != nil {
		wants = string(*spec.Instrument)
	}

	// And only where they play the instrument this chain is for. The guard
	// [genreTarget] carries, on the narrower target: it had one and a player
	// did not, so an ask that was refused hard-rock's figures for being
	// measured on a bass was handed a hard-rock bassist's figures in the same
	// breath by naming them in `like`.
	// Through [measured.Describes], which already answers both halves of it:
	// a player measured on the wrong instrument and one the pack cannot place
	// at all are refused for the same reason, and writing that test twice is
	// how the two sentences come to disagree.
	if err := measured.Describes(got.Instrument, wants); err != nil {
		*notes = append(*notes, Note{
			About: who,
			Said: fmt.Sprintf("their records %v, so their figures aim at "+
				"nothing here: a centroid is about an instrument before it is "+
				"about a player", err),
		})

		return aim{}, false
	}

	// No guard on `Elsewhere` being absent. `Corpus` fills it from the other
	// players and all 43 in this corpus carry it, so a branch for one player
	// alone is one nothing can reach and nobody has checked. `displacedTo`
	// already answers that case by leaving the baseline where it is, which is
	// the right answer: there is nothing to read them against.

	// Their records' own scatter, said rather than hidden. A player whose
	// records are several different sounds has figures describing none of them.
	for _, at := range got.Scattered {
		*notes = append(*notes, Note{
			About: who,
			Said: fmt.Sprintf(
				"their own records disagree about %s more than players disagree "+
					"with each other, so that figure describes none of their "+
					"sounds", at.Key),
		})
	}

	earned := make([]string, 0, len(got.Terms))
	for _, term := range got.Terms {
		earned = append(earned, term.Term)
	}

	figures, _ := AimAtPlayer(who, deps.Measured.Baseline, wants)

	return aim{
		figures: figures,
		named:   who,
		read:    got.Across.Measured(),
		records: got.Records,
		players: 1,
		earned:  earned,
		caveat: "A player measured off their own finished records, so the " +
			"figures carry the amplifier, the microphone, the desk and the " +
			"master of every one of them. The gear is what their sources say " +
			"they played and is not moved by this; only the controls on it are " +
			"set, and they are set to what those records measure as.",
	}, true
}

// AimAtGenre is what a genre's records measure as, as a displacement a block
// can be ranked against.
//
// The sibling of [AimAtPlayer] and the same arithmetic, with one difference
// that is the whole of task 310: **a genre aims at the edge of its own range
// and a player at the middle of theirs.** The middle is what every genre
// shares, and totalled over the three band shares ten of the eleven displace
// between 0.2 and 6.4 points from one baseline where the blocks they are
// ranked against span 50. So `displacedTo` is given the genre's terms, which
// is what makes it take an edge, and a player's are deliberately withheld.
//
// Exported for the reason [AimAtPlayer] is: a rig's identifier is who it is
// for, and three of the eleven genre rigs borrow their amplifier's own
// pairing, so their cabinet is added by the compiler and never passes through
// the gear-choosing path here. See task 242.
//
// False where the pack carries no genre by that name, which every artist rig
// and every slug that is not one of the eleven answers with.
//
// And false where the genre is measured on another instrument, which is the
// guard [genreTarget] already had on the path a request takes. This is the
// other door to the same figures: `presets.aimOf` reaches them by the rig's
// own identifier rather than by an ask, so a guitar rig named after a measured
// genre was handed that genre's bass figures with nothing to say so. Nothing
// ships in that state, because every genre measured here is bass and only a
// bass rig can be named after one, and the day a guitar genre is measured it
// would be the quietest kind of wrong: the solve converges and reports its
// tolerances met.
func AimAtGenre(
	slug string,
	baseline measured.Figures,
	// instrument is what the chain is for. Empty asks for the figures
	// whatever they were measured on, which is what a caller with no chain in
	// hand has to do.
	instrument string,
) (measured.Figures, bool) {
	got, ok := audio.ShippedGenre(slug)
	if !ok || got.Instrument == "" {
		return measured.Figures{}, false
	}

	if instrument != "" && !strings.EqualFold(got.Instrument, instrument) {
		return measured.Figures{}, false
	}

	return displacedTo(got, baseline), true
}

// AimAtPlayer is what one player's own records measure as, as a displacement
// a block can be ranked against.
//
// A displacement, like a genre's and for the same reason: a player's figures
// come off finished records and a block's off a dry signal through one block,
// so the only comparable thing is how far each sits from its own normal.
// [audio.Player.Elsewhere] is what the other players measure as and is packed
// beside the figures for this.
//
// **The middle of their records rather than an edge of them, which is the
// opposite of a genre.** It passes no terms to `displacedTo`, and that is what
// makes it take the middle: a genre aims at its edge because the middle is
// what every genre shares and ten of the eleven displace less than 6.4 points
// from one baseline, while one player's records describe one person.
//
// Exported because two paths need the same answer and the arithmetic has one
// owner. An ask saying `like: <artist>` arrives through `playerTarget`; an
// artist rig's gear is authored, so its resolve never reaches that and asks
// from the resolve path instead, where the document's own identifier says who
// it is for.
//
// False where the pack carries nobody by that name, and the caller then keeps
// whatever the rig's sources justify. The name is slugged, because the pack
// files a player under the directory their records sit in.
//
// False too where they are measured on another instrument, or where the pack
// cannot say which. The guard [AimAtGenre] carries, on the narrower target:
// `Player.Instrument` is the directory their records sit under, and a player
// with none is one nothing can hold against the chain asking. Refusing is the
// answer rather than aiming anyway, because a bassist's centroid sits an
// octave below a guitarist's and a guitar chain pulled down to it is not a
// near miss, it is a chain asked to sound like a different instrument.
func AimAtPlayer(
	who string,
	baseline measured.Figures,
	// instrument is what the chain is for, for the reason [AimAtGenre] takes
	// one, and empty means the same thing: take the figures as measured.
	instrument string,
) (measured.Figures, bool) {
	got, ok := audio.ShippedPlayer(slug.Of(who))
	if !ok {
		return measured.Figures{}, false
	}

	if instrument != "" &&
		(got.Instrument == "" || !strings.EqualFold(got.Instrument, instrument)) {
		return measured.Figures{}, false
	}

	return displacedTo(audio.Genre{
		Across:    got.Across,
		Elsewhere: got.Elsewhere,
	}, baseline), true
}
