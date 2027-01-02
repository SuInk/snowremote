// Package sshtest is an SSH server for tests: it signs in with a password or one public key, and
// its shell says "welcome" and echoes what is typed, upper-cased, until a line is "exit".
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
	conns   map[net.Conn]bool
	served  int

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
			s.mu.Lock()
			want := s.password
			s.mu.Unlock()
			if want != "" && string(pw) == want {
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

// Close stops the server: nobody can connect any more. Open connections stay.
func (s *Server) Close() { _ = s.ln.Close() }

// Drop cuts every open connection, as a network that goes away does.
func (s *Server) Drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.Close()
	}
}

// Served is how many connections signed in so far.
func (s *Server) Served() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.served
}

// SetPassword changes the password the server takes.
func (s *Server) SetPassword(pw string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.password = pw
}

// Resized are the window sizes the client asked for, as "colsxrows".
func (s *Server) Resized() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.resized...)
}

func (s *Server) serve(c net.Conn, cfg *ssh.ServerConfig) {
	s.mu.Lock()
	if s.conns == nil {
		s.conns = map[net.Conn]bool{}
	}
	s.conns[c] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
	}()
	_, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.served++
	s.mu.Unlock()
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
								if string(bytes.TrimSpace(buf[:n])) == "exit" {
									_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
									_ = ch.Close()
									return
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
					// Let the client finish sending stdin before closing the command channel.
					_, _ = io.Copy(io.Discard, ch)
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
