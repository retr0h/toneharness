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
	"strings"

	"github.com/retr0h/toneharness/pkg/sdk/audio"
	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/corpus"
	"github.com/retr0h/toneharness/pkg/sdk/measured"
	"github.com/retr0h/toneharness/pkg/sdk/tone"
)

// DisplacedFrom is how far a target sits from the library's own baseline.
//
// The inverse of what [displacedTo] built, so a chooser that needs the
// displacement rather than the position can have it without the target
// carrying both.
//
// Exported because the compiler needs the same thing and has no baseline to
// subtract: [measured.Curves.Toward] and [measured.Curves.TowardFrom] both
// read `want` as a lean rather than a position, and handing either an absolute
// figure reads as "more of everything", because a centroid in hertz and a band
// share are both positive whatever the target asks for.
func DisplacedFrom(
	at measured.Figures,
	baseline measured.Figures,
) measured.Figures {
	at.Centroid -= baseline.Centroid
	at.Low -= baseline.Low
	at.Mid -= baseline.Mid
	at.High -= baseline.High

	// Harmonics too, since task 276 weighs it. A pointer because a reading
	// taken before the figure existed has a gap rather than a zero, and a
	// displacement from a baseline that has no reading is not a displacement:
	// the target keeps its absolute figure and whatever reads it has both
	// sides absent, which [measured.Weights.between] skips.
	if at.Harmonics != nil && baseline.Harmonics != nil {
		was := *at.Harmonics - *baseline.Harmonics
		at.Harmonics = &was
	}

	return at
}

// named is the block the way a rig has to say it: the gear it emulates, which
// the measured library does not carry and the catalog does.
//
// The library knows a block by Line 6's name for it, because that is what a
// sweep was filed under. A rig may not: "Cali 400 Ch1" is this manufacturer's
// label for somebody else's amplifier, and a document naming it is one nobody
// can read on other hardware. A block the catalog has no entry for keeps the
// library's name, which is the only one anybody has.
func named(
	cat *catalog.Catalog,
	match measured.Match,
) string {
	if cat == nil {
		return match.Name
	}

	blk, ok := cat.Block(catalog.ModelID(match.ID))
	if !ok {
		return match.Name
	}

	if gear := blk.Gear(); gear != "" {
		return gear
	}

	return match.Name
}

// wanted narrows the candidates to the copies worth ranking.
//
// Line 6 ship the same gear several times and the copies are not equals. An
// amplifier also ships as a preamp with the power stage gone. A cabinet ships
// three times: a legacy impulse response carrying Low Cut, High Cut and Level,
// a mic'd one carrying Mic, Position, Distance and Angle as well, and the mic'd
// one again with a stereo Pan. [catalog.Block.Preferred] is where that order is
// written down, because the gear resolver and the compiler both sort on it.
// This is the third caller and it was ranking without it.
//
// Two rules, and they are separate because one is about copies of one piece of
// gear and the other is about the pool.
//
// A better copy of the same gear wins. Per gear rather than across the pool: 15
// of the 29 bass amplifiers are preamps or legacy ports, and dropping all of
// them lost the Fender Bassman (Silverface) altogether, which this device
// models only as a preamp. A copy with nothing better beside it is the best
// copy there is.
//
// A cabinet with a microphone beats one without. Across the pool, because the
// two are rarely the same cabinet: the nearest cabinet to punk of the 16 this
// device offers for bass was the legacy 1x12 Del Sol, which has no mic'd
// counterpart at all, so no per-gear rule would ever have reached it. It sat
// 86.8 from the target against the 93.9 of the mic'd 1x15 Ampeg B-15, and
// seven units nearer with nothing on it to aim. The microphone list moves a
// cabinet's centroid between 21 and 48Hz on the eight measured for bass,
// against a noise floor of 0.20Hz and the 71.8Hz the whole field spans. The
// cabinet that reads further out is the one that can be brought in.
//
// Asked of the parameters rather than the family, so it is the device's own
// answer to what a block offers. Nothing outside a cabinet carries a Mic, so
// it is no rule at all for an amplifier.
//
// Gear a request names by hand does not come through here. Somebody asking for
// a legacy Ampeg by name has made a decision, and this is not one.
func wanted(
	cat *catalog.Catalog,
	ranked []measured.Match,
) []measured.Match {
	if cat == nil {
		return ranked
	}

	// The best copy of each piece of gear, keyed by the gear rather than the
	// model. Keyed by name where Line 6 state no gear, which is every utility
	// block and no amplifier or cabinet.
	best := map[string]int{}
	offered := false

	for _, match := range ranked {
		block, held := cat.Block(catalog.ModelID(match.ID))
		if !held {
			continue
		}

		if _, has := block.Params[micControl]; has {
			offered = true
		}

		at := block.Preferred()
		if was, seen := best[gearOf(block)]; !seen || at < was {
			best[gearOf(block)] = at
		}
	}

	out := make([]measured.Match, 0, len(ranked))

	for _, match := range ranked {
		block, held := cat.Block(catalog.ModelID(match.ID))
		if !held {
			// Measured and not in the catalog, as everywhere else here: kept,
			// so the drift shows up as a block rather than as an absence.
			out = append(out, match)

			continue
		}

		if block.Preferred() != best[gearOf(block)] {
			continue
		}

		if _, has := block.Params[micControl]; offered && !has {
			continue
		}

		out = append(out, match)
	}

	return out
}

