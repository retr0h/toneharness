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

package device_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/retr0h/toneharness/pkg/sdk/internal/device"
	"github.com/retr0h/toneharness/pkg/sdk/internal/wire"
)

// ConversationPublicTestSuite covers a session's beginning and end.
type ConversationPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
}

func (s *ConversationPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
}

// panicking is a wire trace that panics on the first frame read, standing in
// for a bug in routing.
//
// Written by hand because io.Writer is the standard library's interface.
type panicking struct{}

func (panicking) Write(
	p []byte,
) (int, error) {
	if bytes.HasPrefix(p, []byte("IN ")) {
		panic("routing went wrong")
	}

	return len(p), nil
}

// TestClose gives back what the session took, tells the device it is over,
// and stops the loop.
func (s *ConversationPublicTestSuite) TestClose() {
	refused := errors.New("refused")
	broken := errors.New("the bus went away")
	noise := device.FrameFor("control", wire.MsgData, []byte("noise"))

	tests := []struct {
		name string
		// device is what the session reads; nil is a session that never
		// claimed one.
		device func() *deviceDouble
		// refuse puts a sender refusing every write in front of the device.
		refuse bool
		// budgets changes the test budgets.
		budgets func(b *device.Budgets)
		opened  bool
		traced  bool
		// before runs against the session ahead of Close.
		before func(session *device.Session, d *deviceDouble)
		// released is what the last hold says when it is given back.
		released error
		// closes is how many channel closings Close sends.
		closes int
		trace  []string
		// fast is a Close that must end at its own budget.
		fast bool
		err  error
		says string
	}{
		{
			// Close has nobody to report to, so what it swallows shows only
			// in the trace. Everything is still given back.
			name:     "a close the bus and a hold both refuse, with the trace on",
			device:   func() *deviceDouble { return answers(s.ctrl) },
			refuse:   true,
			opened:   true,
			traced:   true,
			released: refused,
			trace: []string{
				"ack on close: writing to control: refused",
				"hello on close: writing to data: refused",
				"release 1 on close: refused",
			},
		},
		{
			// Two drains, each bounded on its own, would hold Close for twice
			// the drain budget. The close budget bounds the whole, and the
			// device is still told the session is over.
			name: "a session whose device never goes quiet",
			device: func() *deviceDouble {
				d := answers(s.ctrl)
				d.noisy = noise

				return d
			},
			budgets: func(b *device.Budgets) {
				b.Drain, b.Close = 2*time.Second, 50*time.Millisecond
			},
			opened: true,
			closes: len(device.ChannelNames()),
			fast:   true,
		},
		{
			// What the device sent is drained and acknowledged first:
			// dropping the interface with bytes unacknowledged carries a
			// debt into later sessions, until an otherwise innocent write
			// stops the device.
			//
			// And the message that opens a channel closes one. Without it
			// the device goes on believing an editor is attached, and its
			// front panel stops refreshing footswitches as somebody browses
			// presets on the pedal itself.
			name:   "a session that opened its channels",
			device: func() *deviceDouble { return unasked(s.ctrl, noise) },
			opened: true,
			closes: len(device.ChannelNames()),
		},
		{
			// The caller stopped waiting, and the loop carried on reading.
			// Close is what stops it.
			name:   "a session whose last call was given up on",
			device: func() *deviceDouble { return answers(s.ctrl) },
			opened: true,
			before: func(session *device.Session, _ *deviceDouble) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
				defer cancel()

				_, err := session.Call(ctx, device.ControlChannel, 1, nil)
				s.Require().ErrorIs(err, context.DeadlineExceeded)
			},
			closes: len(device.ChannelNames()),
		},
		{
			// The device is still told the editor has gone, as it was before
			// there was a loop, though nothing reads what it answers. The
			// interface is given back, and the error that ended the loop is
			// what Close says.
			name:   "a session the bus ended",
			device: func() *deviceDouble { return readFails(s.ctrl, broken) },
			opened: true,
			before: func(session *device.Session, _ *deviceDouble) {
				ended(s.T(), session)
			},
			closes: len(device.ChannelNames()),
			err:    broken,
		},
		{
			// A panic on a goroutine nobody joins would kill the process
			// without running anybody's deferred Close, and leave the pedal
			// needing a power cycle. It ends the session instead.
			name:   "a session whose loop panicked",
			device: func() *deviceDouble { return answers(s.ctrl) },
			opened: true,
			before: func(session *device.Session, d *deviceDouble) {
				session.Trace(panicking{})
				d.tell(noise)
				ended(s.T(), session)
			},
			closes: len(device.ChannelNames()),
			says:   "the read loop panicked: routing went wrong",
		},
		{
			// Nothing was taken, so there is nothing to give back.
			name: "one that never opened any",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			b := device.ShortBudgets()
			if tt.budgets != nil {
				tt.budgets(&b)
			}

			session := device.NewTestSessionWith(s.T(), nil, nil, b)

			var d *deviceDouble

			if tt.device != nil {
				d = tt.device()

				out := device.TestSender(d.out)
				if tt.refuse {
					out = &device.FailAfter{Sender: d.out, Err: refused}
				}

				session = device.NewTestSessionWith(s.T(), out, d.in, b)
			}

			if tt.opened {
				session.OpenChannels()
			}

			var trace bytes.Buffer
			if tt.traced {
				session.Trace(&trace)
			}

			var given []string

			session.OnDone(func() { given = append(given, "interface") })
			session.Holding(
				func() error { given = append(given, "device"); return nil },
				func() error { given = append(given, "library"); return tt.released },
			)

			if tt.before != nil {
				tt.before(session, d)
			}

			before := 0
			if d != nil {
				before = len(d.frames())
			}

			started := time.Now()
			err := session.Close()

			if tt.fast {
				s.Require().Less(time.Since(started), time.Second,
					"Close ends at its budget, not after two drains")
			}

			// In the order they were taken, and once however often Close is
			// called.
			s.Require().Equal([]string{"interface", "device", "library"}, given)
			s.Require().Equal(err, session.Close(), "Close is idempotent")
			s.Require().Len(given, 3, "nothing is given back twice")

			if d != nil {
				select {
				case <-session.LoopDone():
				default:
					s.Fail("the loop is still reading after Close")
				}
			}

			for _, want := range tt.trace {
				s.Require().Contains(trace.String(), want)
			}

			switch {
			case tt.err != nil || tt.says != "":
				s.Require().ErrorIs(err, device.ErrBus)
				s.Require().ErrorContains(err, tt.says)

				if tt.err != nil {
					s.Require().ErrorIs(err, tt.err)
				}
			default:
				s.Require().NoError(err)
			}

			if tt.closes == 0 {
				return
			}

			sent := d.frames()
			s.Require().Greater(len(sent), before, "the acknowledgement settles the debt")

			closes := 0

			for _, frame := range sent[before:] {
				kind, err := device.MessageKind(frame)
				s.Require().NoError(err)

				if kind == wire.MsgHello {
					closes++
				}
			}

			s.Require().Equal(tt.closes, closes,
				"every channel is told the session is over")
		})
	}
}

