package uiapp

import (
	"log"

	"anyremote/internal/platform"
)

// 远程声音 on the Mac: the other computer's sound plays while one of its windows or its desktop is
// shown, unless turned off in the window's ⋯ menu.

// wantSound says whether the other computer's sound should play now.
func (a *App) wantSound() bool {
	return !a.settings.SoundOff && a.conn != nil && a.mode == modeWindowStream && a.activeWindow != nil &&
		(a.localSoundOK || !a.isControllingLocalMac()) && platform.CanPlayAudio() && (soundOwner == nil || soundOwner == a) // its own sound would come back round
}

// syncAudio starts or stops the sound to match wantSound, asking a new connection again.
func (a *App) syncAudio() {
	want := a.wantSound()
	if want {
		if a.audioConn != a.conn {
			if a.audioConn != nil {
				_ = a.audioConn.StopAudio()
			}
			platform.SetAudioPlayback(true)
			a.audioPlaying.Store(true)
			if err := a.conn.StartAudio(); err != nil {
				log.Printf("audio: StartAudio failed: %v", err)
				a.audioConn = nil
				a.audioPlaying.Store(false)
				platform.SetAudioPlayback(false)
				return
			}
			a.audioConn = a.conn
		}
		return
	}
	if a.audioConn != nil || a.audioPlaying.Load() {
		if a.audioConn != nil && a.audioConn == a.conn {
			_ = a.audioConn.StopAudio()
		}
		a.audioConn = nil
		a.audioPlaying.Store(false)
		platform.SetAudioPlayback(false)
	}
}
