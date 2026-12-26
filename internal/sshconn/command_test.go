package sshconn

import (
	"errors"
	"testing"
)

func TestParseTarget(t *testing.T) {
	for text, want := range map[string]Target{
		"ssh root@example.com":                                         {Addr: "example.com", User: "root", Command: true},
		"  $ ssh -p 2222 root@example.com\n":                           {Addr: "example.com", Port: 2222, User: "root", Command: true},
		"ssh root@example.com -p 2222":                                 {Addr: "example.com", Port: 2222, User: "root", Command: true},
		"ssh -p2222 -l me 10.0.0.5":                                    {Addr: "10.0.0.5", Port: 2222, User: "me", Command: true},
		"ssh -4vp 2222 me@box uptime":                                  {Addr: "box", Port: 2222, User: "me", Command: true},
		`ssh -i "~/My Keys/aws.pem" ubuntu@ec2.example.com`:            {Addr: "ec2.example.com", User: "ubuntu", KeyFile: "aws.pem", Command: true},
		"ssh -o Port=2200 -o 'User me' -oStrictHostKeyChecking=no nas": {Addr: "nas", Port: 2200, User: "me", Command: true},
		"ssh -L 8080:localhost:80 -N me@box":                           {Addr: "box", User: "me", Command: true},
		"ssh me@2001:db8::1":                                           {Addr: "2001:db8::1", User: "me", Command: true},
		"ssh nas":                                                      {Addr: "nas", Command: true},
		"ssh://me@example.com:2222/":                                   {Addr: "example.com", Port: 2222, User: "me"},
		"me@example.com:2222":                                          {Addr: "example.com", Port: 2222, User: "me"},
		"me@[2001:db8::1]:2222":                                        {Addr: "2001:db8::1", Port: 2222, User: "me"},
		"me@example.com":                                               {Addr: "example.com", User: "me"},
	} {
		if got, err := ParseTarget(text); err != nil || got != want {
			t.Errorf("%q: %+v %v, want %+v", text, got, err, want)
		}
	}
	for text, want := range map[string]error{
		"":                            ErrNotTarget,
		"192.168.1.10":                ErrNotTarget,
		"nas.local:22":                ErrNotTarget,
		"ssh":                         ErrNotTarget,
		"ssh -p":                      ErrNotTarget,
		"scp a me@box:/tmp":           ErrNotTarget,
		"me@box and more":             ErrNotTarget,
		"ssh 'me@box":                 ErrNotTarget,
		"ssh -p 99999 me@box":         ErrBadAddr,
		"ssh -J hop me@box":           ErrJump,
		"ssh -o ProxyJump=hop me@box": ErrJump,
	} {
		if got, err := ParseTarget(text); !errors.Is(err, want) {
			t.Errorf("%q: %+v %v, want %v", text, got, err, want)
		}
	}
}
