package oauth

import (
	"context"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// GoogleBounce holds the Android listener and its pending response.
type GoogleBounce struct {
	callback chan string
	once     sync.Once
	fn       func()
}

func (b *GoogleBounce) Close() error {
	b.once.Do(b.fn)
	return nil
}

// TakeCallback lets Android finish when the user manually returns from a browser
// that refused to launch the app. Never block the UI waiting for a response.
func (b *GoogleBounce) TakeCallback() string {
	select {
	case target := <-b.callback:
		return target
	default:
		return ""
	}
}

// StartGoogleBounce receives Google's response locally. The link only wakes the
// app, which retrieves the validated response using TakeCallback.
func StartGoogleBounce(clientID, secret, appRedirect string) (*Flow, *GoogleBounce, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	f := BeginGoogle(clientID, secret, fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port))
	var srv *http.Server
	var timer *time.Timer
	closer := &GoogleBounce{callback: make(chan string, 1), fn: func() {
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
		if q.Get("state") != f.State {
			http.Error(w, "Invalid state", http.StatusBadRequest)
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
		select {
		case closer.callback <- target:
		default:
		}
		// Some browsers block automatic navigation to custom schemes. Keep a
		// user-initiated link available on the page even after the listener closes.
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>SnowRemote</title><body style="font:16px system-ui;text-align:center;padding:20vh 12px">
<a id="back" style="display:inline-block;padding:16px;background:#2459ce;color:white;border-radius:12px;text-decoration:none" href="%s">返回 SnowRemote<br>Return to SnowRemote</a>
<script>location.replace(document.getElementById("back").href)</script>`, html.EscapeString(appRedirect))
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
		msg := "已收到 Google 授权，请返回 SnowRemote 查看结果。<br>Google response received. Return to SnowRemote to check the result."
		if err != nil {
			msg = html.EscapeString(err.Error())
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>SnowRemote</title>`+
			`<body style="font:15px -apple-system,system-ui,sans-serif;display:grid;place-items:center;height:90vh;color:#333">`+
			`<p>%s</p><script>setTimeout(function(){window.close()},800)</script>`, msg)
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
