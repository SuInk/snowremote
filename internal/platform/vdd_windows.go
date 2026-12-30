package platform

import (
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Virtual Display Driver (MttVDD) runtime control: zero-admin activation, sizing, and
// deactivation via Windows DisplayConfig (SetDisplayConfig) and ChangeDisplaySettingsExW.

var pSetDisplayConfig = user32.NewProc("SetDisplayConfig")

const (
	qdcAllPaths        = 1
	qdcOnlyActivePaths = 2

	sdcApply                    = 0x00000080
	sdcUseSuppliedDisplayConfig = 0x00000020
	sdcAllowChanges             = 0x00000400

	dcPathActive            = 0x00000001
	dcModeIdxInvalid        = 0xffffffff
	dcOutputIndirectWired   = 16
	dcInfoGetSourceName     = 1
	dcInfoGetTargetName     = 2
	dcInfoGetAdapterName    = 4
	dcPathSourceModeIdx     = 3
	dcPathTargetAdapterLow  = 5
	dcPathTargetAdapterHigh = 6
	dcPathTargetID          = 7
	dcPathTargetModeIdx     = 8
	dcPathOutputTech        = 9
	dcPathTargetAvailable   = 15
	dcPathFlags             = 17
)

type adapterNameInfo struct {
	configHeader
	adapterDevicePath [128]uint16
}

type targetNameInfo struct {
	configHeader
	flags                     uint32
	outputTechnology          uint32
	edidManufactureID         uint16
	edidProductCodeID         uint16
	connectorInstance         uint32
	monitorFriendlyDeviceName [64]uint16
	monitorDevicePath         [128]uint16
}

type sourceNameInfo struct {
	configHeader
	name [32]uint16
}

func queryPaths(flags uint32) ([][18]uint32, bool) {
	if pGetDisplayConfigBufferSizes.Find() != nil || pSetDisplayConfig.Find() != nil {
		return nil, false
	}
	var paths, modes uint32
	if r, _, _ := pGetDisplayConfigBufferSizes.Call(uintptr(flags), uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&modes))); r != 0 || paths == 0 {
		return nil, false
	}
	path := make([][18]uint32, paths)
	mode := make([][8]uint64, modes+1)
	if r, _, _ := pQueryDisplayConfig.Call(
		uintptr(flags),
		uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&path[0])),
		uintptr(unsafe.Pointer(&modes)), uintptr(unsafe.Pointer(&mode[0])),
		0,
	); r != 0 {
		return nil, false
	}
	return path[:paths], true
}

func isVDDPath(p [18]uint32) bool {
	var a adapterNameInfo
	a.configHeader = configHeader{
		kind:    dcInfoGetAdapterName,
		size:    uint32(unsafe.Sizeof(a)),
		adapter: [2]uint32{p[0], p[1]},
	}
	adapterPath := ""
	if r, _, _ := pDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&a))); r == 0 {
		adapterPath = strings.ToLower(windows.UTF16ToString(a.adapterDevicePath[:]))
		if strings.Contains(adapterPath, "mttvdd") {
			return true
		}
	}
	// MttVDD attaches under ROOT#DISPLAY and may report HDMI/DP/Indirect output technology,
	// so identify it by its target EDID/device path (DISPLAY#MTT1337) and friendly name ("VDD by MTT").
	if adapterPath != "" && !strings.Contains(adapterPath, "root#display") && p[dcPathOutputTech] != dcOutputIndirectWired {
		return false
	}
	var t targetNameInfo
	t.configHeader = configHeader{
		kind:    dcInfoGetTargetName,
		size:    uint32(unsafe.Sizeof(t)),
		adapter: [2]uint32{p[dcPathTargetAdapterLow], p[dcPathTargetAdapterHigh]},
		id:      p[dcPathTargetID],
	}
	if r, _, _ := pDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&t))); r != 0 {
		return false
	}
	friendly := strings.ToLower(windows.UTF16ToString(t.monitorFriendlyDeviceName[:]))
	devPath := strings.ToLower(windows.UTF16ToString(t.monitorDevicePath[:]))
	if strings.Contains(friendly, "mumu") || strings.Contains(devPath, "mumu") {
		return false
	}
	return strings.Contains(devPath, "mtt1337") ||
		strings.Contains(devPath, "mttvdd") ||
		strings.Contains(friendly, "vdd by mtt")
}

