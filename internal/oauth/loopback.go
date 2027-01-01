package oauth

import (
	"context"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type bounceCloser struct {
	once sync.Once
	fn   func()
}

func (b *bounceCloser) Close() error {
	b.once.Do(b.fn)
	return nil
}

// StartGoogleBounce opens a temporary local loopback listener that redirects Google's OAuth
// callback onto appRedirect (e.g. "snowremote://auth/google?code=…&state=…"), allowing mobile
// browsers / Custom Tabs to finish Google sign-in without Google Play Services.
func StartGoogleBounce(clientID, secret, appRedirect string) (*Flow, io.Closer, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	f := BeginGoogle(clientID, secret, fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port))
	var srv *http.Server
	var timer *time.Timer
	closer := &bounceCloser{fn: func() {
		if timer != nil {
			timer.Stop()
		}
		if srv != nil {
			_ = srv.Close()
		}
		_ = ln.Close()
	}}
	srv = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/" || (q.Get("code") == "" && q.Get("error") == "") {
			http.NotFound(w, r)
			return
		}
		out := url.Values{}
		for _, k := range []string{"code", "state", "error", "error_description"} {
			if v := q.Get(k); v != "" {
				out.Set(k, v)
			}
		}
		target := appRedirect
		if enc := out.Encode(); enc != "" {
			target += "?" + enc
		}
		http.Redirect(w, r, target, http.StatusFound)
		go func() {
			time.Sleep(500 * time.Millisecond)
			_ = closer.Close()
		}()
	})}
	timer = time.AfterFunc(10*time.Minute, func() { _ = closer.Close() })
	go func() { _ = srv.Serve(ln) }()
	return f, closer, nil
}

// GoogleLoopback signs in to Google on a computer: it listens on a loopback address, has open show
// Google's page in the browser, and waits for the answer, which the browser brings back to that
// address. It returns the ID token and the raw nonce for the service.
func GoogleLoopback(ctx context.Context, clientID, secret string, open func(url string) error) (idToken, rawNonce string, err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", err
	}
	defer ln.Close()
	f := BeginGoogle(clientID, secret, fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port))

	type answer struct {
		code string
		err  error
	}
	got := make(chan answer, 1)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/" || (q.Get("code") == "" && q.Get("error") == "") {
			http.NotFound(w, r)
			return
		}
		code, err := f.Code(q)
		select {
		case got <- answer{code, err}:
		default:
		}
		msg := "已登录，可以回到 SnowRemote 了。"
		if err != nil {
			msg = err.Error()
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>SnowRemote</title>`+
			`<body style="font:15px -apple-system,system-ui,sans-serif;display:grid;place-items:center;height:90vh;color:#333">`+
			`<p>%s</p><script>setTimeout(function(){window.close()},800)</script>`, html.EscapeString(msg))
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	if err := open(f.URL); err != nil {
		return "", "", err
	}
	var a answer
	select {
	case a = <-got:
	case <-ctx.Done():
		return "", "", ErrCanceled
	}
	if a.err != nil {
		return "", "", a.err
	}
	tok, err := f.GoogleIDToken(ctx, a.code)
	if err != nil {
		return "", "", err
	}
	return tok, f.Nonce.Raw, nil
}
