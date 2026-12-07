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
	"maps"
	"slices"

	"github.com/retr0h/toneharness/pkg/sdk/audio"
	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/config"
	"github.com/retr0h/toneharness/pkg/sdk/measured"
	"github.com/retr0h/toneharness/pkg/sdk/plan"
	"github.com/retr0h/toneharness/pkg/sdk/rig"
	"github.com/retr0h/toneharness/pkg/sdk/tone"
)

// commonest is the one piece of gear most of these name, counting two
// spellings of one box once.
//
// Players write gear the way they say it, so one box arrives under several
// names: punk's five researched rigs name "Ampeg 8x10" twice and "8x10 Ampeg
// SVT-810AV" twice, which is four players on one cabinet and counted as two on
// each. Task 244 found the same in the amplifiers, where "Ampeg SVT" and
// "Ampeg SVT-II Pro" are one model.
//
// Grouped by whether two names reach any model in common rather than by
// resolving each to one. Resolving picks a representative and the pick is not
// stable across spellings: "Ampeg 8x10" reaches three cabinets and "8x10 Ampeg
// SVT-810AV" reaches two of those three, so taking the first of each counts
// them apart while the catalog says they overlap.
//
// A name the catalog places nowhere is its own group, which is the honest
// failure: nothing here can tell two unplaceable spellings of one box apart.
func commonest(
	cat *catalog.Catalog,
	said []rig.ChainEntry,
	kind catalog.Category,
) (rig.ChainEntry, int, bool) {
	type group struct {
		models map[string]bool
		entry  rig.ChainEntry
		count  int
	}

	var groups []*group

	for _, entry := range said {
		fits := modelsFor(cat, entry.Gear, kind)

		// The first group sharing a model with this name, and the groups are
		// walked in the order the names arrived so a tie keeps the spelling
		// the earliest player used.
		var found *group

		for _, g := range groups {
			for m := range fits {
				if g.models[m] {
					found = g

					break
				}
			}

			if found != nil {
				break
			}
		}

		if found == nil {
			groups = append(groups, &group{models: fits, entry: entry, count: 1})

			continue
		}

		for m := range fits {
			found.models[m] = true
		}

		found.count++
	}

	best := -1
	for i, g := range groups {
		if best < 0 || g.count > groups[best].count {
			best = i
		}
	}

	if best < 0 {
		return rig.ChainEntry{}, 0, false
	}

	return groups[best].entry, groups[best].count, true
}

