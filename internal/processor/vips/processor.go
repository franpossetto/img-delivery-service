package vips

import (
	"context"
	"fmt"
	"sync"

	"github.com/cshum/vipsgen/v2/vips"
	"github.com/franciscopossetto/img-delivery-service/internal/domain"
)

type Processor struct {
	closeOnce sync.Once
	ready     bool
}

func New(concurrency int) *Processor {
	// Disable libvips operation cache to prevent unbounded native memory growth.
	vips.Startup(&vips.Config{
		ConcurrencyLevel: concurrency,
		MaxCacheFiles:    0,
		MaxCacheMem:      0,
		MaxCacheSize:     0,
	})
	return &Processor{ready: true}
}

func (p *Processor) Close() {
	p.closeOnce.Do(func() {
		p.ready = false
		vips.Shutdown()
	})
}

func (p *Processor) Ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.ready {
		return fmt.Errorf("vips processor is not initialized")
	}

	img, err := vips.NewBlack(1, 1, nil)
	if err != nil {
		return fmt.Errorf("vips readiness check: %w", err)
	}
	defer img.Close()

	return nil
}

func (p *Processor) Probe(_ context.Context, _ []byte) (domain.ImageMeta, error) {
	return domain.ImageMeta{}, domain.ErrNotImplemented
}

func (p *Processor) Transform(_ context.Context, _ []byte, _ domain.VariantSpec) (domain.EncodedVariant, error) {
	return domain.EncodedVariant{}, domain.ErrNotImplemented
}
