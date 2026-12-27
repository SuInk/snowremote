// Run from the repository root before building a Windows desktop bundle.
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"anyremote/internal/winvdd"
)

func main() {
	dir := "internal/winvdd/bundle"
	for _, a := range winvdd.Assets {
		path := filepath.Join(dir, a.Name)
		if data, err := os.ReadFile(path); err == nil {
			if err = winvdd.Check(a.Arch, data); err != nil {
				log.Fatal(err)
			}
			continue
		} else if !os.IsNotExist(err) {
			log.Fatal(err)
		}
		if err := download(dir, path, a); err != nil {
			log.Fatal(err)
		}
	}
}

func download(dir, path string, a winvdd.Asset) error {
	client := http.Client{Timeout: 90 * time.Second}
	res, err := client.Get(a.URL)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("vdd download (%s): %s", a.Name, res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	if err = winvdd.Check(a.Arch, data); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".vdd-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
