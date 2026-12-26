package clientconn

import (
	"errors"
	"fmt"
	"io"
	"testing"
)

func TestDescribeDialError(t *testing.T) {
	restarting := "连不上：电脑上的 AnyRemote 可能正在重启"
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{io.ErrUnexpectedEOF, restarting},
		{fmt.Errorf("handshake: %w", io.EOF), restarting},
		{errors.New("read tcp: connection reset by peer"), restarting},
		{errors.New("dial tcp: connection refused"), "连不上：电脑上的 AnyRemote 没在运行"},
		{errors.New("dial tcp: i/o timeout"), "连不上：电脑可能关机了，或者不在这个网络里"},
		{errors.New("something else"), ""},
	} {
		if got := DescribeDialError(c.err); got != c.want {
			t.Errorf("%v: %q, want %q", c.err, got, c.want)
		}
	}
}
