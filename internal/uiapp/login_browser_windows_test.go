package uiapp

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// Exercise the registered browser without using a real authorization link.
func TestWindowsSignInBrowser(t *testing.T) {
	if os.Getenv("SNOWREMOTE_TEST_DESKTOP") != "1" {
		t.Skip("requires a dedicated Windows test desktop")
	}
	opened := make(chan struct{}, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Query().Get("state") == "test/sample" && req.URL.Query().Get("flow") == "local" {
			select {
			case opened <- struct{}{}:
			default:
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()
	if err := windowsSignInBrowser(s.URL + "/?state=test%2Fsample&flow=local"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-opened:
	case <-time.After(30 * time.Second):
		t.Fatal("browser never reached the local sign-in page")
	}
}
