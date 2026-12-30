// Package winvdd handles the optional Virtual Display Driver (MttVDD) distribution.
// Only the Windows desktop UI imports the installer. Neither the daemon
// nor any remote control message can start it.
package winvdd

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	Version    = "26.12.3"
	ReleaseURL = "https://github.com/VirtualDrivers/Virtual-Display-Driver/releases/download/" + Version + "/"
	RepoURL    = "https://github.com/VirtualDrivers/Virtual-Display-Driver"

	NameAMD64 = "VirtualDisplayDriver-x64.Driver.Only.zip"
	NameARM64 = "VirtualDisplayDriver-ARM64.Driver.Only.zip"

	digestAMD64 = "9238068c6288e05445381e7bfb111d71e1a554d44f5f9293d5156d181c83c066"
	digestARM64 = "7cab01391c58219fd37d04d01114a1f9b55241c321b3b0b074ffbaa3868c2274"

	HardwareID   = `Root\MttVDD`
	INFName      = "MttVDD.inf"
	DLLName      = "MttVDD.dll"
	CatName      = "MttVDD.cat"
	SettingsName = "vdd_settings.xml"
)

// Asset describes one architecture's pinned driver archive.
type Asset struct {
	Arch   string
	Name   string
	URL    string
	Digest string
}

// Assets lists every Windows architecture archive staged by cmd/prepare.
var Assets = []Asset{
	{Arch: "amd64", Name: NameAMD64, URL: ReleaseURL + NameAMD64, Digest: digestAMD64},
	{Arch: "arm64", Name: NameARM64, URL: ReleaseURL + NameARM64, Digest: digestARM64},
}

// AssetFor returns the pinned archive for a Go architecture ("amd64" or "arm64").
func AssetFor(goarch string) (Asset, error) {
	for _, a := range Assets {
		if a.Arch == goarch {
			return a, nil
		}
	}
	return Asset{}, fmt.Errorf("unsupported Windows architecture: %s", goarch)
}

// Check verifies the SHA-256 digest of a downloaded or embedded archive.
func Check(goarch string, data []byte) error {
	a, err := AssetFor(goarch)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != a.Digest {
		return fmt.Errorf("Virtual Display Driver (%s) SHA-256 mismatch", a.Name)
	}
	return nil
}

// unpack verifies and extracts the flat driver archive into a private temp directory.
func unpack(goarch string, data []byte) (string, error) {
	if err := Check(goarch, data); err != nil {
		return "", err
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "SnowRemote-VDD-")
	if err != nil {
		return "", err
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(dir)
		}
	}()
	for _, entry := range z.File {
		if !entry.Mode().IsRegular() || !filepath.IsLocal(entry.Name) || strings.ContainsAny(entry.Name, `/\:`) {
			return "", errors.New("unexpected driver archive path")
		}
		if err := extractFile(entry, filepath.Join(dir, entry.Name)); err != nil {
			return "", err
		}
	}
	for _, req := range []string{INFName, DLLName, CatName} {
		if _, err := os.Stat(filepath.Join(dir, req)); err != nil {
			return "", fmt.Errorf("driver archive missing %s", req)
		}
	}
	success = true
	return dir, nil
}

func extractFile(entry *zip.File, path string) error {
	r, err := entry.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close())
}

// DefaultSettingsXML returns a vdd_settings.xml tailored for SnowRemote:
// one virtual monitor with common phone, tablet, and desktop aspect ratios.
func DefaultSettingsXML() string {
	return `<?xml version='1.0' encoding='utf-8'?>
<vdd_settings>
    <monitors>
        <count>1</count>
    </monitors>
    <gpu>
        <friendlyname>default</friendlyname>
    </gpu>
    <global>
        <g_refresh_rate>60</g_refresh_rate>
        <g_refresh_rate>90</g_refresh_rate>
        <g_refresh_rate>120</g_refresh_rate>
    </global>
    <resolutions>
        <resolution><width>1200</width><height>2600</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>1200</width><height>2400</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>1200</width><height>2132</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>1200</width><height>1920</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>1200</width><height>1600</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>1080</width><height>2340</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>1080</width><height>1920</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>1440</width><height>2560</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>1920</width><height>1080</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>2560</width><height>1440</height><refresh_rate>60</refresh_rate></resolution>
    </resolutions>
    <logging>
        <SendLogsThroughPipe>false</SendLogsThroughPipe>
        <logging>false</logging>
        <debuglogging>false</debuglogging>
    </logging>
    <colour>
        <SDR10bit>false</SDR10bit>
        <HDRPlus>false</HDRPlus>
        <ColourFormat>RGB</ColourFormat>
    </colour>
    <cursor>
        <HardwareCursor>true</HardwareCursor>
        <CursorMaxX>128</CursorMaxX>
        <CursorMaxY>128</CursorMaxY>
        <AlphaCursorSupport>true</AlphaCursorSupport>
    </cursor>
    <edid>
        <CustomEdid>false</CustomEdid>
        <CustomDisplayId>false</CustomDisplayId>
        <PreventSpoof>false</PreventSpoof>
        <EdidCeaOverride>false</EdidCeaOverride>
    </edid>
    <iddcx>
        <D3D12SwapChain>true</D3D12SwapChain>
        <VirtualI2c>false</VirtualI2c>
        <StaticDesktopReencodeFrameCount>0</StaticDesktopReencodeFrameCount>
    </iddcx>
</vdd_settings>
`
}
