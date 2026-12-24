package nodes

import "context"

// Signs reports whether a receipt may be signed for the run as the records stand.
func (e *Engine) Signs(ctx context.Context, run string) (bool, error) {
	f, err := e.reviewFacts(ctx, run)
	return f.sign != nil, err
}
