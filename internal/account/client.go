package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client is the apps' side of the API.
type Client struct {
	BaseURL string // the service's URL, e.g. https://account.example.com
	HTTP    *http.Client
}

// ErrUnreachable means the service could not be reached at all.
var ErrUnreachable = errors.New("连不上服务，请检查网络")

func (c *Client) call(ctx context.Context, method, path, _ string, body, out any) error {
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
			return errors.New("服务返回的内容看不懂，App 可能需要更新")
		}
		return nil
	}
	var e struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&e)
	if e.Error == "" {
		e.Error = fmt.Sprintf("服务出错（HTTP %d）", resp.StatusCode)
	}
	return &Error{Status: resp.StatusCode, Msg: e.Error}
}

// Announcements are the ones the app on platform (as in AnnouncementPlatforms) shows now, newest first.
func (c *Client) Announcements(ctx context.Context, platform string) ([]AnnouncementView, error) {
	var out struct {
		Announcements []AnnouncementView `json:"announcements"`
	}
	err := c.call(ctx, http.MethodGet, "/v1/announcements?platform="+url.QueryEscape(platform), "", nil, &out)
	return out.Announcements, err
}

// SendFeedback submits user feedback. Works without authentication.
func (c *Client) SendFeedback(ctx context.Context, f FeedbackView) error {
	return c.call(ctx, http.MethodPost, "/v1/feedback", "", f, nil)
}
