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

// Package translate turns what somebody asked for into what a device can be
// told.
//
// The layer between what a person writes and what the compiler reads. An ask
// says what they want and a Setup says what they have, both in words anybody
// would use; the rig says exactly which models go where, and is meant to be read
// by the compiler rather than by a person.
//
//	ask + Setup        what we mean, and what we have
//	      ↓            this package
//	rig                exact, resolved, deterministic, shareable
//	      ↓            pkg/sdk/internal/compile
//	.hlx               what the pedal eats
//
// The split earns itself at the second step. The rig is the half worth sharing,
// because two people compiling the same one get the same preset, and the ask is
// not: "punk, a bit darker" resolves against a corpus and a library of
// measurements that both move. Both are written down, in one document.
//
// Nothing here guesses quietly. Every choice this makes, and every part of
// the ask it could not honour, comes back in the notes.
package translate

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/retr0h/toneharness/pkg/sdk/audio"
	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/config"
	"github.com/retr0h/toneharness/pkg/sdk/corpus"
	"github.com/retr0h/toneharness/pkg/sdk/internal/slug"
	"github.com/retr0h/toneharness/pkg/sdk/measured"
	"github.com/retr0h/toneharness/pkg/sdk/rig"
	"github.com/retr0h/toneharness/pkg/sdk/tone"
)

// Deps is what translating needs to know about the world.
type Deps struct {
	// Catalog is what the device can do.
	Catalog *catalog.Catalog
	// Measured is every block on that device, measured alone. It is what
	// answers "which of these sounds most like the target", which no amount
	// of reasoning about names can.
	Measured measured.Library
	// UnknownWords reports the words an ask uses that the vocabulary does not
	// carry, with the nearest it does.
	//
	// Handed in rather than called, because the vocabulary belongs to the
	// compiler and the compiler runs after this: the pipeline at the top of
	// this file is ask to translate to rig to compile, and importing
	// downhill would invert it. Nil means nothing checks, which is what a
	// caller that only wants a chain resolved gets.
	UnknownWords func(words []string) []UnknownWord
	// RigNamed is the curated rig for a player, band or sound somebody named,
	// and whether there is one.
	//
	// Handed in for the reason UnknownWords is: a rig store reads a directory
	// and the shipped knowledge, and translate sits upstream of both. Nil means
	// nothing is looked up, so an ask naming a player resolves nothing, which is
	// what a caller wanting only its own gear resolved gets.
	RigNamed func(name string) (rig.Spec, bool)
	// Corpus is what strangers' presets do, which answers a different
	// question from Measured: not "which block sounds like this" but "which
	// block do players of this instrument actually carry". It is what fills a
	// switch no measured word can ask for. Nil means nothing is offered.
	Corpus *corpus.Stats
	// CurvesFor is what every control of one block does, measured, and
	// whether that block has been swept.
	//
	// Handed in for the reason RigNamed is: the sweeps are a directory of
	// readings and translate sits upstream of whatever reads it. Nil means
	// nothing is looked up, and a block added to a chain then arrives at the
	// catalog's defaults, which is what every added block used to do.
	CurvesFor func(model, with catalog.ModelID) (measured.Curves, bool)
	// InFrontOf is the library of blocks measured with one named block behind
	// them, and whether anything has measured that pair.
	//
	// Task 288. Every reading in `Measured` was taken with one block in the
	// chain and nothing else, and a drive's whole job is how it hits the stage
	// behind it: a Metal Zone into an already-driven SVT is not the sum of two
	// fingerprints. Measured both ways against the same settled rig, every one
	// of the eleven genres chose a different drive, and eight of them traded a
	// clean boost for a Darkglass B7K Ultra.
	//
	// Kept apart from `Measured` rather than merged into it, because
	// `measured.BuiltIn` refuses a library that says `isolated: false` and
	// that refusal is right: these figures describe the pair, and ranking one
	// against the other's target is what `Library.Rig` exists to prevent.
	//
	// Nil means nothing is looked up and the isolated ranking stands, which is
	// what a release gets: the pair libraries are a directory of readings
	// rather than something embedded, the same as the control sweeps.
	InFrontOf func(after catalog.ModelID) (measured.Library, bool)
}

// UnknownWord is a word somebody used that nothing defines, and the nearest
// one that is defined.
type UnknownWord struct {
	// Term is what they wrote.
	Term string
	// Near are the words the vocabulary does carry that look close, which may
	// be none.
	Near []string
}

// Note is one thing the translation did, or could not do.
//
// Kept and reported rather than folded into the answer, because a rig that
// silently substituted an amplifier reads exactly like one that was asked
// for it.
type Note struct {
	// About is the part of the ask this concerns.
	About string
	// Said is what happened, in a sentence.
	Said string
	// Honoured is false when the ask could not be met.
	Honoured bool
}

// Notes is everything a translation has to say for itself.
type Notes []Note

// Unmet is the notes describing what could not be done.
func (n Notes) Unmet() Notes {
	out := make(Notes, 0, len(n))

	for _, note := range n {
		if !note.Honoured {
			out = append(out, note)
		}
	}

	return out
}

// Translate turns a request and a setup into a rig.
//
// Deterministic given the same catalog, the same measurements, the same ask and
// the same Setup. That is what makes the rig worth sharing where the ask is not:
// the ask resolves against things that move, and the answer does not.
func Translate(
	spec tone.Ask,
	setup config.Config,
	deps Deps,
) (rig.Spec, Notes, error) {
	var notes Notes

	if err := agrees(setup, deps, &notes); err != nil {
		return rig.Spec{}, notes, err
	}

	out := rig.Spec{
		Instrument: instrumentFor(spec, setup, &notes),
	}

	// The words are not copied onto the rig, and that is the point of the
	// split. How it should sound is what somebody asked for, so it stays on
	// the ask; the rig says which gear answered. Nothing is lost by leaving
	// them behind, because whoever wants them is holding the ask that has
	// them: they reach the compiler as a compile.Intent beside the rig, which
	// is the one place a word can be turned into a knob position, because it
	// is the only place the resolved chain exists.
	strung(spec, setup, &notes)

	chain, err := chainFor(spec, setup, deps, &notes)

	// Said rather than silently dropped, and said even when there is no chain.
	// A request carrying a genre or a player this cannot resolve is a request
	// half answered, and the half that was not is the part somebody needs to
	// know about. Returning before this was why a refusal arrived with nothing
	// but the refusal: every note explaining it was written after the early
	// return.
	//
	// Told which names the chain already answered, because a player whose rig
	// was found is resolved, and reporting both would say two contradictory
	// things about one name in one table.
	unresolved(spec, answeredBy(notes), &notes)
	unknownWords(spec, deps, &notes)

	if err != nil {
		return rig.Spec{}, notes, err
	}

	out.Chain = chain

	// After the chain, because it is about what ended up in it.
	speakers(setup, chain, &notes)

	if err := rig.Validate(out); err != nil {
		return rig.Spec{}, notes, err
	}

	return out, notes, nil
}

