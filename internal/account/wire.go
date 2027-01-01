// Package account implements client requests for sign-in, announcements, feedback and activity.
package account

import (
	"regexp"
	"time"
)

type Error struct {
	Status int
	Msg    string
	// Merge is set when a way to sign in can't be added because another account has it: that account
	// could be merged into this one.
	Merge *MergeOffer
}

type AnnouncementView struct {
	IsReply bool   `json:"is_reply,omitempty"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	// Body is Markdown for the console, and for the apps its words alone.
	Body string `json:"body"`
	// MD is the body as Markdown, for the apps, and Blocks the body read.
	MD        string              `json:"md,omitempty"`
	Blocks    []AnnouncementBlock `json:"blocks,omitempty"`
	Link      string              `json:"link,omitempty"`
	Platforms []string            `json:"platforms,omitempty"`
	Notify    bool                `json:"notify"`
	CreatedAt int64               `json:"created_at"`           // Unix seconds
	ExpiresAt int64               `json:"expires_at,omitempty"` // Unix seconds; 0: until deleted
}

type AnnouncementBlock struct {
	Kind   string            `json:"kind"`             // "text", "heading", "code", "image" or "rule"
	Level  int               `json:"level,omitempty"`  // a heading's, 1 to 6
	Indent int               `json:"indent,omitempty"` // how many lists it is in
	Marker string            `json:"marker,omitempty"` // "•" or "2.", before a list item's first block
	Quote  bool              `json:"quote,omitempty"`
	Runs   []AnnouncementRun `json:"runs,omitempty"` // of text and headings
	Text   string            `json:"text,omitempty"` // code, or what an image shows
	URL    string            `json:"url,omitempty"`  // an image's
}

type AnnouncementRun struct {
	Text   string `json:"text"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Strike bool   `json:"strike,omitempty"`
	Code   bool   `json:"code,omitempty"`
	URL    string `json:"url,omitempty"`
}

type FeedbackFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

type FeedbackView struct {
	Attachments []FeedbackFile `json:"attachments,omitempty"`
	InboxToken  string         `json:"inbox_token,omitempty"`
	ID          string         `json:"id"`
	AccountID   string         `json:"account_id,omitempty"`
	DeviceID    string         `json:"device_id,omitempty"`
	Platform    string         `json:"platform,omitempty"`
	Version     string         `json:"version,omitempty"`
	Category    string         `json:"category"`
	Message     string         `json:"message"`
	Contact     string         `json:"contact,omitempty"`
	IP          string         `json:"ip,omitempty"`
	CreatedAt   int64          `json:"created_at"`
}

type activityReport struct {
	Install  string `json:"install"`
	Platform string `json:"platform"`
	Version  string `json:"version"`
	SignedIn *bool  `json:"signed_in"`
}

var installPattern = regexp.MustCompile("^[a-f0-9]{32}$")
var versionPattern = regexp.MustCompile(`^[0-9]{1,5}\.[0-9]{1,5}\.[0-9]{1,5}([+-][a-zA-Z0-9.-]{1,16})?$`)

func (e *Error) Error() string { return e.Msg }

func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Status == e.Status && t.Msg == e.Msg
}

func ActivityDay(t time.Time) int { return int(t.Add(8*time.Hour).Unix() / 86400) }
