package clientconn

import "strings"

// DescribeDialError says in plain words why a computer could not be reached, or "" when the error
// is not one of the usual network failures (the caller then shows it as it is).
func DescribeDialError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection refused"):
		return "连不上：电脑上的 SnowRemote 没在运行"
	case strings.HasSuffix(msg, "EOF"), strings.Contains(msg, "connection reset"), strings.Contains(msg, "broken pipe"):
		return "连不上：电脑上的 SnowRemote 可能正在重启"
	case strings.Contains(msg, "i/o timeout"), strings.Contains(msg, "no route to host"),
		strings.Contains(msg, "host is down"), strings.Contains(msg, "network is unreachable"),
		strings.Contains(msg, "deadline exceeded"):
		return "连不上：电脑没有回应。可能关机了、不在这个网络里，或被防火墙挡住了"
	}
	return ""
}
