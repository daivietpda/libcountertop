package sendspin

import (
	"encoding/binary"
	"testing"

	"github.com/Sendspin/sendspin-go/pkg/protocol"
)

func pcmChunk(at int64, frames int, value int16) protocol.AudioChunk {
	data := make([]byte, frames*Channels*2)
	for i := range frames * Channels {
		binary.LittleEndian.PutUint16(data[i*2:], uint16(value))
	}
	return protocol.AudioChunk{Timestamp: at, Data: data}
}

func TestAudioBeforeTheFirstClockSyncIsHeldThenPlayed(t *testing.T) {
	dec, err := newPCMDecoder(16)
	if err != nil {
		t.Fatal(err)
	}
	o := playing(t)
	s := &Session{out: o, dec: dec}

	s.heard(pcmChunk(microsFor(0), 480, 7))
	s.heard(pcmChunk(microsFor(480), 480, 8))
	if got := o.QueuedMs(); got != 0 {
		t.Fatalf("%d ms reached the speaker before the clock had synced", got)
	}

	s.offset.Store(true)
	s.heard(pcmChunk(microsFor(960), 480, 9))
	if got := o.QueuedMs(); got != 30 {
		t.Fatalf("queued %d ms after the sync, want all 30", got)
	}
	got := rendered(o, 1000, 1440)
	for i, want := range []int16{7, 8, 9} {
		if v := got[i*480*Channels]; v != want {
			t.Errorf("chunk %d starts with %d, want %d", i, v, want)
		}
	}
	if s.early != nil || s.held != 0 {
		t.Error("held audio is still kept after it was played")
	}
}

func TestAClearedStreamDropsTheAudioItHeld(t *testing.T) {
	dec, err := newPCMDecoder(16)
	if err != nil {
		t.Fatal(err)
	}
	o := playing(t)
	s := &Session{
		out:    o,
		dec:    dec,
		client: &protocol.Client{AudioChunks: make(chan protocol.AudioChunk)},
	}
	s.heard(pcmChunk(microsFor(0), 480, 7))
	s.cleared()

	s.offset.Store(true)
	s.heard(pcmChunk(microsFor(480), 480, 8))
	if got := o.QueuedMs(); got != 10 {
		t.Errorf("queued %d ms, want only the 10 ms sent after the clear", got)
	}
}
