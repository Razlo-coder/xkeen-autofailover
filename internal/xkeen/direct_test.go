package xkeen

import (
	"context"
	"errors"
	"net"
	"testing"
)

func TestDirectDialRetriesOnlyTransientDNSErrors(t *testing.T) {
	timeout := &net.OpError{Op: "dial", Err: &net.DNSError{IsTimeout: true}}
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"DNS timeout", timeout, true},
		{"DNS unavailable", &net.DNSError{IsTemporary: true}, true},
		{"missing name", &net.DNSError{IsNotFound: true}, false},
		{"connection refused", errors.New("connection refused"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const address = "subscription.example:443"
			wantConn, peer := net.Pipe()
			defer wantConn.Close()
			defer peer.Close()
			primary := func(context.Context, string, string) (net.Conn, error) { return nil, tc.err }
			fallback := func(_ context.Context, network, addr string) (net.Conn, error) {
				if network != "tcp" || addr != address {
					t.Fatalf("fallback dialed %s %s", network, addr)
				}
				return wantConn, nil
			}
			conn, err := dialWithDNSFallback(context.Background(), "tcp", address, primary, fallback)
			if tc.want {
				if conn != wantConn || err != nil {
					t.Fatalf("fallback did not replace failed DNS result: %v", err)
				}
			} else if conn != nil || !errors.Is(err, tc.err) {
				t.Fatalf("unrelated error triggered fallback: %v", err)
			}
		})
	}
}
