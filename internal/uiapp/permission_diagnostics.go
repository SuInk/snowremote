package uiapp

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"anyremote/internal/permissionflow"
)

// Match the release identity in scripts/package-ci.sh. This checks the current
// bundle only. macOS does not disclose the identity behind a previous grant.
const macReleaseRequirement = `anchor apple generic and identifier "` + appBundleID + `" and certificate leaf[subject.OU] = "JCFBC7Q2CF"`

func permissionCommand(tool string, args ...string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := exec.CommandContext(ctx, tool, args...).Run()
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), err
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

func commandStatus(name string, code int, err error) string {
	if code >= 0 {
		return fmt.Sprintf("%s %d", name, code)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return name + " · " + tr("操作超时")
	}
	return name + " · " + tr("命令未完成")
}

func signatureStatus(code int, err error) string {
	msg := tr("无法验证签名")
	switch code {
	case 0:
		return ""
	case 1:
		msg = tr("签名校验失败")
	case 3:
		msg = tr("签名有效，但与正式版身份不符")
	}
	return msg + " · " + commandStatus("codesign", code, err)
}

func (a *App) checkPermissionSignature() {
	if a.perms.checkingSignature {
		return
	}
	path := runningBundle()
	if path == "" {
		a.perms.signature = tr("找不到应用包，无法验证签名")
		return
	}
	a.perms.checkingSignature = true
	a.perms.signature = ""
	go func() {
		code, err := permissionCommand("/usr/bin/codesign", "--verify", "--strict", "-R="+macReleaseRequirement, path)
		a.runUI(func() {
			a.perms.checkingSignature = false
			a.perms.signature = signatureStatus(code, err)
		})
	}()
}

func permissionStatusLabel(ok bool, status permissionflow.Status, failed bool) string {
	switch {
	case failed:
		return tr("权限检测失败")
	case ok && status == permissionflow.Denied:
		return tr("应用和系统的检测结果不一致")
	case ok:
		return tr("已授权")
	case status == permissionflow.Restricted:
		return tr("受系统限制")
	default:
		return tr("未检测到授权")
	}
}
