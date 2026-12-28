package securechan

import (
	"crypto/rand"
	"errors"
	"strconv"
	"strings"

	"github.com/gorilla/websocket"
	"github.com/xdg-go/scram"
)

// SCRAM-SHA-256-PLUS (RFCs 5802, 7677, 9266) proves knowledge of a
// pairing code to both devices without transmitting it, even inside TLS.
const (
	pairingUser       = "anyremote"
	pairingIterations = 65536
	maxSCRAM          = 4096
)

var ErrPairing = errors.New("pairing proof rejected")

func (c *Channel) ProvePIN(code string) error {
	if code == "" {
		return ErrPairing
	}
	state := c.conn.ConnectionState()
	cb, err := scram.NewTLSExporterBinding(&state)
	if err != nil {
		return err
	}
	client, err := scram.SHA256.NewClient(pairingUser, code, "")
	if err != nil {
		return err
	}
	conv := client.NewConversationWithChannelBinding(cb)
	msg, err := conv.Step("")
	if err != nil {
		return err
	}
	for i := 0; i < 2; i++ {
		if err = c.WriteMessage(websocket.TextMessage, []byte(msg)); err != nil {
			return err
		}
		reply, err := c.readText(maxSCRAM)
		if err != nil {
			return err
		}
		if i == 0 {
			// Bound PBKDF2 work before handing the server's challenge to SCRAM.
			parts := strings.Split(string(reply), ",")
			if len(parts) != 3 || parts[2] != "i="+strconv.Itoa(pairingIterations) {
				return ErrPairing
			}
		}
		msg, err = conv.Step(string(reply))
		if err != nil {
			return ErrPairing
		}
	}
	if !conv.Valid() {
		return ErrPairing
	}
	return nil
}

func (c *Channel) VerifyPIN(code string) error {
	if code == "" {
		return ErrPairing
	}
	state := c.conn.ConnectionState()
	cb, err := scram.NewTLSExporterBinding(&state)
	if err != nil {
		return err
	}
	server, err := scram.SHA256.NewServer(func(user string) (scram.StoredCredentials, error) {
		if user != pairingUser {
			return scram.StoredCredentials{}, ErrPairing
		}
		client, err := scram.SHA256.NewClient(user, code, "")
		if err != nil {
			return scram.StoredCredentials{}, err
		}
		var salt [16]byte
		if _, err = rand.Read(salt[:]); err != nil {
			return scram.StoredCredentials{}, err
		}
		return client.GetStoredCredentialsWithError(scram.KeyFactors{Salt: string(salt[:]), Iters: pairingIterations})
	})
	if err != nil {
		return err
	}
	conv := server.NewConversationWithChannelBindingRequired(cb)
	for i := 0; i < 2; i++ {
		msg, err := c.readText(maxSCRAM)
		if err != nil {
			return err
		}
		reply, err := conv.Step(string(msg))
		if err != nil || (i == 1 && !conv.Valid()) {
			return ErrPairing
		}
		if err = c.WriteMessage(websocket.TextMessage, []byte(reply)); err != nil {
			return err
		}
	}
	return nil
}
