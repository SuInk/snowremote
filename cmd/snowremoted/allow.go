package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"anyremote/internal/auth"
	"anyremote/internal/host"
)

// Nobody sits at a computer that runs snowremoted, so a new device is let in from its shell: the service
// writes the question to a file in its configuration directory, and "snowremoted allow <code>" or
// "snowremoted deny" answers it with another. Only this user (0600) can write either, who could as
// well edit the list of devices.

const (
	askFile    = "pairing_request.json"
	answerFile = "pairing_answer.json"
)

type pendingAsk struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	Code     string `json:"code"`
}

type pendingAnswer struct {
	DeviceID string `json:"device_id"`
	Code     string `json:"code"`
	Allow    bool   `json:"allow"`
}

// approver asks through dir's files and waits for the answer.
func approver(dir string) host.PairingApprover {
	ask, answer := filepath.Join(dir, askFile), filepath.Join(dir, answerFile)
	_ = os.Remove(ask) // left by a run that was killed
	return func(ctx context.Context, r host.PairingRequest) bool {
		_ = os.Remove(answer)
		q := pendingAsk{DeviceID: r.DeviceID, Name: plainName(r.DeviceName), Code: r.Code}
		if err := writeJSON(ask, q); err != nil {
			log.Printf("asking about a new device: %v", err)
			return false
		}
		defer os.Remove(ask)
		defer os.Remove(answer)
		log.Printf("%q wants to control this computer and shows the code %s. If it is yours: snowremoted allow %s", q.Name, q.Code, q.Code)
		t := time.NewTicker(300 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return false
			case <-t.C:
				var a pendingAnswer
				if readJSON(answer, &a) == nil && a.DeviceID == q.DeviceID && a.Code == q.Code {
					return a.Allow
				}
			}
		}
	}
}

// answerCommand is "snowremoted allow <code>" and "snowremoted deny"; it returns the exit code.
func answerCommand(allow bool, args []string) int {
	fs := flag.NewFlagSet("snowremoted allow", flag.ExitOnError)
	dir := fs.String("config-dir", "", "The configuration directory the service runs with")
	_ = fs.Parse(args)
	if *dir == "" {
		*dir = auth.DefaultConfigDir()
	}
	var q pendingAsk
	if readJSON(filepath.Join(*dir, askFile), &q) != nil {
		fmt.Fprintln(os.Stderr, "No device is asking. Tap this computer on the phone first, then run this within two minutes.")
		return 1
	}
	if allow && fs.Arg(0) != q.Code {
		fmt.Fprintf(os.Stderr, "%q is asking. If the phone shows the code %s, run: snowremoted allow %s\n", q.Name, q.Code, q.Code)
		return 1
	}
	if err := writeJSON(filepath.Join(*dir, answerFile), pendingAnswer{DeviceID: q.DeviceID, Code: q.Code, Allow: allow}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if allow {
		fmt.Printf("Allowed %q.\n", q.Name)
	} else {
		fmt.Printf("Refused %q.\n", q.Name)
	}
	return 0
}

// plainName is a name a stranger wrote, fit for a terminal: one short line, no control characters.
func plainName(n string) string {
	n = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, n)), " ")
	if r := []rune(n); len(r) > 32 {
		n = string(r[:32])
	}
	return n
}

// writeJSON writes whole or not at all: the other side polls for the file.
func writeJSON(path string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}
