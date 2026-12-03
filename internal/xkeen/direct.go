package xkeen

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// DirectDialer marks DNS sockets too; marking just the final TCP socket leaves
// subscription recovery dependent on the failed transparent proxy.
func DirectDialer(mark int) *net.Dialer {
	dns := &net.Dialer{Timeout: 5 * time.Second, Control: socketMark(mark)}
	return &net.Dialer{
		Timeout: 10 * time.Second,
		Control: socketMark(mark),
		Resolver: &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dns.DialContext(ctx, network, address)
		}},
	}
}

func DirectHTTPClient(mark int) *http.Client {
	primary := DirectDialer(mark)
	rescue := DirectDialer(mark)
	dns := &net.Dialer{Control: socketMark(mark)}
	rescue.Resolver.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return dns.DialContext(ctx, network, "1.1.1.1:53")
	}
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialWithDNSFallback(ctx, network, address, primary.DialContext, rescue.DialContext)
		},
		TLSHandshakeTimeout: 10 * time.Second,
		TLSClientConfig:     &tls.Config{RootCAs: entwareRoots()},
		DisableKeepAlives:   true,
	}}
}

// Marking the query to a local DNS stub does not mark the stub's upstream
// traffic. Retry through an independent resolver if the stub stops answering.
func dialWithDNSFallback(
	ctx context.Context, network, address string,
	primary, fallback func(context.Context, string, string) (net.Conn, error),
) (net.Conn, error) {
	conn, err := primary(ctx, network, address)
	var dnsErr *net.DNSError
	if ctx.Err() != nil || !errors.As(err, &dnsErr) || (!dnsErr.IsTimeout && !dnsErr.IsTemporary) {
		return conn, err
	}
	conn, fallbackErr := fallback(ctx, network, address)
	if fallbackErr != nil {
		return nil, fmt.Errorf("%w; резервный DNS 1.1.1.1: %w", err, fallbackErr)
	}
	return conn, nil
}