// speakers counts the speakers in the path when the setup says where the pedal
// goes, and says how many there are.
//
// Honoured, always: nothing is changed and nothing is refused. A cabinet block
// is how a chain is made to sound like a recorded rig, so somebody chasing a
// record through their own amplifier wants both and is right to. Somebody who
// wants their amplifier to be the sound wants one. The difference is taste and
// this is not the place it gets decided.
//
// What is said is the count, which is arithmetic on two things the person
// stated: a cabinet block simulates a speaker, an amplifier has one, and
// `amp-return` reaches that speaker past the amplifier's own preamp while
// `amp-front` does not. No claim is made about what two sounds like, because
// nothing here has measured an amplifier in anybody's room.
func speakers(
	setup config.Config,
	chain []rig.ChainEntry,
	notes *Notes,
) {
	if setup.PlaysInto == nil {
		return
	}

	into := *setup.PlaysInto
	if into != config.AmpFront && into != config.AmpReturn {
		return
	}

	cabs := 0

	for _, held := range chain {
		if held.Role == rig.RoleCab {
			cabs++
		}
	}

	if cabs == 0 {
		return
	}

	held := "a cabinet block"
	if cabs > 1 {
		held = fmt.Sprintf("%d cabinet blocks", cabs)
	}

	*notes = append(*notes, Note{
		About: "plays_into",
		Said: fmt.Sprintf(
			"the chain holds %s and the setup plays into an amplifier, which "+
				"has a speaker of its own. Nothing was changed: a cabinet "+
				"block is how a chain is made to sound like the record it "+
				"came from, and whether that is wanted through an amplifier "+
				"is taste rather than a rule", held),
		Honoured: true,
	})
}

// unknownWords says which of an ask's words nothing can aim at.
//
// The contract has always promised this — "a word that reaches no control
// cannot be aimed at and saying so is better than accepting it and quietly
// doing nothing" — and nothing did it. compile.CheckWords existed, worked, and
// was reached only by `presets make`, which is a later step: a `tone build`
// took an ask saying `sparkly`, resolved the chain, reported every other thing
// it did, and never mentioned the word at all.
//
// Not honoured, because the word did not reach a control. It is not fatal
// either: the rest of the ask still resolves, and refusing a whole request
// over one adjective would throw away the record and the gear beside it.
//
// The near words are offered rather than chosen between. `sparkly` is probably
// `bright`, and probably is not a rig somebody asked for: a guess that lands
// wrong aims the answer somewhere they cannot see. The gear resolver says
// "that name fits 4 models" for the same reason.
func unknownWords(
	spec tone.Ask,
	deps Deps,
	notes *Notes,
) {
	if deps.UnknownWords == nil || spec.Words == nil {
		return
	}

	said := make([]string, 0, len(*spec.Words))
	for _, word := range *spec.Words {
		said = append(said, word.Term)
	}

	for _, got := range deps.UnknownWords(said) {
		near := ""
		if len(got.Near) > 0 {
			near = ". Did you mean " + strings.Join(got.Near, ", ") + "?"
		}

		*notes = append(*notes, Note{
			About: got.Term,
			Said: fmt.Sprintf(
				"no control is moved by that word, so nothing aimed at it%s",
				near),
		})
	}
}

// agrees holds the measurements to the device somebody says they have.
//
// A setup naming no device is taken at its word rather than refused: somebody
// asking what a record sounds like has not necessarily said what they own,
// and the measurements name the device they came from.
func agrees(
	setup config.Config,
	deps Deps,
	notes *Notes,
) error {
	if setup.Device == nil || setup.Device.Model == "" {
		*notes = append(*notes, Note{
			About:    "device",
			Said:     fmt.Sprintf("the setup names none, so this is for %s", deps.Measured.Device),
			Honoured: true,
		})

		return nil
	}

	want := strings.ToLower(setup.Device.Model)
	had := strings.ToLower(deps.Measured.Device)

	if want == had {
		return nil
	}

	*notes = append(*notes, Note{
		About: setup.Device.Model,
		Said: fmt.Sprintf(
			"every block was measured on %s, so nothing here can say which "+
				"of a %s's blocks is closest to anything",
			deps.Measured.Device, setup.Device.Model),
	})

	return &WrongDeviceError{
		Measured: deps.Measured.Device,
		Setup:    setup.Device.Model,
	}
}

// strung reports a request made on one set of strings and held on another.
//
// Reported rather than corrected for, which is #128's answer and the honest
// one. Flatwounds against roundwounds is a larger difference than most pedals
// make, and nothing here has measured what it does to the figures: an amplifier
// chosen by measuring a record played on flats is chosen against a spectrum
// nobody is going to reproduce on rounds. Applying a correction for it now
// would be inventing a number, which is the guessing this project removed.
//
// So the mismatch travels in the notes. Somebody reading that knows why the rig
// may sit wrong, and knows it was noticed rather than missed.
func strung(
	spec tone.Ask,
	setup config.Config,
	notes *Notes,
) {
	made := stringsOf(spec)
	held := heldStrings(setup)

	if made == "" || held == "" || made == held || made == "unknown" || held == "unknown" {
		return
	}

	*notes = append(*notes, Note{
		About: "strings",
		Said: fmt.Sprintf(
			"the record was played on %s and the setup holds %s, which is a "+
				"larger difference than most pedals make. Nothing here has "+
				"measured what it does, so no correction was applied",
			made, held),
	})
}

