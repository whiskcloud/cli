//purity:shell

package egress

import (
	"context"
	"net"
)

func (p Policy) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	c, err := p.Dialer().DialContext(ctx, network, address)
	return c, refusalOf(err)
}
