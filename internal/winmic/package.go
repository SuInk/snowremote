// Package winmic handles the optional standard VB-CABLE distribution.
// Only the Windows desktop UI imports the installer. Neither the daemon
// nor any remote control message can start it.
package winmic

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
	Name      = "VBCABLE_Driver_Pack46.zip"
	URL       = "https://download.vb-audio.com/Download_CABLE/" + Name
	Installer = "VBCABLE_Setup_x64.exe"
	digest    = "bc44e8974191a5a2427d6c979e2dab08dbb09925f3f435dfa2f0ba3e45b6eb90"
)

func Check(data []byte) error {
	if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return errors.New("VB-CABLE package SHA-256 mismatch")
	}
	return nil
}

// Pack 46 is a flat archive. Pin the complete distribution and extract
// every entry unmodified into a newly created private directory.
func unpack(data []byte) (string, error) {
	if err := Check(data); err != nil {
		return "", err
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "SnowRemote-Mic-")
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
