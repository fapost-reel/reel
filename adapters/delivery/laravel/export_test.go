package laravel

import (
	"context"
	"net/http"
)

// BuildForTest is Build with the address of Reverb's own port, which nothing outside may know.
func BuildForTest(ctx context.Context, d Deps, origin string) (http.Handler, string, func() error, error) {
	a, err := build(ctx, d, origin)
	if err != nil {
		return nil, "", nil, err
	}
	return a.handler, a.inner.address, a.close, nil
}

// ProxyHeader is the name of the header only the proxy may set.
const ProxyHeader = proxyHeader
