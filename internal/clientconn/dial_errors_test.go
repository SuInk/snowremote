package clientconn

import (
	"errors"
	"fmt"
	"io"
	"testing"
)

func TestDescribeDialError(t *testing.T) {
	restarting := "连接失败：远端电脑上的 SnowRemote 可能正在重启"
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{io.ErrUnexpectedEOF, restarting},
		{fmt.Errorf("handshake: %w", io.EOF), restarting},
		{errors.New("read tcp: connection reset by peer"), restarting},
		{errors.New("dial tcp: connection refused"), "连接失败：远端电脑未运行 SnowRemote"},
		{errors.New("dial tcp: i/o timeout"), "连接失败：无法连接到远端电脑"},
		{errors.New("something else"), ""},
	} {
		if got := DescribeDialError(c.err); got != c.want {
			t.Errorf("%v: %q, want %q", c.err, got, c.want)
		}
	}
}
