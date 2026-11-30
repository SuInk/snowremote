package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"anyremote/internal/devicechain"
)

// Client is the apps' side of the API.
type Client struct {
	BaseURL string // the service's URL, e.g. https://account.example.com
	HTTP    *http.Client
}

// ErrUnreachable means the service could not be reached at all.
var ErrUnreachable = errors.New("连不上账号服务，请检查网络")

// IsUnauthorized reports whether err means the token no longer works (sign in again, or refresh).
func IsUnauthorized(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusUnauthorized
}

func (c *Client) call(ctx context.Context, method, path, access string, body, out any) error {
	var rd *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		if out == nil {
			return nil
		}
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return errors.New("账号服务返回的内容看不懂，App 可能需要更新")
		}
		return nil
	}
	var e struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&e)
	if e.Error == "" {
		e.Error = fmt.Sprintf("账号服务出错（HTTP %d）", resp.StatusCode)
	}
	return &Error{Status: resp.StatusCode, Msg: e.Error}
}

func (c *Client) AppleSignIn(ctx context.Context, identityToken, nonce, authCode string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/apple", "", map[string]any{
		"identity_token": identityToken, "nonce": nonce, "authorization_code": authCode, "device": proof,
	}, &out)
	return out, err
}

func (c *Client) StartEmail(ctx context.Context, email string) error {
	return c.call(ctx, http.MethodPost, "/v1/auth/email/start", "", map[string]string{"email": email}, nil)
}

func (c *Client) EmailSignIn(ctx context.Context, email, code string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/email/verify", "", map[string]any{"email": email, "code": code, "device": proof}, &out)
	return out, err
}

func (c *Client) Refresh(ctx context.Context, refreshToken string) (RefreshResult, error) {
	var out RefreshResult
	err := c.call(ctx, http.MethodPost, "/v1/token/refresh", "", map[string]string{"refresh_token": refreshToken}, &out)
	return out, err
}

func (c *Client) SignOut(ctx context.Context, access string) error {
	return c.call(ctx, http.MethodPost, "/v1/auth/signout", access, map[string]any{}, nil)
}

func (c *Client) Me(ctx context.Context, access string) (Me, error) {
	var out Me
	err := c.call(ctx, http.MethodGet, "/v1/me", access, nil, &out)
	return out, err
}

func (c *Client) Chain(ctx context.Context, access string) ([]devicechain.Record, error) {
	var out struct {
		Records []devicechain.Record `json:"records"`
	}
	err := c.call(ctx, http.MethodGet, "/v1/chain", access, nil, &out)
	return out.Records, err
}

func (c *Client) AppendRecord(ctx context.Context, access string, r devicechain.Record) error {
	return c.call(ctx, http.MethodPost, "/v1/chain", access, map[string]any{"record": r}, nil)
}

func (c *Client) Approvals(ctx context.Context, access string) ([]PendingApproval, error) {
	var out struct {
		Approvals []PendingApproval `json:"approvals"`
	}
	err := c.call(ctx, http.MethodGet, "/v1/approvals", access, nil, &out)
	return out.Approvals, err
}

func (c *Client) DenyApproval(ctx context.Context, access, id string) error {
	return c.call(ctx, http.MethodPost, "/v1/approvals/deny", access, map[string]string{"id": id}, nil)
}

func (c *Client) RenameDevice(ctx context.Context, access, deviceID, name string) error {
	return c.call(ctx, http.MethodPost, "/v1/devices/rename", access, map[string]string{"device_id": deviceID, "name": name}, nil)
}

func (c *Client) LinkApple(ctx context.Context, access, identityToken, nonce, authCode string) error {
	return c.call(ctx, http.MethodPost, "/v1/identities/apple", access, map[string]string{
		"identity_token": identityToken, "nonce": nonce, "authorization_code": authCode,
	}, nil)
}

func (c *Client) LinkEmail(ctx context.Context, access, email, code string) error {
	return c.call(ctx, http.MethodPost, "/v1/identities/email", access, map[string]string{"email": email, "code": code}, nil)
}

func (c *Client) DeleteAccount(ctx context.Context, access string) error {
	return c.call(ctx, http.MethodPost, "/v1/account/delete", access, map[string]string{"confirm": "delete"}, nil)
}
