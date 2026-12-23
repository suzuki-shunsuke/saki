package serve

import "context"

// Poll runs a round of the poller, for the tests of package serve_test.
func (p *Poller) Poll(ctx context.Context) {
	p.poll(ctx)
}

// Poll runs a round of the review requester, for the tests of package serve_test.
func (r *ReviewRequester) Poll(ctx context.Context) {
	r.poll(ctx)
}