// stringsOf is what the request says the record was played on.
func stringsOf(
	spec tone.Ask,
) string {
	if spec.Played == nil {
		return ""
	}

	for _, played := range *spec.Played {
		if played.Strings != nil && *played.Strings != "" {
			return string(*played.Strings)
		}
	}

	return ""
}

// heldStrings is what the setup says is on the instrument being played.
//
// The default instrument where one is marked, the first otherwise, which is the
// same instrument instrumentFor picks. Two answers about one instrument would be
// worse than none.
func heldStrings(
	setup config.Config,
) string {
	if setup.Instruments == nil {
		return ""
	}

	for _, held := range *setup.Instruments {
		if held.Default != nil && *held.Default && held.Strings != nil {
			return string(*held.Strings)
		}
	}

	if len(*setup.Instruments) > 0 {
		if first := (*setup.Instruments)[0]; first.Strings != nil {
			return string(*first.Strings)
		}
	}

	return ""
}

// chainFor is the signal path a request asks for.
func chainFor(
	spec tone.Ask,
	setup config.Config,
	deps Deps,
	notes *Notes,
) ([]rig.ChainEntry, error) {
	named, err := namedGear(spec, deps, notes)
	if err != nil {
		return nil, err
	}

	// What the chain is for, for the two evidence tiers below to refuse gear
	// from the other instrument. Notes are discarded because [Translate] has
	// already said whatever there was to say about it, once, where the rig's
	// own instrument was decided. Saying it twice in one report would read as
	// two findings.
	quiet := Notes{}
	wants := instrumentFor(spec, setup, &quiet)

	// An amplifier is the one block a chain cannot do without, and there are
	// two ways to arrive at one. A player somebody named has a rig if anybody
	// researched them, and that rig is what they actually played with a source
	// on every piece of it: better evidence than any measurement, so it is
	// tried first. Failing that, and given something to aim at, the
	// measurements pick the closest.
	if !holds(named, rig.RoleAmp) {
		if from, ok := likeTheirRig(spec, wants, deps, notes); ok {
			named = append(from, named...)
		}
	}

	// And a genre is the same evidence one step wider. Its players each have a
	// researched rig, so what the genre used is what most of them used, which
	// is a fact about the records rather than a figure fitted to them.
	//
	// Above measurement for the reason a named player's rig is: 9 of the 11
	// genres this corpus can aim at were given a MESA/Boogie Bass 400+ by
	// ranking blocks against their figures, and four of punk's seven players
	// resolve to an Ampeg SVT into an 8x10. Improving the figures does not fix
	// that. Aiming punk at the edge of its own range rather than its middle
	// moved its amplifier from the Ampeg its players used to a Pearce BC-1
	// preamp, which is a better fit to a number and a worse answer.
	if !holds(named, rig.RoleAmp) {
		if from, ok := likeTheirGenre(spec, wants, deps, notes); ok {
			named = append(from, named...)
		}
	}

	if !holds(named, rig.RoleAmp) {
		// Nothing to rank behind, because this is the amplifier. `rankFrom`
		// refuses an amp a pair reading either way, and passing the chain
		// would only read as though it might not.
		if amp, _, ok := nearestTo(
			spec, setup, deps, "amp", nil, notes); ok {
			named = append([]placed{{entry: amp}}, named...)
		}
	}

	// And what a foot reaches for. A genre's records cover a range no single
	// setting reaches, so the range goes to somebody's feet rather than being
	// averaged into one point: the blocks that carry the chain further into
	// the genre arrive switched off, each on its own switch, and the base
	// sound is the amplifier until one is stepped on.
	//
	// A genre only, and from a list of kinds rather than from what its records
	// ask for. [Stompable] is the other half, which `presets.Make` calls with
	// the document's own identifier: it reaches an artist rig, whose chain is
	// authored and never passes through here, and it reads the kinds off the
	// words a target earns. Both run, and the second adds only what the first
	// did not: see stomp.go.
	named = append(named, stompedFor(
		spec, setup, deps, entriesOf(named), notes)...)

	if len(named) == 0 {
		return nil, ErrNothingToBuildFrom
	}

	// In signal order rather than the order they were typed, because listing
	// gear is not stating a signal path: a compressor belongs in front of the
	// amplifier whichever way round somebody wrote them.
	//
	// Except where the request said otherwise. `after: amp` puts a drive
	// behind the amplifier, which is a known way to use one rather than a
	// mistake, and stable sorting keeps two blocks asked behind the same role
	// in the order they were asked for.
	sort.SliceStable(named, func(i, j int) bool {
		return placeOf(named[i]) < placeOf(named[j])
	})

	out := make([]rig.ChainEntry, 0, len(named))
	for _, at := range named {
		out = append(out, at.entry)
	}

	return out, nil
}

// placeOf is where in the signal path one block sits.
//
// A half past the role it was asked to sit behind, which lands it after that
// role and before the next without needing to know what else is in the chain.
// A request cannot count positions: it does not know the compiler will add a
// cabinet, so "after the amp" survives that and "position 4" does not.
func placeOf(
	at placed,
) float64 {
	if at.after != nil {
		return float64(order(*at.after)) + 0.5
	}

	return float64(order(at.entry.Role))
}

// micControl is what the catalog calls a cabinet's microphone.
const micControl = "Mic"

// placed is one block and where in the chain it goes.
//
// The request's own wish rather than the role's ordinary place, for the entries
// that asked. Kept beside the entry rather than on it, because a rig's chain is
// already in order by the time it is written and carrying the reason would be
// carrying the question into the answer.
type placed struct {
	entry rig.ChainEntry
	// after is the role this was asked to sit behind, where one was named.
	after *rig.Role
}