// gearOf is what identifies the gear a block is a copy of.
//
// The real gear where Line 6 say it, because that is what makes two models
// copies of one thing rather than two things: HD2_AmpSVBeastNrm and
// HD2_PreampSVBeastNrm are both an Ampeg SVT. The name otherwise, which is what
// the utility blocks have and no amplifier or cabinet needs.
func gearOf(
	block catalog.Block,
) string {
	if block.BasedOn != "" {
		return block.BasedOn
	}

	return block.Name
}

// asPlayed is the blocks that leave the notes somebody played alone.
//
// A build choosing a block on somebody's behalf ranks the swept library by
// four figures, and four figures cannot tell a fuzz from an octave fuzz. Both
// answer a request for a dirty midrange, and only one of them is still playing
// the notes that went in. Of the 61 drives this device models, five add an
// interval, and against the eleven genres each read second or third rather
// than first: pop-punk's Sub Oct Fuzz 0.69 from the target against the
// winner's 0.21, rock's Octave Fuzz 0.87 against 0.68. Margins a single
// record moves.
//
// So the pool is narrowed before it is ranked rather than the ranking being
// taught something it cannot measure. [catalog.Block.ChangesTheNotes] owns
// which blocks those are and the argument for each.
//
// A block the catalog does not hold is kept, as everywhere else here: that is
// the catalog and the measured library drifting apart, and a shorter chain
// would hide the drift rather than report it.
//
// The second answer is the gear refused ahead of every block that survived,
// which is the refusal that changed what got chosen. Said out loud, because a
// pool that silently lost its nearest reads exactly like one where nothing
// came close.
func asPlayed(
	cat *catalog.Catalog,
	ranked []measured.Match,
) ([]measured.Match, []string) {
	if cat == nil {
		return ranked, nil
	}

	out := make([]measured.Match, 0, len(ranked))

	var ahead []string

	for _, match := range ranked {
		block, held := cat.Block(catalog.ModelID(match.ID))
		if !held || !block.ChangesTheNotes() {
			out = append(out, match)

			continue
		}

		// Nothing has survived yet, so this one read nearer than whatever
		// ends up being chosen.
		if len(out) == 0 {
			ahead = append(ahead, block.Gear())
		}
	}

	return out, ahead
}

