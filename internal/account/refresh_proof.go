package account

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"
	"time"

	"anyremote/internal/devicechain"
)

const refreshDomain = "snowremote/refresh/v1"

type refreshProof struct {
	TS  int64           `json:"ts"`
	Sig devicechain.Sig `json:"sig"`
}

func refreshMessage(token string, ts int64, follow bool) []byte {
	return []byte(fmt.Sprintf("%x\n%d\n%t", sha256.Sum256([]byte(strings.TrimSpace(token))), ts, follow))
}

// RefreshSigned proves the same device can recover a lost rotation response.
// Previous servers ignore the extra field and return a normal rotation.
func (c *Client) RefreshSigned(ctx context.Context, token string, signer *devicechain.Signer) (RefreshResult, error) {
	ts := time.Now().Unix()
	sig, err := signer.SignMessage(refreshDomain, refreshMessage(token, ts, true))
	if err != nil {
		return RefreshResult{}, err
	}
	var out RefreshResult
	err = c.call(ctx, http.MethodPost, "/v1/token/refresh", "", map[string]any{"refresh_token": token, "follow_merge": true, "proof": refreshProof{TS: ts, Sig: sig}}, &out)
	return out, err
}