// namedGear is the blocks a request asked for by name.
func namedGear(
	spec tone.Ask,
	deps Deps,
	notes *Notes,
) ([]placed, error) {
	if spec.Gear == nil {
		return nil, nil
	}

	out := make([]placed, 0, len(*spec.Gear))

	for _, want := range *spec.Gear {
		role := rig.RoleOther
		if want.Role != nil {
			role = rig.Role(*want.Role)
		}

		block, matched := lookup(deps.Catalog, want.Gear, role)
		found := block.ID != ""

		if !found {
			why := "the device has nothing by that name"
			if len(matched) > 1 {
				why = fmt.Sprintf("that name fits %d of the device's models: %s",
					len(matched), names(matched))
			}

			// Refuse rather than substitute is what insist means, and it is
			// what somebody says when the gear is the point rather than the
			// sound.
			if want.Insist != nil && *want.Insist {
				*notes = append(*notes, Note{
					About: want.Gear,
					Said:  why + ", and the request insisted on it",
				})

				return nil, &InsistedError{Gear: want.Gear, Why: why}
			}

			*notes = append(*notes, Note{
				About: want.Gear,
				Said:  why + ", so the compiler will take the nearest it models",
			})
		}

		entry := rig.ChainEntry{Role: role, Gear: want.Gear}

		if found {
			// Said rather than written into the entry. Which model a name
			// resolves to is the plan's answer, and a rig that carried one
			// would be answering it twice.
			said := fmt.Sprintf("resolved to %s", block.ID)

			// And said when the name fitted more than one exactly, because
			// "resolved to X" on its own reads as the only answer when it was
			// one of several. A 1x15 Ampeg B-15 is three models, two of them
			// carrying a microphone list and one not, and which a chain gets
			// decides whether its most powerful control exists at all.
			if len(matched) > 1 {
				said = fmt.Sprintf("%s, and that name fits %d exactly: %s",
					said, len(matched), names(matched))
			}

			*notes = append(*notes, Note{
				About:    want.Gear,
				Said:     said,
				Honoured: true,
			})
		}

		at := placed{entry: entry}

		if want.After != nil {
			behind := rig.Role(*want.After)
			at.after = &behind

			*notes = append(*notes, Note{
				About:    want.Gear,
				Said:     fmt.Sprintf("asked to sit behind the %s", behind),
				Honoured: true,
			})
		}

		out = append(out, at)
	}

	return out, nil
}

// nearestTo picks the block of a category whose measurements sit closest to
// what the request is aiming at.
//
// Only where the request carries something measurable. A recording is the
// case that works today: it is measured through the same figures every block
// was, so the comparison is between two of the same kind of thing.
func nearestTo(
	spec tone.Ask,
	setup config.Config,
	deps Deps,
	category catalog.Category,
	// chain is what the rig already holds. See [rankFrom].
	chain []rig.ChainEntry,
	notes *Notes,
) (rig.ChainEntry, catalog.ModelID, bool) {
	at, ok := target(spec, deps, notes)
	if !ok {
		return rig.ChainEntry{}, "", false
	}

	return nearestOf(at, spec, setup, deps, category, chain, notes)
}

// entriesOf is the chain entries of what has been placed so far.
//
// So that what is already in the chain can be read for the amplifier a pair
// reading may have been taken behind, without the caller unpacking `placed`
// at each site.
func entriesOf(
	placed []placed,
) []rig.ChainEntry {
	out := make([]rig.ChainEntry, 0, len(placed))
	for _, one := range placed {
		out = append(out, one.entry)
	}

	return out
}

// nearestOf is [nearestTo] with the target already in hand.
//
// Split out because a target arrives two ways. An ask says what to aim at, and
// a document's own identifier says whose records it is for, which is the route
// [Stompable] takes and the one task 268 established: a rig for somebody
// aiming at their own records is not circular, and the identifier is what
// reaches it without reading `subject` as a target here.
func nearestOf(
	at aim,
	spec tone.Ask,
	setup config.Config,
	deps Deps,
	category catalog.Category,
	// chain is what the rig already holds, read for an amplifier a pair
	// reading may have been taken behind. See [rankFrom].
	chain []rig.ChainEntry,
	notes *Notes,
) (rig.ChainEntry, catalog.ModelID, bool) {
	want, from := at.figures, at.named

	// The instrument the chain is for. The ask where it says, and otherwise
	// whatever instrumentFor settled on for the rig being written, so the
	// ranking draws from the same half of the catalog the rig claims to be for
	// rather than from a second answer that could disagree with it.
	//
	// Notes are discarded here because instrumentFor has already said whatever
	// it has to say about the Setup, once, where the rig's own instrument was
	// decided. Saying it twice in one report would read as two findings.
	wants := ""
	if spec.Instrument != nil {
		wants = string(*spec.Instrument)
	}

	if wants == "" {
		quiet := Notes{}
		wants = string(instrumentFor(spec, setup, &quiet))
	}

	// The pair reading where the chain holds an amplifier one was taken
	// behind, and the isolated library otherwise.
	lib, inChain := rankFrom(chain, deps, category, wants)

	// Re-aimed at the pair library's own empty loop, because a target is a
	// displacement from a baseline and each library carries its own. They
	// agree to a hundredth of a decibel on the rig these were taken on, and
	// leaning on that rather than saying it is how figures from two rigs come
	// to be compared.
	if inChain {
		if got, ok := AimAtGenre(from, lib.Baseline, wants); ok {
			want = got
		}

		*notes = append(*notes, Note{
			About: string(category),
			Said: fmt.Sprintf(
				"ranked against readings taken in front of %s rather than "+
					"readings of a block on its own", lib.After),
			Honoured: true,
		})
	}

	kept, refused := asPlayed(deps.Catalog, reachable(
		lib.Nearest(category, want, measured.SpectralFor(wants)),
		setup, deps.Catalog, wants))

	for _, gear := range refused {
		*notes = append(*notes, Note{
			About: string(category),
			Said: fmt.Sprintf(
				"%s read nearest and was refused: it changes the notes rather "+
					"than the tone", gear),
			Honoured: true,
		})
	}

	kept, unused := asHeld(deps.Catalog, deps.Corpus, wants, kept)

	for _, gear := range unused {
		*notes = append(*notes, Note{
			About: string(category),
			Said: fmt.Sprintf(
				"%s read nearest and was refused: not one measured %s chain "+
					"holds one, so nothing says a player reaches for it",
				gear, wants),
			Honoured: true,
		})
	}

	ranked := wanted(deps.Catalog, kept)
	if len(ranked) == 0 {
		*notes = append(*notes, Note{
			About: string(category),
			Said:  "nothing of that kind has been measured, so none could be chosen",
		})

		return rig.ChainEntry{}, "", false
	}

	best := ranked[0]
	gear := named(deps.Catalog, best)

	// Whether being nearest meant anything.
	//
	// `Nearest` always answers and answering is not choosing. Of the eight
	// equalisers this device models for a bass, punk's nearest sits 24.49
	// from its target and the median of the eight sits 24.51: two hundredths
	// of a distance, where a hundredth of a share of the midrange is worth
	// one. Ten of the eleven genres are in that state on their equaliser and
	// not one is on anything else, where the nearest beats the median by
	// between 2.1 and 23.9. Task 267.
	alike := !beats(ranked, measured.SpectralFor(wants))

	said := fmt.Sprintf(
		"%s is the closest of %d measured to %s, %.0f Hz against %.0f",
		gear, len(ranked), from, best.Centroid, want.Centroid)
	if alike {
		said = fmt.Sprintf(
			"none of the %d %s this device models is measurably nearer %s "+
				"than the others, so %s is the first of them rather than a "+
				"choice", len(ranked), plural(category), from, gear)
	}

	*notes = append(*notes, Note{
		About:    string(category),
		Said:     said,
		Honoured: true,
	})

	// Why this block, written onto the block itself rather than only into the
	// report. The report is read once by whoever ran the build; the document is
	// what everybody downstream has, and a measured choice with nothing behind
	// it reads exactly like a claim somebody made up.
	//
	// It was hand-written before, on every genre rig in the marketplace, and
	// rebuilding them dropped all eleven at once. Nothing but
	// TestEveryShippedGearClaimHasASource said so.
	held := at.because(gear, len(ranked), best.Centroid, wants, category, alike)

	// A measurement off a finished record carries whatever microphone was in
	// front of whatever cabinet, and this block was picked to sit near that
	// figure rather than to reproduce the room. Low confidence because nobody
	// is known to have played it: it is the nearest of what the device models.
	down, weak := tone.CaptureDirect, tone.ConfidenceLow

	return rig.ChainEntry{
		Role:       rig.Role(category),
		Gear:       gear,
		Evidence:   &[]tone.Evidence{held},
		Capture:    &down,
		Confidence: &weak,
	}, catalog.ModelID(best.ID), true
}