// asHeld is the blocks a measured chain actually holds.
//
// The second thing four figures cannot say, after [asPlayed]. A fingerprint is
// four numbers off one block measured alone, so two pedals landing in the same
// place are interchangeable to it however differently anybody treats them. It
// has no way to know what a pedal is for.
//
// The corpus does, and says it in a figure of its own: how many of the chains
// measured for this instrument hold one. That is not taste and it is not one
// person's say-so, it is 172 bass chains, and it separates the readings this
// was raised for:
//
//	rock        BOSS Metal Zone MT-2    0 chains of 172
//	blues-rock  Big Muff Pi             0, and no Big Muff variant is held
//	punk        MAXON SD9               1
//	metal       Xotic EP Booster        7
//
// A block no measured chain holds is not a block a reading should put on
// somebody's board. Nineteen of the 56 swept drives are held by at least one
// chain and 37 by none, so there is a pool to rank inside rather than a
// shortlist of one.
//
// **It vetoes rather than ranks.** Measurement still chooses, and this only
// removes the candidates nothing says anybody plays. Preferring a popular
// block over a nearer one would be the other mistake: task 241's round three
// showed a documented pedal sitting 39th of 52 and 28.65 out against a
// nearest of 0.92, which is overruling the measurement rather than narrowing
// it.
//
// Nothing is refused where nothing survives. Both modulation blocks this
// device has swept are held by no chain at all, and an empty pool would turn
// a choice somebody can hear into no block at all. A category the corpus has
// nothing to say about keeps the ranking it had.
//
// The second answer is the gear refused ahead of everything that survived,
// for the same reason [asPlayed] reports its own: a pool that quietly lost
// its nearest reads exactly like one where nothing came close.
func asHeld(
	cat *catalog.Catalog,
	stats *corpus.Stats,
	instrument string,
	ranked []measured.Match,
) ([]measured.Match, []string) {
	if cat == nil || stats == nil {
		return ranked, nil
	}

	grammar, known := stats.Grammar[instrument]
	if !known || grammar.Chains == 0 {
		return ranked, nil
	}

	out := make([]measured.Match, 0, len(ranked))

	var ahead []string

	for _, match := range ranked {
		model := catalog.ModelID(match.ID)

		// A block the catalog does not hold is kept, as everywhere else here:
		// that is the catalog and the measured library drifting apart, and a
		// shorter chain would hide the drift rather than report it.
		block, held := cat.Block(model)
		if !held || grammar.Models[model] > 0 {
			out = append(out, match)

			continue
		}

		if len(out) == 0 {
			ahead = append(ahead, block.Gear())
		}
	}

	// Nothing a chain holds, which is every modulation block the device has
	// swept. The ranking it arrived with is the only answer there is.
	if len(out) == 0 {
		return ranked, nil
	}

	return out, ahead
}

// playable reports whether a block's subcategory is the instrument in hand.
//
// A positive match is required, so a block Line 6 grouped neither way is
// excluded. That is the strict reading argued for in [reachable]: 23 of the
// amplifiers carry no subcategory, some of them bass models and some not, and
// letting an unplaceable one win a bass build is this tool guessing.
//
// A block the catalog does not hold at all is kept, which is a different case:
// that is the catalog and the measured library drifting apart, and a shorter
// chain would hide the drift rather than report it.
//
// Case-insensitive, because an instrument arrives from a document somebody wrote
// and a subcategory from a file Line 6 wrote.
// Called only where the category is grouped by instrument, so a nil catalog and
// an unstated instrument are the caller's business rather than this one's.
func playable(
	cat *catalog.Catalog,
	id string,
	instrument string,
) bool {
	block, held := cat.Block(catalog.ModelID(id))
	if !held {
		// Measured and not in the catalog, which is the two drifting apart. Kept
		// rather than dropped: refusing a block over that would hide the drift
		// behind a chain that is merely shorter.
		return true
	}

	return strings.EqualFold(block.Subcategory, instrument)
}

