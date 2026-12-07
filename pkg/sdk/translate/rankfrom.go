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
	"github.com/retr0h/toneharness/pkg/sdk/catalog"
	"github.com/retr0h/toneharness/pkg/sdk/measured"
	"github.com/retr0h/toneharness/pkg/sdk/rig"
)

// rankFrom is the library a block of this kind is ranked against, and whether
// it describes the block in a chain rather than on its own.
//
// Task 288. Every figure in the isolated library was taken with one block in
// the chain and nothing else, and a drive's whole job is how it hits the stage
// behind it. Measured both ways against one settled rig, every one of the
// eleven genres chose a different drive and eight traded a clean boost for a
// Darkglass B7K Ultra, so a pair reading is the better evidence where one
// exists.
//
// Only for the kinds that sit in front of the amplifier. An amplifier is not
// ranked behind itself and a cabinet sits after it, so neither has a pair
// reading to prefer.
//
// **Only where the chain's amplifier can mean one amp this has been measured
// behind.** A gear name is not a model: "Ampeg SVT" names four of them and a
// pair reading is of exactly one. Where one candidate has a library the choice
// is unambiguous and it is taken; where none or several do, the isolated
// ranking stands. Guessing which of four a name meant is how a figure from one
// rig comes to be ranked against a target from another, which is what task 289
// was about.
func rankFrom(
	chain []rig.ChainEntry,
	deps Deps,
	kind catalog.Category,
	// instrument is what the chain is for. A pair reading is a reading, so it
	// answers for one instrument the same way the isolated library does, and
	// task 290's guard belongs on both doors rather than on the one that
	// happened to be looked at. Falling back to the isolated library is safe
	// here only because [target] refuses that one too.
	instrument string,
) (measured.Library, bool) {
	if deps.InFrontOf == nil || deps.Catalog == nil {
		return deps.Measured, false
	}

	if kind == catalog.CategoryAmp || kind == catalog.CategoryCab {
		return deps.Measured, false
	}

	var found measured.Library

	seen := 0

	for _, entry := range chain {
		if catalog.Category(entry.Role) != catalog.CategoryAmp {
			continue
		}

		for id := range modelsFor(deps.Catalog, entry.Gear, catalog.CategoryAmp) {
			got, ok := deps.InFrontOf(catalog.ModelID(id))
			if !ok {
				continue
			}

			if err := measured.Describes(got.PlayedOn(), instrument); err != nil {
				continue
			}

			found = got
			seen++
		}
	}

	if seen != 1 {
		return deps.Measured, false
	}

	return found, true
}
