package transport

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"sync"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/srtp/v3"
)

// The authenticated TLS control connection carries fresh, independent SRTP
// parameters for each direction each time the host creates a UDP socket.
// RFC 7714 AEAD_AES_256_GCM uses a 32-byte master key and a 12-byte salt.
const (
	pictureKeySize    = 32
	pictureSaltEnd    = pictureKeySize + 12
	pictureParamsSize = pictureSaltEnd + 4 // SSRC
)

type pictureSRTP struct {
	tx, rx         *srtp.Context
	txSSRC, rxSSRC uint32
	mu             sync.Mutex // reports and keepalives can be sent concurrently
	seq            uint16
}

func newPictureSRTP(params []byte, host bool) (*pictureSRTP, error) {
	if len(params) != 2*pictureParamsSize {
		return nil, errors.New("invalid SRTP parameters")
	}
	out, in := params[:pictureParamsSize], params[pictureParamsSize:]
	if !host {
		out, in = in, out
	}
	const profile = srtp.ProtectionProfileAeadAes256Gcm
	tx, err := srtp.CreateContext(out[:pictureKeySize], out[pictureKeySize:pictureSaltEnd], profile)
	if err != nil {
		return nil, err
	}
	rx, err := srtp.CreateContext(in[:pictureKeySize], in[pictureKeySize:pictureSaltEnd], profile, srtp.SRTPReplayProtection(2048))
	if err != nil {
		return nil, err
	}
	var start [2]byte
	if _, err = rand.Read(start[:]); err != nil {
		return nil, err
	}
	return &pictureSRTP{tx: tx, rx: rx, txSSRC: binary.BigEndian.Uint32(out[pictureSaltEnd:]), rxSSRC: binary.BigEndian.Uint32(in[pictureSaltEnd:]), seq: binary.BigEndian.Uint16(start[:]) & 0x7fff}, nil
}

func (s *pictureSRTP) protect(data []byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := rtp.Header{Version: 2, PayloadType: 96, SSRC: s.txSSRC, SequenceNumber: s.seq, Timestamp: uint32(time.Now().UnixMicro() * 90 / 1000)}
	raw, err := (&rtp.Packet{Header: h, Payload: data}).Marshal()
	if err != nil {
		return nil, err
	}
	sealed, err := s.tx.EncryptRTP(nil, raw, nil)
	if err == nil {
		s.seq++
	}
	return sealed, err
}

func (s *pictureSRTP) unprotect(packet []byte) ([]byte, error) {
	// Accept only this socket's one fixed-format stream. Avoid creating
	// receiver state for arbitrary SSRCs before authenticating the packet.
	if len(packet) < 12 || packet[0] != 0x80 || packet[1] != 96 || binary.BigEndian.Uint32(packet[8:12]) != s.rxSSRC {
		return nil, errors.New("unexpected picture RTP header")
	}
	raw, err := s.rx.DecryptRTP(nil, packet, nil)
	if err != nil {
		return nil, err
	}
	return raw[12:], nil
}