// chose picks the cabinet's microphone, and nothing else on it.
//
// The biggest untouched lever on this device, measured in task 242: across the
// twelve microphones on one cabinet the centroid moves by a median of 32.7Hz
// where the whole choice of amplifier for punk turned on 14Hz, and the
// harmonics run from 6.6 to 21.4. Eight of the eleven genres arrived on the
// same microphone at the same distance because nothing chose them and a corpus
// median is one answer for everybody, which is what left three of them sharing
// a preset after their amplifier and cabinet were both taken from players who
// really did share them.
//
// **The microphone and nothing else, and the reason is worth keeping.** Letting
// the same reading set the rest of the cabinet sent Distance to its maximum and
// LowCut to 79.9Hz, which on a bass cuts the fundamentals, and left all of them
// reading alike anyway: worse than the median it replaced and no more distinct.
// That is task 255, a band share inside tolerance being invisible while LowCut
// exploits it. `Mic` does not have that failure, because twelve impulse
// responses have no order to run along and the answer is a choice between
// twelve measured sounds rather than a rail.
//
// By displacement rather than by position, which is [measured.Curves.TowardFrom]
// and the same argument the genre figures already rest on: a microphone 11Hz
// brighter than the others on its cabinet answers a genre 20Hz brighter than
// the other genres. Comparing the two directly instead sent every genre to one
// microphone, because a genre is measured off finished records and a cabinet
// off a dry signal and the nearest of those is always the same end.
func chose(
	entry *rig.ChainEntry,
	spec tone.Ask,
	deps Deps,
	notes *Notes,
) {
	if deps.CurvesFor == nil {
		return
	}

	at, ok := target(spec, deps, notes)
	if !ok {
		return
	}

	model := sweptFor(deps, entry.Gear, catalog.CategoryCab)

	// No cabinet named, because this is the cabinet: a reading of it through
	// itself is not a thing, and its microphone is read from its own sweep.
	curves, swept := deps.CurvesFor(model, "")
	if !swept {
		return
	}

	wants := ""
	if spec.Instrument != nil {
		wants = string(*spec.Instrument)
	}

	// The guard [tuned] carries, on the one control a cabinet gets set.
	// Twelve impulse responses of a 4x12 measured with a bass through them
	// say which of them is nearest a bass target, and nothing about that
	// answers the same question for a guitar.
	if err := measured.Describes(curves.PlayedOn(), wants); err != nil {
		*notes = append(*notes, Note{
			About: entry.Gear,
			Said: fmt.Sprintf("its sweep %v, so its microphone is the "+
				"catalog's default rather than chosen for this", err),
		})

		return
	}

	// The displacement the genre was given, which is what the target carries
	// over the library's own baseline. The absolute figure is not comparable
	// with a microphone's.
	asked := DisplacedFrom(at.figures, deps.Measured.Baseline)

	pick, chosen := curves.TowardFrom(
		micControl, asked, measured.SpectralFor(wants))
	if !chosen {
		return
	}

	held := map[string]catalog.Setting{}
	if entry.Controls != nil {
		held = *entry.Controls
	}

	held[micControl] = catalog.Set(catalog.Int(int64(pick)))
	entry.Controls = &held

	*notes = append(*notes, Note{
		About:    entry.Gear,
		Said:     fmt.Sprintf("microphone %.0f of its twelve, by what it moves", pick),
		Honoured: true,
	})
}

// sweptFor is the model to read a sweep from, among those a gear name reaches.
//
// A name reaches several models and only some were swept: "Ampeg 8x10" reaches
// three cabinets, two of them swept, and the third is a pan variant this device
// refuses. So the choice is the swept one, and where more than one was swept
// the one carrying the most controls, which is the microphone'd model rather
// than the plain port of the same box.
//
// That is the model the compiler resolves the same name to, which is what
// makes the values usable: all three cabinets the eleven genres name come back
// with `Mic`, `Distance` and `Position` on them. If it ever picks differently
// the compile says so, naming the control it could not set, rather than
// quietly writing a value nowhere.
//
// Empty where nothing matches or nothing was swept, which [tuned] reads as
// "no sweep for it" and reports.
func sweptFor(
	deps Deps,
	gear string,
	kind catalog.Category,
) catalog.ModelID {
	// No nil guard on CurvesFor: [chose] is the only caller and returns before
	// this where none was offered, so a guard here is a branch nothing can
	// reach and nobody has checked.
	best, most := catalog.ModelID(""), -1

	for id := range modelsFor(deps.Catalog, gear, kind) {
		at := catalog.ModelID(id)

		if _, swept := deps.CurvesFor(at, ""); !swept {
			continue
		}

		held, known := deps.Catalog.Block(at)
		if !known {
			continue
		}

		if n := len(held.Params); n > most {
			best, most = at, n
		}
	}

	return best
}

// modelsFor is every model of one kind a gear name reaches.
//
// The whole set rather than the nearest, because what [commonest] asks is
// whether two names could mean one box and a single answer cannot say that.
// A name the catalog places nowhere answers with itself, so it groups by
// spelling instead of merging with everything.
func modelsFor(
	cat *catalog.Catalog,
	gear string,
	kind catalog.Category,
) map[string]bool {
	out := map[string]bool{}

	if cat == nil {
		return map[string]bool{gear: true}
	}

	// Sorted so a run answers the same way twice. An unsorted walk over the
	// app catalog's duplicate names was a coin flip once already.
	for _, id := range slices.Sorted(maps.Keys(cat.Blocks)) {
		b := cat.Blocks[id]
		if b.Category == kind && b.Matches(gear) {
			out[string(id)] = true
		}
	}

	if len(out) == 0 {
		return map[string]bool{gear: true}
	}

	return out
}