// groupedBy is the test for whether a block is for the instrument in hand, or
// nil where these blocks are not grouped by instrument at all.
//
// Asked of the candidates rather than stated, because Line 6 say it two
// different ways and which one applies depends on the category. Amplifiers
// carry a subcategory of "Guitar" or "Bass". Cabinets carry "Single, Dual",
// which counts microphones, and their instrument is a separate mark in the
// app's own catalog. A list written here would be a list to keep in step with
// files Line 6 write.
//
// One block is enough to establish either grouping. A category where any model
// says "Bass" is one where the subcategory means that, and a model in it saying
// nothing is a gap. A category where any model is marked for bass is one where
// the mark is maintained, and an unmarked model in it is for the other
// instrument rather than unplaceable: every cabinet is for one or the other,
// and Line 6 mark the 16 that are for bass.
//
// The subcategory wins where both are present, because it is the grouping the
// strict reading in [reachable] was argued on. Nothing on this device carries
// both.
//
// Without this, a bass build ranked all 133 cabinets and chose a 1x12 Fender
// tweed guitar combo for punk, on 167 Hz against the target's 203. The reading
// was right and the pool was wrong.
func groupedBy(
	cat *catalog.Catalog,
	ranked []measured.Match,
	instrument string,
) func(id string) bool {
	if cat == nil || instrument == "" {
		return nil
	}

	var named, marked bool

	for _, match := range ranked {
		block, held := cat.Block(catalog.ModelID(match.ID))
		if !held {
			continue
		}

		for _, is := range []string{"guitar", "bass"} {
			if strings.EqualFold(block.Subcategory, is) {
				named = true
			}
		}

		if block.Bass {
			marked = true
		}
	}

	switch {
	case named:
		return func(id string) bool {
			return playable(cat, id, instrument)
		}
	case marked:
		wants := strings.EqualFold(instrument, string(tone.InstrumentBass))

		return func(id string) bool {
			block, held := cat.Block(catalog.ModelID(id))
			if !held {
				// Measured and not in the catalog, as in [playable]: the two
				// drifting apart, reported as a block in the chain rather than
				// hidden as a block missing from it.
				return true
			}

			return block.Bass == wants
		}
	}

	return nil
}

