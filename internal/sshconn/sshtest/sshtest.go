// Package sshtest is an SSH server for tests: it signs in with a password or one public key, and
// its shell says "welcome" and echoes what is typed, upper-cased.
package sshtest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"

	"golang.org/x/crypto/ssh"
)

// Server is a running test server on 127.0.0.1.
type Server struct {
	Addr string
	Port int

	password string
	allowed  ssh.PublicKey
	ln       net.Listener

	mu      sync.Mutex
	resized []string

	// Exec is what a command run on the server prints (any command), for stats.
	Exec string
}

// Start starts a server that takes password (unless "") or the key allowed (unless nil).
func Start(password string, allowed ssh.PublicKey) (*Server, error) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	hostKey, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, err
	}
	s := &Server{password: password, allowed: allowed}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if s.password != "" && string(pw) == s.password {
				return nil, nil
			}
			return nil, errors.New("no")
		},
		PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if s.allowed != nil && bytes.Equal(k.Marshal(), s.allowed.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("no")
		},
	}
	cfg.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s.ln = ln
	s.Addr = "127.0.0.1"
	s.Port = ln.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c, cfg)
		}
	}()
	return s, nil
}

// Close stops the server.
func (s *Server) Close() { _ = s.ln.Close() }

// Resized are the window sizes the client asked for, as "colsxrows".
func (s *Server) Resized() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.resized...)
}

func (s *Server) serve(c net.Conn, cfg *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go func() {
			for r := range creqs {
				switch r.Type {
				case "pty-req", "shell", "env":
					_ = r.Reply(true, nil)
					if r.Type == "shell" {
						go func() {
							_, _ = io.WriteString(ch, "welcome\r\n")
							buf := make([]byte, 256)
							for {
								n, err := ch.Read(buf)
								if n > 0 {
									_, _ = ch.Write(bytes.ToUpper(buf[:n]))
								}
								if err != nil {
									_ = ch.Close()
									return
								}
							}
						}()
					}
				case "exec":
					_ = r.Reply(true, nil)
					_, _ = io.WriteString(ch, s.Exec)
					_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
					_ = ch.Close()
				case "window-change":
					var wc struct{ W, H, PW, PH uint32 }
					_ = ssh.Unmarshal(r.Payload, &wc)
					s.mu.Lock()
					s.resized = append(s.resized, strconv.Itoa(int(wc.W))+"x"+strconv.Itoa(int(wc.H)))
					s.mu.Unlock()
				default:
					_ = r.Reply(false, nil)
				}
			}
		}()
	}
}