// stompedFor is the effects a genre gets, switched off, tuned rather than
// defaulted.
//
// A genre rig carried an amplifier, a cabinet and whatever the corpus added on
// a statistic, which for every one of the eleven genres this corpus can aim at
// was a compressor and nothing else. No drive, no equaliser, nothing to step
// on. The records a genre is measured from span a range far wider than one
// setting reaches, so this puts the far end of that range under a switch
// instead of throwing it away: punk's records span the mid band from 0.013 to
// 0.237, and an amplifier set to one of those is not the other.
//
// **Switched off, and that is the point.** The chain somebody hears when they
// load the preset is the amplifier and the cabinet, which is the genre's own
// gear at the genre's own settings. What a switch adds is a further, dirtier
// reading of the same genre, and nobody gets surprised by three drives at once.
//
// **Tuned from the sweeps rather than left at the factory default.** Every
// position of every control was measured, so the value that moves a block
// toward the genre is a reading. A block arriving at its defaults is a block
// nobody set, and the defaults are not the genre's: see [measured.Curves.Toward],
// which also states what it cannot do, and task 254.
//
// One of each kind, because two drives chosen the same way against the same
// target are the same block twice. Capped by what the device has switches for,
// from [plan.LimitsFor], since a block past the last switch is a block nobody
// can reach with a foot and the whole reason for it was the foot.
func stompedFor(
	spec tone.Ask,
	setup config.Config,
	deps Deps,
	// chain is what the rig already holds, which by here includes whichever
	// amplifier was named or chosen. See [rankFrom].
	chain []rig.ChainEntry,
	notes *Notes,
) []placed {
	// A genre the corpus can aim at, and nothing else. Every ask carries a
	// genre field, and `nearestTo` falls back to a recording where one is
	// named, so without this a request pointing at a record gained a drive
	// and an equaliser nobody asked for: the rule is about building a genre
	// from what its players did, and a recording is one performance measured
	// exactly.
	if len(spec.Genre) == 0 {
		return nil
	}

	if got, ok := audio.ShippedGenre(spec.Genre[0]); !ok || !got.Usable {
		return nil
	}

	// The kinds worth a switch, in the order a chain holds them. An amplifier
	// and a cabinet are the sound rather than an effect on it, and a
	// compressor on a bass is set once and left, which is why neither is here
	// and why `compile.Assign` leaves both unassigned.
	kinds := []catalog.Category{catalog.CategoryDrive, catalog.CategoryEQ}

	// Capped by what the device has switches for, since a block past the last
	// switch is a block nobody can reach with a foot and the foot was the
	// whole reason for it. Taken off the list up front rather than tested each
	// time round: the smallest device here has three switches and this names
	// two kinds, so a test inside the loop is a branch nothing can reach, and
	// a branch nothing reaches is a branch nobody has checked. Adding a third
	// kind makes the cap bind again and this keeps working.
	held := plan.LimitsFor(deps.Catalog.Device).Switches
	kinds = kinds[:min(len(kinds), max(held, 0))]

	out := []placed(nil)

	for _, kind := range kinds {
		entry, model, ok := nearestTo(
			spec, setup, deps, kind, chain, notes)
		if !ok {
			continue
		}

		// Off, whatever the catalog or the corpus would have said.
		off := false
		entry.Enabled = &off

		tuned(&entry, model, spec, deps, notes)

		out = append(out, placed{entry: entry})
	}

	return out
}

// alsoSaid adds a sentence to the measured evidence a block already carries.
//
// Onto the audio evidence rather than a second entry, because this qualifies
// what that one said rather than standing beside it as another reason. Nothing
// is added where there is nothing to qualify.
func alsoSaid(
	entry *rig.ChainEntry,
	sentence string,
) {
	if entry.Evidence == nil {
		return
	}

	held := *entry.Evidence

	for i := range held {
		if held[i].Kind != tone.EvidenceAudio || held[i].Note == nil {
			continue
		}

		said := *held[i].Note + " " + sentence
		held[i].Note = &said

		return
	}
}

