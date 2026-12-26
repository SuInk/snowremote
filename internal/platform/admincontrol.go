package platform

import "errors"

// AdminState is how far this computer lets AnyRemote reach what Windows keeps from ordinary apps: the
// windows of programs run as administrator, the prompt that allows one, and the lock screen.
type AdminState int

const (
	AdminUnsupported AdminState = iota // not Windows, or a run that isn't the installed app
	AdminOff
	AdminOn
	AdminBroken // turned on, but its service doesn't run or is from an older version: turn it on again
)

// ErrAdminDeclined is Windows' own prompt answered with no.
var ErrAdminDeclined = errors.New("declined")
