// Package once makes a request that must not reach a service twice, and tells whether it may have reached it.
package once

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"
)

// Answer is what came back: Status and Header without a Body where that broke off.
type Answer struct {
	Status int
	Header http.Header
	Body   []byte
}

// Do makes the request within the bound and reads at most limit bytes of the answer. It follows no redirection.
// left says that the request may have arrived. The error says nothing of the request, whose address or header may
// hold a token: it is for errors.Is alone.
func Do(req *http.Request, bound time.Duration, limit int64) (out Answer, left bool, err error) {
	ctx, cancel := context.WithTimeout(req.Context(), bound)
	defer cancel()
	var wrote atomic.Bool
	traced := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteHeaders: func() { wrote.Store(true) },
		WroteRequest: func(httptrace.WroteRequestInfo) { wrote.Store(true) },
	})
	// One connection for one request, and HTTP/1: nothing is then sent a second time by the transport.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives, transport.ForceAttemptHTTP2 = true, false
	transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req.WithContext(traced))
	if err != nil {
		return out, wrote.Load(), bare(ctx)
	}
	defer res.Body.Close()
	out = Answer{Status: res.StatusCode, Header: res.Header}
	if out.Body, err = io.ReadAll(io.LimitReader(res.Body, limit)); err != nil {
		out.Body = nil
		return out, true, bare(ctx)
	}
	return out, true, nil
}

// bare is a failed request without anything net/http said of it.
func bare(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("the request failed")
}