// tuned sets a block's controls from its sweep rather than leaving the
// catalog's defaults on it.
//
// A block nobody named arrived at whatever the model ships with, which is a
// value nobody chose for this chain and in most cases not the one the genre
// wants. Every position of every control on 179 of this device's blocks was
// measured, so the value that moves a block toward what is being aimed at is
// a reading.
//
// Silent where there is no sweep for the block, where no sweeps were offered
// at all, or where a control's whole range moved every weighed figure less
// than that figure's own noise. In each case the defaults stand, and the note
// says which happened rather than leaving somebody to wonder why a block
// arrived untouched.
func tuned(
	entry *rig.ChainEntry,
	model catalog.ModelID,
	spec tone.Ask,
	deps Deps,
	notes *Notes,
) {
	if deps.CurvesFor == nil {
		return
	}

	at, ok := target(spec, deps, notes)
	if !ok {
		return
	}

	// No cabinet named, and that is right here rather than a gap. Every block
	// this tunes is an effect being added to a chain, never the chain's own
	// amplifier, and `Curves.Toward` only refuses an isolated reading of an
	// amplifier. The amplifier's own controls are set in `compile.aimed`,
	// which does name the cabinet: task 271.
	curves, swept := deps.CurvesFor(model, "")
	if !swept {
		*notes = append(*notes, Note{
			About: entry.Gear,
			Said: "no sweep for it, so its controls are the catalog's defaults " +
				"rather than set for this",
		})

		return
	}

	wants := ""
	if spec.Instrument != nil {
		wants = string(*spec.Instrument)
	}

	// And only where the sweep was taken on the instrument this is for. Task
	// 290: the field has been on a reading since 2026-09-29 and nothing on
	// this path read it, so every committed sweep saying `bass` was available
	// to set a guitar block's controls.
	if err := measured.Describes(curves.PlayedOn(), wants); err != nil {
		*notes = append(*notes, Note{
			About: entry.Gear,
			Said: fmt.Sprintf("its sweep %v, so its controls are the catalog's "+
				"defaults rather than set for this", err),
		})

		return
	}

	// The displacement the target was given, for the reason [chose] states
	// beside the same call: [measured.Curves.Toward] reads its target as a
	// lean, and an absolute figure is not comparable with a control's own
	// deviation. This was the one of the four callers that passed the
	// position, and a band share and a centroid in hertz are both positive
	// whatever a genre's records say, so every weighed axis read as "more",
	// and every control it set went to whichever end delivered more.
	asked := DisplacedFrom(at.figures, deps.Measured.Baseline)

	weigh := measured.SpectralFor(wants)

	if !asked.Asks(weigh) {
		// Nothing was asked of it, which is not the same as nothing on it
		// reaching. hard-rock displaces both of the figures a bass is weighed
		// on by zero, so there is no lean to answer and the block's own sweep
		// has nothing to say about it.
		*notes = append(*notes, Note{
			About: entry.Gear,
			Said: fmt.Sprintf(
				"%s displaces nothing a %s is weighed on, so its controls are "+
					"the catalog's defaults rather than set for this",
				at.named, wants),
		})

		alsoSaid(entry, fmt.Sprintf(
			"Its controls were not moved: %s displaces none of the figures a "+
				"%s is weighed on, so there was nothing to aim them at.",
			at.named, wants))

		return
	}

	toward := curves.Toward(asked, weigh)

	if len(toward) == 0 {
		// Said rather than left quiet, because a block at the catalog's
		// defaults is a block nobody chose the settings of and the document
		// cannot tell that from one that was aimed.
		//
		// Two things land here. A sweep whose controls cannot reach what is
		// being asked: punk sits 126Hz and 21.7 points of midrange from the
		// other genres, and the MAXON SD9's Tone dial moves the midrange by
		// 2.0 points across the positions that leave the block at working
		// level. And a target with no displacement to ask for at all.
		*notes = append(*notes, Note{
			About: entry.Gear,
			Said: "no control of it reaches what was asked, so its controls " +
				"are the catalog's defaults rather than set for this",
		})

		// And on the block, because the evidence [aim.because] wrote says the
		// words a target earns are "what moves the controls off the medians
		// this instrument's presets sit at". They did not move here, and a
		// document claiming they did is the one thing this evidence exists to
		// prevent.
		alsoSaid(entry, "Its controls were not moved: none of them reaches "+
			"what that asks for, so they are the catalog's defaults.")

		return
	}

	held := map[string]catalog.Setting{}
	if entry.Controls != nil {
		held = *entry.Controls
	}

	// The block's own controls, for the ranges a written value is rounded
	// against. Absent for a model the catalog does not carry, which is the
	// catalog and the sweeps drifting apart: the value goes down unrounded
	// rather than not at all, because a figure nobody can place is still the
	// reading that was taken.
	ranges := map[string]catalog.Param{}
	if deps.Catalog != nil {
		if blk, carries := deps.Catalog.Block(model); carries {
			ranges = blk.Params
		}
	}

	for name, at := range toward {
		// In the control's own kind. A sweep records it, and writing a float
		// where the contract wants a boolean is refused: the Kinky Boost's
		// `Bright` is a boolean and a preset carrying 1.0 on it would not
		// load, which is how four of the eleven genres failed to compile.
		switch at.Kind {
		case "bool":
			held[name] = catalog.Set(catalog.Bool(at.Value != 0))
		case "int":
			held[name] = catalog.Set(catalog.Int(int64(at.Value)))
		default:
			// To the precision the control carries, which is the other half
			// of task 275. This wrote a swept position straight down, and it
			// came out clean only because the positions a sweep records are
			// clean: a position interpolated between two readings is not, and
			// `compile.set` has rounded for the same reason since task 270.
			held[name] = catalog.Set(catalog.Float(
				catalog.Rounded(at.Value, ranges[name])))
		}
	}

	entry.Controls = &held

	*notes = append(*notes, Note{
		About:    entry.Gear,
		Said:     fmt.Sprintf("%d of its controls set from its sweep", len(toward)),
		Honoured: true,
	})
}