// reachable is the blocks somebody could actually play.
//
// An impulse response block carries an index rather than any audio: what is
// in that slot is whatever its owner put there, so a chain naming slot 82
// sounds like one thing on the device it was built on and like something else
// on anybody else's. Choosing one for somebody who has loaded nothing picks a
// block that will be silent.
//
// A setup saying which impulse responses it holds unlocks them again.
//
// And blocks for the other instrument, which is the filter Subcategory's own
// documentation has always claimed: "It decides which half of the catalog a
// request is allowed to draw from." Nothing read it. A bass build ranked all 224
// amplifiers, 173 of them guitar models, and picked whichever sat nearest by
// spectrum: a request for punk on bass chose a Dr Z Interstate Zed, and one
// aimed at a dry bass recording chose a Fender Super Reverb. Twenty-seven of the
// amplifiers are bass models and the Ampeg SVT is among them.
//
// A positive match is required where the category splits by instrument at all,
// and that qualification is the whole of it. Amplifiers are grouped "Guitar" and
// "Bass"; cabinets are grouped "Single, Dual", by how many microphones they
// offer. Requiring a match everywhere excluded every cabinet on this device,
// because none of them claims to be for an instrument.
//
// Where a category does split, the match is strict. Twenty-three amplifiers carry
// no subcategory at all and nothing else in Line 6's data places them: their
// paired cabinets are grouped by microphone count too. Some are bass models and
// some are not, so an unmarked one is a block nobody can place, and this is the
// tool guessing rather than somebody choosing. It declines: the pool is the 27
// amplifiers Line 6 calls bass models, and a GrammaticoLG Jump does not win a
// bass build on missing metadata. Gear a request names by hand goes through
// namedGear and is unaffected, because naming it is a decision and this is not.
func reachable(
	ranked []measured.Match,
	setup config.Config,
	cat *catalog.Catalog,
	instrument string,
) []measured.Match {
	loaded := map[string]bool{}

	if setup.Owns != nil {
		for _, held := range *setup.Owns {
			if held.Kind == config.OwnedIR {
				loaded[strings.ToLower(held.Name)] = true
			}
		}
	}

	// Whether to filter by instrument at all, and on which of the two things
	// Line 6 say it with. Asked of the blocks rather than hardcoded: amps carry
	// a subcategory and cabinets carry a mark, and a device that says it a third
	// way tomorrow is answered by the same question.
	//
	// Decided once, outside the loop, so the test is only ever run where the
	// answer can be no. A nil catalog and an unstated instrument both land here
	// rather than in the test for each block.
	fits := groupedBy(cat, ranked, instrument)

	out := make([]measured.Match, 0, len(ranked))

	for _, match := range ranked {
		if catalog.NeedsUserIR(catalog.ModelID(match.ID)) &&
			!loaded[strings.ToLower(match.Name)] {
			continue
		}

		if fits != nil && !fits(match.ID) {
			continue
		}

		out = append(out, match)
	}

	return out
}

// aim is what a request is aiming at, and enough about where that came from to
// write the evidence for whatever gets chosen.
//
// The figures and the name were all this carried, and they are all a ranking
// needs. Evidence needs the rest: how many records stand behind the target, how
// many players made them, what their own figures read, and what their records
// earned. Those are known where the target is worked out and nowhere after it,
// so they travel with it rather than being looked up a second time.
type aim struct {
	// figures is the target in the figures a block is measured in.
	figures measured.Figures
	// named is what it came from, as a report and a document should say it: a
	// genre's name, or the path of the recording.
	named string
	// read is the target's own measurements, which go into the evidence as the
	// figures anybody holding the same records can take again. Empty for a
	// target with nothing to report, which is not an error.
	read map[string]float64
	// records and players are how much stands behind it. Zero for a recording,
	// which is one performance and says so by naming itself.
	records, players int
	// earned is the words the target's records earn against everything measured
	// the same way, which is what moves the controls off the corpus medians.
	earned []string
	// caveat is what measuring this kind of target cannot show.
	caveat string
}