// displacedTo is the genre as a target a block can be ranked against.
//
// Not the genre's own figures. Those are measured off finished records and a
// block's are measured off a dry signal pushed through it, and the two do not
// subtract: punk reads 97.1% of its energy low where the dry signal going into
// the pedal holds 90.8% before any block touches it. Asking which block reaches
// 97.1% asks for bottom that is not in the input, every candidate is out of
// range, and the nearest becomes whichever is darkest. That is how a request for
// punk chose an Ampeg B-15NF, a Motown flip-top.
//
// So the genre is read as a displacement and applied to the signal the blocks
// were measured with. Punk sits 0.021 of the energy lower and 9.6Hz brighter
// than the records of players who hold none of it, and the target is the
// baseline shifted by exactly that: 92.9% low at 164.9Hz, which blocks can
// reach. Both sides are then "how far from its own normal", which is the
// comparison [audio.Genre.Terms] already earns a word from.
//
// Shares convert and the centroid does not. A genre holds a share of the energy
// from zero to one; the measured library reports the same figure as a
// percentage.
func displacedTo(
	got audio.Genre,
	baseline measured.Figures,
) measured.Figures {
	// Unrounded, because this is arithmetic rather than a figure anybody
	// reads: `Measured` claims one recording's precision and this is a median
	// over all of a genre's. Three of the eleven lost their displacement to
	// that rounding, and [audio.Across.Figures] is the same middles without
	// it. The `read` map in the two targets above still takes `Measured`,
	// because that one goes into a document.
	at := got.Across.Figures()
	wide := got.Across.Spreads()

	// Which way each word the genre earns points, by figure. `Mine` above
	// `Others` is a word for more of something and below it is a word for
	// less, which is the same comparison the word was earned by.
	toward := map[audio.Figure]float64{}

	for _, term := range got.Terms {
		if term.Mine > term.Others {
			toward[term.Key] = 1
		} else if term.Mine < term.Others {
			toward[term.Key] = -1
		}
	}

	shift := func(key audio.Figure, scale float64) (float64, bool) {
		mine, held := at[string(key)]
		theirs, also := got.Elsewhere[key]

		if !held || !also {
			return 0, false
		}

		// The edge of the genre's own range rather than its middle, on a
		// figure a word points at.
		//
		// The middle is what every genre shares. Totalled over the three band
		// shares, ten of the eleven genres this corpus can aim at displace
		// between 0.2 and 6.4 points from one baseline, where the blocks they
		// are ranked against span 50, so ten of eleven targets are the same
		// point and 9 of the 11 rigs built from them carried one amplifier.
		//
		// A percentile of the genre's own records is still one of its records,
		// the one that sounds most like the word, so this aims at the most
		// mid-forward punk rather than at the average of all punk. It stays a
		// displacement from the records elsewhere, which is the only thing
		// that makes a genre and a block comparable at all, and the reasoning
		// above this function for that is unchanged.
		//
		// A figure no word points at keeps the middle. Nothing says which end
		// of it would be more like the genre.
		if way, pointed := toward[key]; pointed {
			if spread, ranged := wide[string(key)]; ranged {
				if way > 0 {
					mine = spread.High
				} else {
					mine = spread.Low
				}
			}
		}

		// A difference the measurement cannot resolve is not a difference.
		//
		// The floor the rounding used to apply to the figures either side,
		// stated on the difference instead: see [audio.Resolves] and task 273.
		// hard-rock's records sit half a hertz and 0.0008 of a share from the
		// players who hold none of it, which is nothing either figure can
		// claim, and acting on it put a compressor's threshold against a stop.
		if !audio.Resolves(key, mine-theirs) {
			return 0, false
		}

		return scale * (mine - theirs), true
	}

	out := baseline

	// Harmonics is a pointer on a reading, because a sweep taken before the
	// figure existed has a gap rather than a zero. The target needs somewhere
	// to put the shift, and a baseline with no reading of its own has nothing
	// to shift: see [measured.Figures].
	harmonics := 0.0
	if baseline.Harmonics != nil {
		harmonics = *baseline.Harmonics
		out.Harmonics = &harmonics
	}

	for _, want := range []struct {
		key   audio.Figure
		scale float64
		onto  *float64
	}{
		{audio.KeyLow, 100, &out.Low},
		{audio.KeyMid, 100, &out.Mid},
		{audio.KeyHigh, 100, &out.High},
		{audio.KeyCentroid, 1, &out.Centroid},
		// On the same scale as the band shares, because that is what it is: a
		// share of the energy, held from zero to one by the corpus and
		// reported as a percentage by the library. Task 276.
		{audio.KeyHarmonics, 100, &harmonics},
	} {
		by, ok := shift(want.key, want.scale)
		if !ok {
			continue
		}

		*want.onto += by
	}

	return out
}

// beats reports whether the nearest candidate is nearer than the field by more
// than the comparison can resolve.
//
// A ranking always has a first entry and that is not the same as a choice. The
// median is what it is held against rather than the second entry: two
// equalisers may differ while the other six are alike, and what decides
// whether being first meant anything is the field rather than the runner-up.
//
// [measured.Weights.Resolves] is the bar, which is the distance a one-unit
// difference on every weighed figure produces. Across the eleven genres every
// amplifier, cabinet, drive, compressor and reverb clears it by between 2.1
// and 23.9, and ten of the eleven equalisers miss it by between 0.02 and 1.12.
//
// True for a field of one, which is a choice nothing could have gone otherwise.
func beats(
	ranked []measured.Match,
	by measured.Weights,
) bool {
	if len(ranked) < 2 {
		return true
	}

	// Sorted already, by [measured.Library.Nearest], so the middle one is the
	// median without sorting again.
	return ranked[len(ranked)/2].Distance-ranked[0].Distance >= by.Resolves()
}