// TestRetry waits on an interface a previous session has not let go of.
func (s *ConversationPublicTestSuite) TestRetry() {
	busy := fmt.Errorf("%w: held", device.ErrInterfaceBusy)

	tests := []struct {
		name string
		// until is the try that succeeds, or zero for one that never does.
		until int
		// with is what the failing tries return.
		with  error
		tries int
		err   bool
	}{
		{
			// Cleanup after a previous session races the next claim, so an
			// interface that is busy is worth waiting on rather than
			// reporting.
			name:  "one that comes free",
			until: 2,
			with:  busy,
			tries: 2,
		},
		{
			// The budget is wall clock, so the count is whatever fits in it.
			name:  "one that never does",
			until: 0,
			with:  busy,
			tries: int(device.ClaimPatience / device.ClaimBackoff),
			err:   true,
		},
		{
			// Everything used to be waited on, which spent the whole budget on
			// a device that was never going to appear. An interface somebody
			// holds comes free; one that does not exist does not.
			name:  "a failure that waiting cannot fix",
			until: 0,
			with:  errors.New("no such device"),
			tries: 1,
			err:   true,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tries := 0

			got, waited, err := device.Retry(func() error {
				tries++
				if tt.until == 0 || tries < tt.until {
					return tt.with
				}

				return nil
			}, func(err error) bool {
				return errors.Is(err, device.ErrInterfaceBusy)
			})

			if tt.err {
				s.Require().Error(err, "patience runs out")
			} else {
				s.Require().NoError(err)
			}

			// Reported rather than counted by the caller, so a refusal can say
			// how long it waited: an interface held for a moment and one held
			// for minutes read the same without it.
			s.Require().Equal(tries, got)
			s.Require().LessOrEqual(waited, device.ClaimPatience)

			s.Require().Equal(tt.tries, tries)
		})
	}
}

