package clientconn

import "strings"

// Structured dial failure kinds returned by ClassifyDialError.
const (
	DialErrAppNotRunning = "app_not_running"
	DialErrAppRestarting = "app_restarting"
	DialErrUnreachable   = "host_unreachable"
)

// ClassifyDialError identifies the kind of transport failure when dialing a remote host,
// or "" when err does not match a known network failure class.
func ClassifyDialError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection refused"):
		return DialErrAppNotRunning
	case strings.HasSuffix(msg, "EOF"), strings.Contains(msg, "connection reset"), strings.Contains(msg, "broken pipe"):
		return DialErrAppRestarting
	case strings.Contains(msg, "i/o timeout"), strings.Contains(msg, "no route to host"),
		strings.Contains(msg, "host is down"), strings.Contains(msg, "network is unreachable"),
		strings.Contains(msg, "deadline exceeded"):
		return DialErrUnreachable
	}
	return ""
}

// DialErrorMessage returns the plain description (without a "连接失败：" prefix) for a dial error code.
func DialErrorMessage(kind string) string {
	switch kind {
	case DialErrAppNotRunning:
		return "远端电脑未运行 SnowRemote"
	case DialErrAppRestarting:
		return "远端电脑上的 SnowRemote 可能正在重启"
	case DialErrUnreachable:
		return "无法连接到远端电脑"
	}
	return ""
}

// DescribeDialError says in plain words why a computer could not be reached, or "" when the error
// is not one of the usual network failures (the caller then shows it as it is).
func DescribeDialError(err error) string {
	if msg := DialErrorMessage(ClassifyDialError(err)); msg != "" {
		return "连接失败：" + msg
	}
	return ""
}