func (a aim) because(
	gear string,
	ranked int,
	sat float64,
	instrument string,
	kind catalog.Category,
	// alike says being nearest meant nothing, because the field is bunched
	// closer together than the comparison can resolve.
	alike bool,
) tone.Evidence {
	// The kind of block rather than the word "amplifiers", which this said for
	// every one of them. A genre rig now carries a drive and an equaliser
	// chosen the same way, and both arrived claiming to be the closest of the
	// 57 and the 8 bass amplifiers this device models.
	said := fmt.Sprintf(
		"Chosen by measurement rather than by anybody's say-so. %s is the "+
			"closest of the %d %s %s this device models to %s, sitting "+
			"at %.0f Hz against %.0f.",
		gear, ranked, instrument, plural(kind), a.named, sat, a.figures.Centroid)

	// Or it was not chosen at all, and the document has to stop saying it was.
	//
	// Task 267, whose complaint was that a genre's drive is the nearest
	// measured block and the document says so, "which is honest but is not a
	// recommendation anybody should trust by ear". For ten of the eleven
	// genres' equalisers it is not even honest: the eight this device models
	// for a bass sit within two hundredths of a distance of each other
	// against punk, so the first of them is the first of eight alike.
	//
	// The controls on it are still aimed, which is where the shaping an
	// equaliser does actually happens, and that claim is unaffected.
	if alike {
		said = fmt.Sprintf(
			"Not chosen by measurement. None of the %d %s %s this device "+
				"models is measurably nearer %s than the others, so %s is the "+
				"first of them rather than a choice. The model is arbitrary "+
				"and the controls on it are not: those are set from its own "+
				"sweep.",
			ranked, instrument, plural(kind), a.named, gear)
	}

	if a.records > 0 {
		// Counted straight, with no pluraliser. The only target that fills these
		// is a genre and [audio.Genre.Usable] holds one to eight records from
		// three players before it may be aimed at, so neither can read "1
		// records". A recording leaves them zero and skips this, since it is one
		// performance and the name above says which.
		//
		// The name goes mid-sentence rather than first. A genre is spelled the
		// way the ask spells it, which is lower case, and starting a sentence
		// with it reads as a typo.
		said += fmt.Sprintf(" Across %d records from %d players, %s ",
			a.records, a.players, a.named)

		// A target that earns nothing says so. It is the ordinary answer for
		// something sitting where everything else sits, and a note that goes
		// quiet instead reads as though the words were simply not looked up.
		if len(a.earned) == 0 {
			said += "earns no word against the players who play none of it, so " +
				"nothing moves the controls off the medians this instrument's " +
				"presets sit at."
		} else {
			said += fmt.Sprintf("earns %s, measured against the players who "+
				"play none of it, and that is what moves the controls off the "+
				"medians this instrument's presets sit at.", said3(a.earned))
		}
	}

	held := tone.Evidence{Kind: tone.EvidenceAudio, Note: &said}

	if len(a.read) > 0 {
		read := a.read
		held.Measured = &read
	}

	if a.caveat != "" {
		why := a.caveat
		held.Caveat = &why
	}

	return held
}

// said3 is a list the way a sentence says one, because these notes are read as
// prose and "scooped, dark, long-decay" is not a sentence.
func said3(
	words []string,
) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}

	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// target is what a request is aiming at, in the figures a block is measured
// in, and what it came from.
func target(
	spec tone.Ask,
	deps Deps,
	notes *Notes,
) (aim, bool) {
	// Before any of the three, because all three end as a displacement from
	// this library's own baseline and that baseline is a reading of one
	// instrument through the pedal. Task 290. The library has carried the
	// field since 2026-09-29 and nothing read it, so a chain for a guitar
	// would have been aimed from a bass empty loop: 147.9Hz and 93.9% of its
	// energy low before a block touches it, which is not where a guitar
	// starts and so not a displacement a guitar chain can answer.
	//
	// A refusal rather than a weaker answer, for the reason `genreTarget`
	// gives about a genre: the nearest block to the wrong octave is not a
	// near miss, it is the answer to a different question.
	wants := ""
	if spec.Instrument != nil {
		wants = string(*spec.Instrument)
	}

	if err := measured.Describes(deps.Measured.PlayedOn(), wants); err != nil {
		*notes = append(*notes, Note{
			About: deps.Measured.Device,
			Said: fmt.Sprintf("the readings this device was measured with %v, "+
				"so nothing here is aimed at a figure", err),
		})

		return aim{}, false
	}

	if spec.Like == nil || spec.Like.Recording == nil {
		// A player, where one is named and their records are measured.
		//
		// Narrower than a genre and wider than a recording, which is the order
		// these three sit in: one performance measured exactly, then one
		// player's body of work, then the middle of a population. So it
		// answers where a recording does not and before a genre does.
		//
		// This is what an artist rig was missing. All 32 named the amplifier a
		// source puts somebody on and then carried the catalog's defaults on
		// every control: `dee-dee-ramone` sat at Bass 0.41, Bias 0.74, ChVol
		// 0.8 and Drive 0.6, which is the factory setting to the digit. The
		// records are listed on the document for exactly this and nothing read
		// them.
		if at, ok := playerTarget(spec, deps, notes); ok {
			return at, true
		}

		// A genre is the weaker target and the one almost every ask carries, so
		// it answers where a recording does not rather than instead of one. A
		// record is one performance measured exactly; a genre is the middle of a
		// population, which is less precise and still a measurement.
		return genreTarget(spec, deps, notes)
	}

	at := *spec.Like.Recording

	f, err := os.Open(at) //nolint:gosec // the path is the requester's own file
	if err != nil {
		*notes = append(*notes, Note{
			About: at,
			Said:  fmt.Sprintf("cannot be read, so nothing was measured from it: %v", err),
		})

		return aim{}, false
	}

	defer func() { _ = f.Close() }()

	samples, rate, err := audio.Read(f)
	if err != nil {
		*notes = append(*notes, Note{
			About: at,
			Said:  fmt.Sprintf("is not audio this can read: %v", err),
		})

		return aim{}, false
	}

	// Through the same code every block went through, which is the only
	// reason the two are comparable at all.
	read := audio.Measure(samples, rate)

	return aim{
		figures: measured.Figures{
			Low:      100 * read.Low,
			Mid:      100 * read.Mid,
			High:     100 * read.High,
			Centroid: read.Centroid,
		},
		named: at,
		read:  read.Measured(),
		// No record or player count, because a recording is one performance and
		// the path above names which. The caveat is the one thing a reader needs
		// that the figures do not say.
		caveat: "A recording measured as it was finished, so the figures " +
			"carry the amplifier, the microphone, the desk and the master as " +
			"well as the player. This block is what sits nearest those " +
			"figures, not one anybody is known to have used.",
	}, true
}

