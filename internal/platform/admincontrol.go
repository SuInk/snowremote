package platform

import "errors"

// AdminState is how far this computer lets SnowRemote reach what Windows keeps from ordinary apps: the
// windows of programs run as administrator, the prompt that allows one, and the lock screen.
type AdminState int

const (
	AdminUnsupported AdminState = iota // not Windows, or a run that isn't the installed app
	AdminOff
	AdminOn
	AdminBroken // turned on, but its service is not running or the app moved
	AdminUpdate // the installed service still supports same-session control
)

// ErrAdminDeclined is Windows' own prompt answered with no.
var ErrAdminDeclined = errors.New("declined")

// ErrInputBlocked asks the host to refresh its authenticated snapshot. Do not replay the input.
var ErrInputBlocked = errors.New("Windows blocked remote input")
