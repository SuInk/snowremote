//go:build !ios && !js && !windows && !darwin && !linux

package ptymgr

func (u *unixPTY) AgentActive() (agent, remote bool) { return false, false }