// genreNote says what is known about a genre somebody asked for.
//
// Four answers rather than one, because "cannot answer that" was true of every
// genre and is now true of some. What is measured ships in the binary, so this
// needs no audio: see audio.Shipped.
//
// Given what was found rather than finding it, so every one of the four has a
// test. Only three are reachable through the shipped data, and which three
// depends on whichever records somebody has tagged.
func genreNote(
	want string,
	got audio.Genre,
	ok bool,
	wants string,
) Note {
	switch {
	case !ok:
		return Note{
			About: want,
			Said: "no records carry that genre, so there is no distribution " +
				"to aim at. Tag some and measure them",
		}
	case got.Instrument == "":
		// A genre pooled across two instruments. Its centre of gravity sits
		// between them and describes neither.
		return Note{
			About: want,
			Said: fmt.Sprintf(
				"the %d records carrying that genre were not all played on one "+
					"instrument, so their figures describe none of them and "+
					"nothing may aim at them",
				got.Records),
		}
	case wants != "" && wants != got.Instrument:
		// The one that would otherwise converge and be wrong. A bass corpus
		// puts every genre's centroid between 90 and 182Hz, and a guitar chain
		// solved against that is not near it: it is being asked to sound like
		// another instrument, and every dial would be spent doing it.
		return Note{
			About: want,
			Said: fmt.Sprintf(
				"that genre is measured on %s and this asks for %s, so its "+
					"figures are not a target for this: %s sits about an octave "+
					"from %s and the solve would spend every control getting "+
					"there. Measure %s records carrying it",
				got.Instrument, wants, got.Instrument, wants, wants),
		}
	case !got.Usable:
		return Note{
			About: want,
			Said: fmt.Sprintf(
				"%d records from %d players carry that genre, under the eight "+
					"from three it takes to aim at one: fewer is a band's sound "+
					"wearing a genre's name",
				got.Records, got.Players),
		}
	case len(got.Terms) == 0:
		// The honest and least expected answer. Punk clears the threshold on
		// this corpus and sits inside the middle half of everything else on
		// every axis, so there is nothing to aim at even though there is plenty
		// behind it.
		return Note{
			About: want,
			Said: fmt.Sprintf(
				"%d records from %d players carry that genre and none of the "+
					"figures set it apart from the players who play none of it, "+
					"so there is nothing to aim at",
				got.Records, got.Players),
		}
	default:
		return Note{
			About: want,
			Said: fmt.Sprintf("measured across %d records from %d players as %s",
				got.Records, got.Players, strings.Join(termsOf(got.Terms), ", ")),
		}
	}
}

// termsOf names what a genre earned, in the order it earned them.
func termsOf(
	of []audio.Derived,
) []string {
	out := make([]string, 0, len(of))
	for _, t := range of {
		out = append(out, t.Term)
	}

	return out
}

// answeredBy is every name the chain was built from, so nothing reports a name
// as unanswered that a block came from.
//
// Read off the notes rather than tracked separately: a note that honoured a name
// is exactly the record of that name having been answered, and a second list
// would be a second thing to keep in step.
func answeredBy(
	notes Notes,
) map[string]bool {
	out := map[string]bool{}

	for _, n := range notes {
		if n.Honoured {
			out[n.About] = true
		}
	}

	return out
}

// unresolved says which parts of a request this cannot yet answer.
func unresolved(
	spec tone.Ask,
	answered map[string]bool,
	notes *Notes,
) {
	// What the ask says it is for, which is what a genre's figures have to
	// agree with. Empty when the request leaves it to the Setup, and then
	// nothing is claimed either way.
	wants := ""
	if spec.Instrument != nil {
		wants = string(*spec.Instrument)
	}

	// Every genre the ask names, because a record belongs to more than one and
	// the corpus tags the same players both punk and pop-punk. Each is reported
	// on its own: one may have enough records behind it to compute from while
	// another has three by one band, and collapsing them would hide which.
	for _, named := range spec.Genre {
		if named == "" {
			continue
		}

		got, ok := audio.ShippedGenre(slug.Of(named))
		*notes = append(*notes, genreNote(named, got, ok, wants))
	}

	// Named in a fixed order, because ranging a map is not one and a request
	// naming both a band and a song would report them differently each run.
	if spec.Like != nil {
		for _, named := range []struct {
			what string
			who  *string
		}{
			{"artist", spec.Like.Artist},
			{"band", spec.Like.Band},
			{"song", spec.Like.Song},
		} {
			if named.who == nil || *named.who == "" {
				continue
			}

			// A rig researched for them answered it, so there is nothing
			// unresolved about the name.
			if answered[*named.who] {
				continue
			}

			*notes = append(*notes, Note{
				About: *named.who,
				Said: fmt.Sprintf(
					"naming %s an %s aims at their records, which this does "+
						"not read yet; hand it a recording instead",
					*named.who, named.what),
			})
		}
	}

	// A subject names who the ask is for; `like` names what to aim at. The two
	// are different claims and the contract keeps them apart, so a subject does
	// not resolve gear and should not: a marketplace pair says who it is for on
	// the ask and what answered on the rig beside it.
	//
	// Said out loud, because the resemblance is close enough that somebody
	// writing `subject: { kind: artist, name: Mike Dirnt }` and getting a
	// refusal has no way to see which field they wanted.
	if spec.Subject != nil && spec.Subject.Name != "" && spec.Like == nil {
		*notes = append(*notes, Note{
			About: spec.Subject.Name,
			Said: "is who the ask is for, which aims at nothing. `like: " +
				"{ artist: " + spec.Subject.Name + " }` is the field that " +
				"resolves their rig",
		})
	}

	if spec.Nudges != nil && len(*spec.Nudges) > 0 {
		*notes = append(*notes, Note{
			About: "nudges",
			Said: "a nudge moves from wherever the last answer landed, and " +
				"this builds a first answer, so there is nothing to move from",
		})
	}

	corrected(spec, notes)
}

