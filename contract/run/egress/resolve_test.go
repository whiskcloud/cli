package egress

import (
	"context"
	"net"
	"net/netip"
	"testing"
)

func TestResolve(t *testing.T) {
	for _, c := range []struct {
		name    string
		entries []string
		want    []string
		err     bool
	}{
		{"an IPv4 literal", []string{"127.0.0.1:9100"}, []string{"127.0.0.1:9100"}, false},
		{"an IPv6 literal", []string{"[::1]:9000"}, []string{"[::1]:9000"}, false},
		{"a mapped literal", []string{"[::ffff:10.0.0.1]:80"}, []string{"10.0.0.1:80"}, false},
		{"several", []string{"127.0.0.1:1", "10.0.0.2:2"}, []string{"127.0.0.1:1", "10.0.0.2:2"}, false},
		{"no port", []string{"127.0.0.1"}, nil, true},
		{"port zero", []string{"127.0.0.1:0"}, nil, true},
		{"a port too large", []string{"127.0.0.1:70000"}, nil, true},
		{"one good, one bad", []string{"127.0.0.1:9100", "nope"}, []string{"127.0.0.1:9100"}, true},
		{"nothing", nil, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Resolve(context.Background(), net.DefaultResolver, c.entries...)
			if (err != nil) != c.err {
				t.Fatalf("err = %v, want error %v", err, c.err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
			for i := range got {
				if got[i] != netip.MustParseAddrPort(c.want[i]) {
					t.Fatalf("got %v, want %v", got, c.want)
				}
			}
		})
	}
	got, err := Resolve(context.Background(), net.DefaultResolver, "localhost:9100")
	if err != nil || len(got) == 0 || !got[0].Addr().IsLoopback() || got[0].Port() != 9100 {
		t.Fatalf("localhost: %v, %v", got, err)
	}
}
