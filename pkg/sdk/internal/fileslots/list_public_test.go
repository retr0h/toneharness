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

package fileslots_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/retr0h/toneharness/pkg/sdk/internal/fileslots"
	slotmocks "github.com/retr0h/toneharness/pkg/sdk/internal/fileslots/mocks"
)

// ListPublicTestSuite covers listing what one setlist of a file holds.
type ListPublicTestSuite struct {
	suite.Suite
}

// TestList covers what one setlist of a file holds.
func (s *ListPublicTestSuite) TestList() {
	tests := []struct {
		name    string
		ctx     context.Context
		path    string
		setlist int
		// what the setlist is called, and how many slots it answers with.
		called  string
		slots   int
		used    int
		holding []string
		errText string
	}{
		{
			// Every slot, including the ones holding nothing. A device
			// answers for all of them either way, and which to show is the
			// renderer's decision rather than this one's.
			name:    "what a setlist holds",
			path:    fixture("setlist.hls"),
			called:  "Test Setlist",
			slots:   4,
			used:    3,
			holding: []string{"First", "New Preset"},
		},
		{
			name:    "one setlist out of a bundle",
			path:    fixture("bundle.hlb"),
			setlist: 1,
			called:  "Second Setlist",
			slots:   1,
			used:    1,
			holding: []string{"Only"},
		},
		{
			// A slot that is there and holds no chain, which is a different
			// thing from a setlist with no slots in it.
			name:  "a setlist whose slots hold nothing",
			path:  fixture("broken.hls"),
			slots: 1,
		},
		{name: "a file that is not there", path: fixture("nope.hls"), errText: "opening"},
		{
			// A file that opens and is not a setlist fails at the read
			// rather than at the open, and both have to be reported.
			name:    "a file that is not a setlist",
			path:    fixture("notasetlist.hls"),
			errText: "reading",
		},
		{
			name:    "a setlist a bundle does not hold",
			path:    fixture("setlist.hls"),
			setlist: 9,
			errText: "no such slot",
		},
		{
			name:    "a caller who stopped waiting",
			ctx:     cancelled(),
			path:    fixture("setlist.hls"),
			errText: context.Canceled.Error(),
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctx := tt.ctx
			if ctx == nil {
				ctx = context.Background()
			}

			// No expectation on the catalog. A listing says which blocks a
			// slot holds and naming them is the renderer's, so reaching for a
			// catalog fails the row.
			f := &fileslots.Flows{Catalogs: slotmocks.NewMockCatalogs(gomock.NewController(s.T()))}

			listing, err := f.List(ctx, tt.path, tt.setlist)

			if tt.errText != "" {
				s.Require().ErrorContains(err, tt.errText)

				return
			}

			s.Require().NoError(err)
			s.Require().Len(listing.Slots, tt.slots)
			s.Require().Equal(tt.used, listing.Used())

			if tt.called != "" {
				s.Require().Equal(tt.called, listing.Name)
			}

			named := make([]string, 0, len(listing.Slots))
			for _, h := range listing.Slots {
				named = append(named, h.Name)
			}

			for _, want := range tt.holding {
				s.Require().Contains(named, want)
			}
		})
	}
}

func TestListPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ListPublicTestSuite))
}