// corrected reports a correction history this rebuild does not carry.
//
// A correction's changed paths point into the plan it was made against, and
// this builds a new one from the ask. So the settings a correction arrived at
// are not in the answer, and the entries are worth reading out rather than
// sitting in the file unmentioned: they are the only record of what somebody
// heard, and the reason a knob was where it was.
//
// An entry with no verdict is the one that matters most. It has been built and
// not yet listened to, which is the state a person needs shown rather than
// left to be rediscovered.
func corrected(
	spec tone.Ask,
	notes *Notes,
) {
	if spec.Corrections == nil {
		return
	}

	for _, was := range *spec.Corrections {
		said := "corrected before, and this rebuild does not replay it"
		if was.Verdict != nil && *was.Verdict != "" {
			said = fmt.Sprintf("heard as %q, and this rebuild does not "+
				"replay it", *was.Verdict)
		} else if was.Changed != nil && len(*was.Changed) > 0 {
			said = fmt.Sprintf("%d setting(s) moved for it and nobody has "+
				"said what it sounded like", len(*was.Changed))
		}

		*notes = append(*notes, Note{About: was.Ask, Said: said})
	}
}

// lookup finds a block by the name a person uses.
//
// Loosely, because somebody writes "Ampeg SVT" where the catalog says
// "Ampeg SVT® (normal channel)", and exactly enough that a name matching two
// blocks in the same role answers with neither.
//
// Three tiers, each consulted only where the one above it found nothing. The
// first two match Line 6's own name for the block and the third is
// catalog.Block.Matches, which also reads the real-world gear the block
// emulates, strips a manufacturer's ® and matches word by word.
//
// Tiered rather than merged, because the tiers answer different questions and a
// wider one must not widen a narrower one's answer. "Ampeg SVT" names four
// models by Line 6's name and that ambiguity is the true answer; letting
// BasedOn in beside it would add more and change what every committed document
// resolves to.
//
// The third tier is the one this format is for, and it was missing. A rig names
// real-world gear and never a Line 6 model, and this matched the model name
// only: "Paul Cochrane Timmy Overdrive" found nothing while the catalog's own
// matcher accepted it, because Line 6 call that block "Teemah!". Every name
// that worked did so by Line 6 having chosen the gear's name as their own, and
// gear where they did not was unreachable. Worse than a bad note: `insist`
// refuses on this answer, so insisting on gear the device models was refused.
func lookup(
	cat *catalog.Catalog,
	want string,
	role rig.Role,
) (catalog.Block, []catalog.Block) {
	var exact, partial, emulated []catalog.Block

	target := strings.ToLower(want)

	for _, block := range cat.Blocks {
		if role != rig.RoleOther && string(block.Category) != string(role) {
			continue
		}

		switch name := strings.ToLower(block.Name); {
		// An exact name wins outright over a partial one, which is how "Ampeg
		// SVT" reaches the one called that rather than the one called "Ampeg
		// SVT Bright". Collected rather than returned on sight: a name is
		// exactly right for more than one model far more often than it looks,
		// and returning the first walked handed back whichever this map
		// happened to yield.
		case name == target:
			exact = append(exact, block)
		case strings.Contains(name, target):
			partial = append(partial, block)
		case block.Matches(want):
			emulated = append(emulated, block)
		}
	}

	matched := emulated

	switch {
	case len(exact) > 0:
		matched = exact
	case len(partial) > 0:
		matched = partial
	}

	// Sorted before anything is chosen from it, so one request answers one way.
	// 355 of this device's 661 models share a name with another of their own
	// category, and unsorted the same ask compiled to three different cabinets
	// across twelve runs: two of them carrying a microphone list and one of
	// them not, at 2.5 DSP against 7.2.
	//
	// By family first, because which of two models a name means is a decision
	// and the alphabet is not one. catalog.Block.Preferred holds that decision,
	// shared with the compiler's own sort so the two cannot answer "which Ampeg
	// SVT" differently. A model identifier still breaks the tie inside a family,
	// where nothing else distinguishes them.
	//
	// A rig cannot pin a model and is not supposed to: it names gear a person
	// recognises, which is what makes it portable. A plan names the model
	// outright, which is what `presets compile --plan` takes and `tone tune
	// --out` writes, so anything needing the legacy cabinet says so there.
	sort.Slice(matched, func(i, j int) bool {
		if a, b := matched[i].Preferred(), matched[j].Preferred(); a != b {
			return a < b
		}

		return matched[i].ID < matched[j].ID
	})

	if len(matched) == 1 || len(exact) > 0 {
		return matched[0], matched
	}

	return catalog.Block{}, matched
}

// names lists what a gear name matched, for a message somebody can act on.
//
// By model identifier rather than by name, because the names are what
// collided: 661 models share 468 names, so a note listing four called "Ampeg
// SVT Nrm" tells nobody which to ask for. A model identifier is exact.
//
// Exact and, today, unaskable: no field on either contract takes one, so this
// tells somebody which model they got and not how to ask for another. That is
// why 92 mic'd cabinets are unreachable, every one of them sharing its name
// with a legacy model.
//
// Capped, because some names fit a dozen and a note listing all of them is
// one nobody reads.
func names(
	matched []catalog.Block,
) string {
	const most = 4

	out := make([]string, 0, most)

	for i, block := range matched {
		if i == most {
			out = append(out, fmt.Sprintf("and %d more", len(matched)-most))

			break
		}

		out = append(out, string(block.ID))
	}

	return strings.Join(out, ", ")
}

// holds reports whether a chain already has a block in a role.
func holds(
	chain []placed,
	role rig.Role,
) bool {
	for _, at := range chain {
		if at.entry.Role == role {
			return true
		}
	}

	return false
}

// order is where a role sits in a signal path.
//
// The ordinary shape of a chain rather than an opinion about anybody's: a
// compressor and a drive ahead of the amplifier, time and space behind it.
// A rig somebody wrote keeps its own order, because whoever wrote it made
// that decision; this is for a request that made none.
func order(
	role rig.Role,
) int {
	at := map[rig.Role]int{
		rig.RoleWah: 0, rig.RoleFilter: 1, rig.RoleComp: 2, rig.RoleDrive: 3,
		rig.RoleAmp: 4, rig.RoleCab: 5, rig.RoleEQ: 6, rig.RoleMod: 7,
		rig.RoleDelay: 8, rig.RoleReverb: 9,
	}

	if where, known := at[role]; known {
		return where
	}

	return 10
}