// TestModel is which device answered.
func (s *ConversationPublicTestSuite) TestModel() {
	s.Require().Equal("HX Stomp", device.NewTestSession(s.T(), nil, nil).Model().Name)
}

func TestConversationPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ConversationPublicTestSuite))
}

// ackBase is where the scripted device's acknowledgements start counting
// from. Any base works; this one matches a hardware trace, and the point of
// using one that differs from wire.AckBase is that nothing here should ever
// compare an ack to a computed byte count.
const ackBase uint32 = 0x0fd8

// The scripted device every suite in this package talks to. It answers what
// it was told to answer and records what it was sent, so the protocol can be
// exercised in full with no hardware attached.
//
// The sender and receiver it presents are generated mocks (device.Mocksender
// and device.Mockreceiver), with AnyTimes expectations: a session's loop reads
// at moments no test can establish. deviceDouble only groups them with the
// closures that give them their behaviour, the way CONTRIBUTING's "Test
// doubles" section asks of a type standing in for a generated one.

// deviceDouble is a sender and receiver mock scripted to answer whatever is
// written to it.
//
// Safe for the loop and the test to use at once: every field below mu is read
// and written under it.
type deviceDouble struct {
	// out and in are what a session talks to. NewTestSession takes them
	// directly.
	out *device.Mocksender
	in  *device.Mockreceiver

	mu sync.Mutex
	// replies go out one for each frame the session writes, the way a device
	// answers what it is asked rather than before.
	replies [][]byte
	// ready is what the next reads hand back.
	ready [][]byte
	// sent is everything the session wrote.
	sent [][]byte
	// writeErr fails every write.
	writeErr error
	// readErr fails every read with nothing ready, once failAfter frames have
	// been written.
	readErr   error
	failAfter int
	// partial comes back beside every frame a read hands over: bytes that
	// arrived with a timeout.
	partial error
	// reads is how many times the session read.
	reads int
	// onWrite runs after every write the device took, so a test can act
	// partway through a message.
	onWrite func()
	// ackValue is the last acknowledgement value handed out on a channel, and
	// acked how many of its data frames have earned one, so it can advance by
	// each payload's length and stop counting once a limit is scripted.
	ackValue map[string]uint32
	acked    map[string]int
	// ackLimit caps how many of a channel's data frames earn an automatic
	// acknowledgement; a channel absent from the map earns one for every
	// frame. ackDivert is what the first frame past the limit gets instead of
	// silence, when one is scripted.
	ackLimit  map[string]int
	ackDivert map[string][]byte
	// autoAcked is what the device answers a data frame with automatically,
	// served after ready. Never counted by pending: it is not a scripted
	// reply, and a test that waits for scripted replies to drain must not see
	// pacing as one still outstanding.
	autoAcked [][]byte
	// events records, in order, "write" when a data-channel chunk with a
	// payload is written and "ack" when its automatic acknowledgement is
	// served to a read, so a test can prove chunk N+1 is never written before
	// chunk N's acknowledgement is served, not merely that every chunk
	// eventually goes out.
	events []string
	// noisy is handed back on every read with nothing ready: a device that
	// never goes quiet.
	noisy []byte
	// holdFor keeps what is ready back until that long after the first read:
	// a device that answers, but late.
	holdFor time.Duration
	first   time.Time
	// wake tells a read that is waiting that something is ready.
	wake chan struct{}
}

