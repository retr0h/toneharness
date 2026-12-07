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

package wire

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type DecodeTestSuite struct {
	suite.Suite
}

func (s *DecodeTestSuite) TestAsUintAcceptsEveryShapeADecoderProduces() {
	tests := []struct {
		name string
		in   any
		want uint64
		ok   bool
	}{
		{"uint64", uint64(7), 7, true},
		{"uint32", uint32(7), 7, true},
		{"uint16", uint16(7), 7, true},
		{"uint8", uint8(7), 7, true},
		{"int64", int64(7), 7, true},
		{"int32", int32(7), 7, true},
		{"int16", int16(7), 7, true},
		{"int8", int8(7), 7, true},
		{"int", 7, 7, true},
		{"a negative value, which is not unsigned", int8(-1), 0, false},
		{"something else entirely", "seven", 0, false},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := AsUint(tc.in)

			s.Require().Equal(tc.ok, ok)

			if tc.ok {
				s.Require().Equal(tc.want, got)
			}
		})
	}
}

func (s *DecodeTestSuite) TestAsIntAcceptsEveryShapeADecoderProduces() {
	tests := []struct {
		name string
		in   any
		want int64
		ok   bool
	}{
		{"int64", int64(-3), -3, true},
		{"int32", int32(-3), -3, true},
		{"int16", int16(-3), -3, true},
		{"int8", int8(-3), -3, true},
		{"int", -3, -3, true},
		{"an unsigned value", uint16(3), 3, true},
		{"something else entirely", "three", 0, false},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := AsInt(tc.in)

			s.Require().Equal(tc.ok, ok)

			if tc.ok {
				s.Require().Equal(tc.want, got)
			}
		})
	}
}

func (s *DecodeTestSuite) TestAsStringDropsTheTerminator() {
	// Line 6's strings are C strings whose declared length counts the
	// trailing NUL, so a name arrives one byte longer than it reads.
	tests := []struct {
		name string
		in   any
		want string
		ok   bool
	}{
		{"a terminated string", "Creep\x00", "Creep", true},
		{"one that is not terminated", "Creep", "Creep", true},
		{"nothing but a terminator", "\x00", "", true},
		{"something that is not a string", 7, "", false},
		{
			// Every trailing NUL, not the one the declared length accounts
			// for: a field the device pads to a fixed width arrives with
			// several, and a name ending in them is not a name anybody typed.
			name: "a field padded to a fixed width",
			in:   "Creep\x00\x00\x00", want: "Creep", ok: true,
		},
		{"nothing but padding", "\x00\x00\x00", "", true},
		{
			// Only the trailing ones. A NUL in the middle is not padding and
			// dropping it would join two words the device kept apart.
			name: "one inside the name",
			in:   "Cr\x00eep\x00", want: "Cr\x00eep", ok: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := AsString(tc.in)

			s.Require().Equal(tc.ok, ok)
			s.Require().Equal(tc.want, got)
		})
	}
}

// TestAsFloat reads a number of any width. A tempo arrives as a float in one
// preset and as an integer in another.
func (s *DecodeTestSuite) TestAsFloat() {
	tests := []struct {
		name string
		in   any
		want float64
		ok   bool
	}{
		{name: "a double-width float", in: 1.5, want: 1.5, ok: true},
		{name: "a single-width float", in: float32(2.5), want: 2.5, ok: true},
		{name: "a one-byte integer", in: int8(3), want: 3, ok: true},
		{name: "an eight-byte integer", in: int64(4), want: 4, ok: true},
		{name: "an unsigned byte", in: uint8(5), want: 5, ok: true},
		{name: "eight unsigned bytes", in: uint64(6), want: 6, ok: true},
		{name: "something that is not a number", in: "text"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, ok := asFloat(tt.in)

			s.Require().Equal(tt.ok, ok)

			if tt.ok {
				s.Require().InDelta(tt.want, got, 0.001)
			}
		})
	}
}

func TestDecodeTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(DecodeTestSuite))
}
