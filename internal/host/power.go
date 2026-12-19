package host

import (
	"log"
	"slices"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// 电源: a device on this computer's account locks it, turns its screens off, puts it to sleep,
// restarts it, shuts it down or logs out.

func (s *Server) powerActions() []string {
	if pc, ok := s.plat.(platform.PowerController); ok {
		return pc.PowerActions()
	}
	return nil
}

func (c *clientConn) power(req protocol.PowerRequest, reqID string) {
	res := protocol.PowerResult{Action: req.Action}
	pc, ok := c.srv.plat.(platform.PowerController)
	switch {
	case !ok || !slices.Contains(pc.PowerActions(), req.Action):
		res.Error = "这台电脑不支持这个操作"
	default:
		log.Printf("power: %s asked by %s", req.Action, c.deviceName)
		// The commands only hand the request over (to loginwindow, pmset, logind) and come back at
		// once, so the answer still leaves before the computer goes.
		if err := pc.Power(req.Action); err != nil {
			res.Error = err.Error()
		} else {
			res.OK = true
		}
	}
	env, _ := protocol.NewEnvelope(protocol.MsgPowerResult, reqID, res)
	_ = c.sendEnvelope(env)
}
