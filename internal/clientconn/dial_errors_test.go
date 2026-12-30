package clientconn

import (
	"errors"
	"fmt"
	"io"
	"testing"
)

func TestDescribeDialError(t *testing.T) {
	restarting := "连不上：电脑上的 SnowRemote 可能正在重启"
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{io.ErrUnexpectedEOF, restarting},
		{fmt.Errorf("handshake: %w", io.EOF), restarting},
		{errors.New("read tcp: connection reset by peer"), restarting},
		{errors.New("dial tcp: connection refused"), "连不上：电脑上的 SnowRemote 没在运行"},
		{errors.New("dial tcp: i/o timeout"), "连不上：电脑没有回应。可能关机了、不在这个网络里，或被防火墙挡住了"},
		{errors.New("something else"), ""},
	} {
		if got := DescribeDialError(c.err); got != c.want {
			t.Errorf("%v: %q, want %q", c.err, got, c.want)
		}
	}
}
