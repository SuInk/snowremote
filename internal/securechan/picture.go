package securechan

import (
	"encoding/binary"
	"errors"
)

// NewPictureKeys allocates a fresh SRTP context for each host socket. Only
// the generation number goes on the wire, inside the TLS control channel.
func (c *Channel) NewPictureKeys() (uint64, []byte, error) {
	c.pictureMu.Lock()
	defer c.pictureMu.Unlock()
	gen := c.pictureGeneration + 1
	params, err := c.pictureKeysLocked(gen)
	return gen, params, err
}

// AcceptPictureKeys processes the host's generation on the client read loop.
func (c *Channel) AcceptPictureKeys(generation uint64) ([]byte, error) {
	c.pictureMu.Lock()
	defer c.pictureMu.Unlock()
	return c.pictureKeysLocked(generation)
}

func (c *Channel) pictureKeysLocked(generation uint64) ([]byte, error) {
	if generation <= c.pictureGeneration {
		return nil, errors.New("invalid SRTP generation")
	}
	state := c.conn.ConnectionState()
	// transport.newPictureSRTP takes a key, salt and SSRC per direction.
	params, err := state.ExportKeyingMaterial("EXPORTER-SnowRemote-Picture-SRTP", binary.BigEndian.AppendUint64(nil, generation), 2*(32+12+4))
	if err != nil {
		return nil, err
	}
	c.pictureGeneration = generation
	return params, nil
}
