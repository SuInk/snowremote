package platform

import (
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestPickVDDMode(t *testing.T) {
	modes := []vddMode{
		{w: 1920, h: 1080, hz: 60},
		{w: 2560, h: 1440, hz: 60},
		{w: 1200, h: 2600, hz: 60},
		{w: 1200, h: 2132, hz: 60},
		{w: 1200, h: 1600, hz: 60},
	}

	// Upright modern iPhone (~600x1300) should pick native 1200x2600 without rotation.
	got, ok := pickVDDMode(modes, 600, 1300)
	if !ok || got.w != 1200 || got.h != 2600 || got.turn != 0 {
		t.Fatalf("portrait phone = %+v (ok=%v), want 1200x2600 turn=0", got, ok)
	}

	// Landscape phone (~1300x600) should rotate 1200x2600 to 2600x1200.
	got, ok = pickVDDMode(modes, 1300, 600)
	if !ok || got.w != 2600 || got.h != 1200 || got.turn != 1 {
		t.Fatalf("landscape phone = %+v (ok=%v), want 2600x1200 turn=1", got, ok)
	}

	// Portrait 16:9 (~600x1066) should pick 1200x2132.
	got, ok = pickVDDMode(modes, 600, 1066)
	if !ok || got.w != 1200 || got.h != 2132 || got.turn != 0 {
		t.Fatalf("16:9 portrait = %+v (ok=%v), want 1200x2132 turn=0", got, ok)
	}
}

func TestVDDLive(t *testing.T) {
	if os.Getenv("ANYREMOTE_VDD_LIVE") == "" {
		t.Skip("set ANYREMOTE_VDD_LIVE=1 to inspect and test MttVDD live")
	}
	paths, ok := queryPaths(qdcAllPaths)
	t.Logf("queryPaths(ALL): ok=%v count=%d VirtualDisplayAvailable=%v", ok, len(paths), VirtualDisplayAvailable())
	for i, p := range paths {
		var a adapterNameInfo
		a.configHeader = configHeader{kind: dcInfoGetAdapterName, size: uint32(unsafe.Sizeof(a)), adapter: [2]uint32{p[0], p[1]}}
		pDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&a)))
		var tn targetNameInfo
		tn.configHeader = configHeader{kind: dcInfoGetTargetName, size: uint32(unsafe.Sizeof(tn)), adapter: [2]uint32{p[dcPathTargetAdapterLow], p[dcPathTargetAdapterHigh]}, id: p[dcPathTargetID]}
		pDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&tn)))
		t.Logf("path[%d]: active=%v avail=%v tech=%d vdd=%v src=%q adapter=%q friendly=%q devPath=%q",
			i, p[dcPathFlags]&dcPathActive != 0, p[dcPathTargetAvailable] != 0, p[dcPathOutputTech], isVDDPath(p),
			sourceDevName(p),
			windows.UTF16ToString(a.adapterDevicePath[:]),
			windows.UTF16ToString(tn.monitorFriendlyDeviceName[:]),
			windows.UTF16ToString(tn.monitorDevicePath[:]),
		)
	}
	if !VirtualDisplayAvailable() {
		t.Log("MttVDD not present yet; skipping live enable/shape test")
		return
	}
	before := rawMonitors()
	t.Logf("monitors before: %+v", before)
	dev, wasActive, err := enableVDD()
	if err != nil {
		t.Fatalf("enableVDD: %v", err)
	}
	t.Logf("enableVDD: dev=%s wasActive=%v", dev, wasActive)
	defer func() {
		if !wasActive {
			if err := DisableVirtualDisplay(); err != nil {
				t.Errorf("DisableVirtualDisplay: %v", err)
			}
		}
	}()
	if err := shapeVDD(dev, 600, 1300); err != nil {
		t.Fatalf("shapeVDD(600, 1300): %v", err)
	}
	after := rawMonitors()
	t.Logf("monitors after shapeVDD(600, 1300): %+v", after)
	if len(before) > 0 && len(after) > 0 && before[0].rect != after[0].rect {
		t.Errorf("primary monitor changed! before=%+v after=%+v", before[0].rect, after[0].rect)
	}
	if err := DisableVirtualDisplay(); err != nil {
		t.Fatalf("DisableVirtualDisplay: %v", err)
	}
	off := rawMonitors()
	t.Logf("monitors after DisableVirtualDisplay: %+v", off)
	if len(off) != 1 {
		t.Errorf("expected 1 monitor after disable, got %d", len(off))
	}
	dev2, was2, err := enableVDD()
	if err != nil {
		t.Fatalf("re-enableVDD: %v", err)
	}
	t.Logf("re-enableVDD: dev=%s wasActive=%v monitors=%+v", dev2, was2, rawMonitors())
	if err := DisableVirtualDisplay(); err != nil {
		t.Fatalf("final DisableVirtualDisplay: %v", err)
	}
	t.Logf("monitors after final disable: %+v", rawMonitors())
}