func sourceDevName(p [18]uint32) string {
	var s sourceNameInfo
	s.configHeader = configHeader{
		kind:    dcInfoGetSourceName,
		size:    uint32(unsafe.Sizeof(s)),
		adapter: [2]uint32{p[0], p[1]},
		id:      p[2],
	}
	if r, _, _ := pDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&s))); r != 0 {
		return ""
	}
	return strings.TrimPrefix(windows.UTF16ToString(s.name[:]), `\\.\`)
}

// VirtualDisplayAvailable reports whether an MttVDD virtual display output is present in Windows.
func VirtualDisplayAvailable() bool {
	paths, ok := queryPaths(qdcAllPaths)
	if !ok {
		return false
	}
	for _, p := range paths {
		if isVDDPath(p) {
			return true
		}
	}
	return false
}

// activeVDDDevice returns the GDI device name (e.g. "DISPLAY2") of an active MttVDD monitor.
func activeVDDDevice() string {
	paths, ok := queryPaths(qdcOnlyActivePaths)
	if !ok {
		return ""
	}
	for _, p := range paths {
		if p[dcPathFlags]&dcPathActive != 0 && isVDDPath(p) {
			if dev := sourceDevName(p); dev != "" {
				return dev
			}
		}
	}
	return ""
}

func applyPaths(paths [][18]uint32) error {
	if len(paths) == 0 {
		return errors.New("no display paths")
	}
	for i := range paths {
		paths[i][dcPathSourceModeIdx] = dcModeIdxInvalid
		paths[i][dcPathTargetModeIdx] = dcModeIdxInvalid
	}
	r, _, _ := pSetDisplayConfig.Call(
		uintptr(len(paths)),
		uintptr(unsafe.Pointer(&paths[0])),
		0, 0,
		sdcApply|sdcUseSuppliedDisplayConfig|sdcAllowChanges,
	)
	if r != 0 {
		return fmt.Errorf("SetDisplayConfig failed: %d", r)
	}
	return nil
}

// enableVDD activates the MttVDD virtual display as an extended monitor and returns its GDI name
// along with whether it was already active before this call.
func enableVDD() (dev string, wasActive bool, err error) {
	if existing := activeVDDDevice(); existing != "" {
		return existing, true, nil
	}
	paths, ok := queryPaths(qdcAllPaths)
	if !ok {
		return "", false, errors.New("QueryDisplayConfig unavailable")
	}
	var next [][18]uint32
	vddIdx := -1
	for i, p := range paths {
		if p[dcPathFlags]&dcPathActive != 0 {
			next = append(next, p)
		} else if vddIdx < 0 && isVDDPath(p) && p[dcPathTargetAvailable] != 0 {
			vddIdx = i
		}
	}
	if vddIdx < 0 {
		return "", false, errors.New("no available MttVDD display path")
	}
	vddPath := paths[vddIdx]
	vddPath[dcPathFlags] |= dcPathActive
	next = append(next, vddPath)
	if err := applyPaths(next); err != nil {
		return "", false, err
	}
	deadline := time.Now().Add(2500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if d := activeVDDDevice(); d != "" {
			for _, m := range rawMonitors() {
				if m.devName == d {
					return d, false, nil
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return "", false, errors.New("virtual display did not appear in time")
}

// DisableVirtualDisplay deactivates active MttVDD outputs when at least one other display is active.
func DisableVirtualDisplay() error {
	paths, ok := queryPaths(qdcOnlyActivePaths)
	if !ok {
		return nil
	}
	var keep [][18]uint32
	removed := 0
	for _, p := range paths {
		if p[dcPathFlags]&dcPathActive == 0 {
			continue
		}
		if isVDDPath(p) {
			removed++
			continue
		}
		keep = append(keep, p)
	}
	if removed == 0 || len(keep) == 0 {
		return nil
	}
	return applyPaths(keep)
}

type vddMode struct {
	w, h, hz int
	turn     uint32
}

// pickVDDMode picks the supported mode (possibly rotated 90 degrees) whose aspect ratio best
// matches wantW×wantH while staying close to 2x Retina pixel density for crisp text on phones.
func pickVDDMode(modes []vddMode, wantW, wantH int) (vddMode, bool) {
	if len(modes) == 0 || wantW <= 0 || wantH <= 0 {
		return vddMode{}, false
	}
	wantPortrait := wantH > wantW
	wantRatio := float64(wantW) / float64(wantH)
	targetShort := float64(min(wantW, wantH) * 2) // 2x pixel density, matching macOS PhoneScreen

	var best vddMode
	bestScore := math.Inf(1)
	found := false

	consider := func(m vddMode) {
		if m.w <= 0 || m.h <= 0 {
			return
		}
		if (m.h > m.w) != wantPortrait {
			return
		}
		ratio := float64(m.w) / float64(m.h)
		ratioDiff := math.Abs(math.Log(ratio / wantRatio))
		short := float64(min(m.w, m.h))
		sizeDiff := math.Abs(math.Log(short / max(1, targetShort)))
		// Prefer exact/close aspect ratio first, then ~2x density, then ~60Hz+.
		hzPenalty := 0.0
		if m.hz < 59 {
			hzPenalty = 0.5
		} else if m.hz != 60 {
			hzPenalty = 0.02
		}
		score := ratioDiff*10.0 + sizeDiff + hzPenalty
		if !found || score < bestScore {
			best, bestScore, found = m, score, true
		}
	}

	for _, m := range modes {
		consider(vddMode{w: m.w, h: m.h, hz: m.hz, turn: 0})
		if m.w != m.h {
			consider(vddMode{w: m.h, h: m.w, hz: m.hz, turn: 1})
		}
	}
	return best, found
}

func enumModes(dev string) []vddMode {
	name, err := windows.UTF16PtrFromString(`\\.\` + dev)
	if err != nil {
		return nil
	}
	var out []vddMode
	for i := uint32(0); ; i++ {
		var m winDevMode
		m[modeSize] = uint32(unsafe.Sizeof(m))
		r, _, _ := pEnumDisplaySettingsW.Call(uintptr(unsafe.Pointer(name)), uintptr(i), uintptr(unsafe.Pointer(&m)))
		if r == 0 {
			break
		}
		out = append(out, vddMode{w: int(m[modeWidth]), h: int(m[modeHeight]), hz: int(m[46])})
	}
	return out
}

func shapeVDD(dev string, pw, ph int) error {
	chosen, ok := pickVDDMode(enumModes(dev), pw, ph)
	if !ok {
		return fmt.Errorf("no usable mode for %s", dev)
	}
	m, ok := currentMode(dev)
	if !ok {
		return fmt.Errorf("no current mode for %s", dev)
	}
	if int(m[modeWidth]) != chosen.w || int(m[modeHeight]) != chosen.h || m[modeTurn] != chosen.turn {
		name, err := windows.UTF16PtrFromString(`\\.\` + dev)
		if err != nil {
			return err
		}
		m[modeWidth] = uint32(chosen.w)
		m[modeHeight] = uint32(chosen.h)
		m[modeTurn] = chosen.turn
		if chosen.hz > 0 {
			m[46] = uint32(chosen.hz)
		}
		const test = 2
		applied := false
		for _, fields := range []uint32{fieldTurn | fieldWidth | fieldHeight | fieldRate, fieldTurn | fieldWidth | fieldHeight} {
			m[modeFields] = fields
			r := uintptr(0)
			for _, flags := range []uintptr{test, 0} {
				if r, _, _ = pChangeDisplaySettingsExW.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&m)), 0, flags, 0); r != 0 {
					break
				}
			}
			if r == 0 {
				applied = true
				break
			}
		}
		if !applied {
			return fmt.Errorf("ChangeDisplaySettingsExW failed for %s (%dx%d)", dev, chosen.w, chosen.h)
		}
	}
	if s, ok := scaleOf(dev); ok {
		if to := int32(readableScale(min(chosen.w, chosen.h), min(pw, ph))) + s.min; to != s.now && !s.set(to) {
			log.Printf("Windows 图形: 虚拟屏 %s 的缩放改不了", dev)
		}
	}
	return nil
}

// vddScreen represents an active MttVDD display opened for a phone session.
type vddScreen struct {
	Dev       string
	WasActive bool // true if the user already had the virtual display enabled before SnowRemote
}

func (v *vddScreen) undo() {
	if v == nil || v.WasActive {
		return
	}
	if err := DisableVirtualDisplay(); err != nil {
		log.Printf("Windows 图形: 虚拟屏关闭失败：%v", err)
	}
}
