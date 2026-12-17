package tsutil

import (
	"context"

	"tailscale.com/tailcfg"
)

// Services returns the Tailscale Services visible to this node, keyed
// by service name.
func Services(ctx context.Context) (map[tailcfg.ServiceName]tailcfg.ServiceDetails, error) {
	return localClient.GetServices(ctx)
}
