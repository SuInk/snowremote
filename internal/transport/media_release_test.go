package transport

import (
	"encoding/binary"
	"testing"
	"time"
)

func TestSettledPacketsReleasePayload(t *testing.T) {
	now := time.Now()
	s := &mediaSender{start: now, seq: 5, low: 1, rtt: time.Second, next: make(map[uint32]uint32)}
	for i := uint32(1); i <= 5; i++ {
		s.ring[i] = mediaSent{seq: i, open: true, at: now, p: &mediaPkt{kind: mediaData, body: make([]byte, mediaChunk), born: now}}
	}
	report := make([]byte, mediaReportHead)
	binary.BigEndian.PutUint32(report, 5)
	report[16] = 0b10001 // 1 and 5 received, 2 lost, 3 and 4 still in flight
	retry := s.ring[2].p
	s.onReport(report)
	if s.low != 3 || s.ring[1].p != nil || s.ring[2].p != nil || s.ring[5].p != nil || s.ring[3].p == nil || s.ring[4].p == nil {
		t.Fatal("incorrect payload lifetime after report")
	}
	if len(s.again) != 1 || s.again[0] != retry {
		t.Fatal("lost resend")
	}
	s.onReport(report)
	if s.toldN != 3 || len(s.again) != 1 {
		t.Fatal("duplicate report counted twice")
	}
	s.overdue(now.Add(3 * time.Second))
	if s.ring[3].p != nil || s.ring[4].p != nil {
		t.Fatal("expired payloads retained")
	}
}
