package serve

import "context"

// Poll runs a round of the poller, for the tests of package serve_test.
func (p *Poller) Poll(ctx context.Context) {
	p.poll(ctx)
}
