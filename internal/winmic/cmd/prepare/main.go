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

	"anyremote/internal/winmic"
)

func main() {
	dir := "internal/winmic/bundle"
	path := filepath.Join(dir, winmic.Name)
	if data, err := os.ReadFile(path); err == nil {
		if err = winmic.Check(data); err != nil {
			log.Fatal(err)
		}
		return
	} else if !os.IsNotExist(err) {
		log.Fatal(err)
	}
	if err := download(dir, path); err != nil {
		log.Fatal(err)
	}
}

func download(dir, path string) error {
	client := http.Client{Timeout: 90 * time.Second}
	res, err := client.Get(winmic.URL)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("driver download: %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	if err = winmic.Check(data); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".driver-*")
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