// newDeviceDouble wires a sender and a receiver mock to a device's behaviour.
// Fields are set before a session is built over it.
func newDeviceDouble(
	ctrl *gomock.Controller,
) *deviceDouble {
	d := &deviceDouble{wake: make(chan struct{}, 1)}

	d.out = device.NewMocksender(ctrl)
	d.out.EXPECT().Write(gomock.Any()).DoAndReturn(d.write).AnyTimes()

	d.in = device.NewMockreceiver(ctrl)
	d.in.EXPECT().ReadContext(gomock.Any(), gomock.Any()).DoAndReturn(d.read).AnyTimes()

	return d
}

// write records what the session sent, fails it when writeErr is set, paces
// it the way a device does, and lets the next reply go.
func (d *deviceDouble) write(
	p []byte,
) (int, error) {
	d.mu.Lock()

	if d.writeErr != nil {
		err := d.writeErr
		d.mu.Unlock()

		return 0, err
	}

	d.sent = append(d.sent, append([]byte(nil), p...))
	d.autoAck(p)

	if len(d.replies) > 0 {
		d.ready = append(d.ready, d.replies[0])
		d.replies = d.replies[1:]
	}

	hook := d.onWrite
	d.mu.Unlock()

	d.signal()

	if hook != nil {
		hook()
	}

	return len(p), nil
}

// autoAck makes ready the device's own answer to a chunk of a write the
// session sent: an acknowledgement on the data channel whose value advances
// by the payload's length, the way a real device paces the sender. A channel
// scripted with stopAckingAfter earns that many and then goes quiet, saying
// insteadOfAck once first when one is scripted. The caller holds mu.
//
// Only the data channel: pacing is a property of the write stream, which
// always goes out there, and a bare call elsewhere waits on its reply, not on
// an acknowledgement. Acking one too would answer a request nobody scripted a
// reply for, and cost it a read that no test expects.
func (d *deviceDouble) autoAck(
	p []byte,
) {
	f, _, err := wire.DecodeFrame(p)
	if err != nil || !f.CarriesData() || len(f.Payload) == 0 {
		return
	}

	name := device.ChannelOf(f)
	if name != device.DataChannel {
		return
	}

	d.events = append(d.events, "write")

	if d.acked == nil {
		d.acked = map[string]int{}
	}

	n := d.acked[name]

	if limit, capped := d.ackLimit[name]; capped && n >= limit {
		if n == limit {
			if frame := d.ackDivert[name]; frame != nil {
				d.autoAcked = append(d.autoAcked, frame)
			}

			d.acked[name] = limit + 1
		}

		return
	}

	d.acked[name] = n + 1

	if d.ackValue == nil {
		d.ackValue = map[string]uint32{}
	}

	value := d.ackValue[name]
	if value == 0 {
		value = ackBase
	}

	value += uint32(len(f.Payload))
	d.ackValue[name] = value

	d.autoAcked = append(d.autoAcked, device.AckFrameFor(name, value))
}

// stopAckingAfter makes a channel go quiet once it has acknowledged n of its
// data frames: a pedal whose receive window has filled.
func (d *deviceDouble) stopAckingAfter(
	channel string,
	n int,
) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.ackLimit == nil {
		d.ackLimit = map[string]int{}
	}

	d.ackLimit[channel] = n
}

// insteadOfAck makes the first data frame past a channel's ack limit answered
// with frame rather than silence: a chunk released by something that was not
// its own acknowledgement, the way a hardware trace showed a control-channel
// frame doing.
func (d *deviceDouble) insteadOfAck(
	channel string,
	frame []byte,
) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.ackDivert == nil {
		d.ackDivert = map[string][]byte{}
	}

	d.ackDivert[channel] = frame
}

// read hands back what is ready, or waits the way a real endpoint does: until
// something is, or until the read's context ends.
func (d *deviceDouble) read(
	ctx context.Context,
	p []byte,
) (int, error) {
	d.mu.Lock()
	d.reads++

	if d.first.IsZero() {
		d.first = time.Now()
	}

	d.mu.Unlock()

	for {
		n, wait, done, err := d.next(p)
		if done {
			return n, err
		}

		if !d.await(ctx, wait) {
			return 0, ctx.Err()
		}
	}
}