// because is the evidence for choosing one block, which is the reasoning the
// ranking already did written where the document keeps it.
//
// Assembled from both halves and neither alone: this value knows what was aimed
// at and [nearestTo] knows what came nearest, so the sentence is built where the
// second half arrives.
// plural is what several blocks of one kind are called, as a sentence says it.
//
// The sentence said "amplifiers" whatever the block was, which was true while
// only an amplifier was chosen by measurement. A genre rig now carries a drive
// and an equaliser picked the same way, and both arrived claiming to be the
// closest of the 57 and the 8 bass amplifiers this device models.
//
// Every category the catalog distinguishes is named now. The five that were
// not read as "the closest of the 14 bass reverb this device models", and a
// kind nobody adds yet still earns its word the day something does: a rig gets
// whichever kind its records ask for since task 274, so which categories reach
// this sentence is no longer a short list anybody can keep in their head.
//
// Utility and other are left out on purpose. Nothing chooses one by
// measurement, because nobody picks plumbing for how it sounds.
func plural(
	kind catalog.Category,
) string {
	switch kind {
	case catalog.CategoryAmp:
		return "amplifiers"
	case catalog.CategoryCab:
		return "cabinets"
	case catalog.CategoryDrive:
		return "drives"
	case catalog.CategoryEQ:
		return "equalisers"
	case catalog.CategoryComp:
		return "compressors"
	case catalog.CategoryReverb:
		return "reverbs"
	case catalog.CategoryDelay:
		return "delays"
	case catalog.CategoryFilter:
		return "filters"
	case catalog.CategoryMod:
		return "modulations"
	case catalog.CategoryWah:
		return "wahs"
	case catalog.CategoryPitch:
		return "pitch blocks"
	case catalog.CategoryGate:
		return "gates"
	}

	return string(kind)
}