// next is what one read gets, if anything, and otherwise how long it may be
// worth waiting before looking again.
func (d *deviceDouble) next(
	p []byte,
) (int, time.Duration, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	held := d.holdFor - time.Since(d.first)

	if held <= 0 {
		if len(d.ready) > 0 {
			frame := d.ready[0]
			d.ready = d.ready[1:]

			return copy(p, frame), 0, true, d.partial
		}

		if len(d.autoAcked) > 0 {
			frame := d.autoAcked[0]
			d.autoAcked = d.autoAcked[1:]
			d.events = append(d.events, "ack")

			return copy(p, frame), 0, true, d.partial
		}
	}

	if d.readErr != nil && len(d.sent) >= d.failAfter {
		return 0, 0, true, d.readErr
	}

	if d.noisy != nil {
		return copy(p, d.noisy), 0, true, nil
	}

	return 0, held, false, nil
}

// await waits for something to be ready, for a hold to pass, or for ctx to
// end, and reports whether it is worth looking again.
func (d *deviceDouble) await(
	ctx context.Context,
	held time.Duration,
) bool {
	var hold <-chan time.Time

	if held > 0 {
		timer := time.NewTimer(held)
		defer timer.Stop()

		hold = timer.C
	}

	select {
	case <-ctx.Done():
		return false
	case <-d.wake:
	case <-hold:
	}

	return true
}

// signal wakes a read that is waiting.
func (d *deviceDouble) signal() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// tell makes the device say something unasked, now.
func (d *deviceDouble) tell(
	frames ...[]byte,
) {
	d.mu.Lock()
	d.ready = append(d.ready, frames...)
	d.mu.Unlock()

	d.signal()
}

// frames is everything the session has written so far.
func (d *deviceDouble) frames() [][]byte {
	d.mu.Lock()
	defer d.mu.Unlock()

	return append([][]byte(nil), d.sent...)
}

// eventLog is every data-channel chunk write and served acknowledgement, in
// the order they happened.
func (d *deviceDouble) eventLog() []string {
	d.mu.Lock()
	defer d.mu.Unlock()

	return append([]string(nil), d.events...)
}

// pending is how many scripted frames nobody has read yet.
func (d *deviceDouble) pending() int {
	d.mu.Lock()
	defer d.mu.Unlock()

	return len(d.replies) + len(d.ready)
}

// readCount is how many times the session read.
func (d *deviceDouble) readCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.reads
}

// ended waits for a session's loop to end on its own, and fails the test
// rather than hanging when it never does.
func ended(
	t *testing.T,
	session *device.Session,
) {
	t.Helper()

	select {
	case <-session.Dead():
	case <-time.After(10 * time.Second):
		t.Fatal("the read loop never ended")
	}
}

// answers scripts a device to reply with each of the given frames in turn,
// one for each frame it is sent.
func answers(
	ctrl *gomock.Controller,
	frames ...[]byte,
) *deviceDouble {
	d := newDeviceDouble(ctrl)
	d.replies = frames

	return d
}

// unasked scripts a device that says each of the given frames straight away,
// before it is asked anything.
func unasked(
	ctrl *gomock.Controller,
	frames ...[]byte,
) *deviceDouble {
	d := newDeviceDouble(ctrl)
	d.ready = frames

	return d
}

// late scripts a device that says nothing until after has passed since it was
// first read, and then replies with each of the given frames in turn.
func late(
	ctrl *gomock.Controller,
	after time.Duration,
	frames ...[]byte,
) *deviceDouble {
	d := answers(ctrl, frames...)
	d.holdFor = after

	return d
}

// readFails scripts a device whose read fails outright.
func readFails(
	ctrl *gomock.Controller,
	err error,
) *deviceDouble {
	return readFailsAfter(ctrl, err, 0)
}

// readFailsAfter scripts a device whose reads fail once it has been sent n
// frames and has nothing left to say.
func readFailsAfter(
	ctrl *gomock.Controller,
	err error,
	n int,
) *deviceDouble {
	d := newDeviceDouble(ctrl)
	d.readErr, d.failAfter = err, n

	return d
}

// writeFails scripts a device whose write fails outright.
func writeFails(
	ctrl *gomock.Controller,
	err error,
) *deviceDouble {
	d := newDeviceDouble(ctrl)
	d.writeErr = err

	return d
}
