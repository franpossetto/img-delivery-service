package vips

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	vips "github.com/cshum/vipsgen/v2/vips816"
	"github.com/franpossetto/img-delivery-service/internal/domain"
)

const maxThumbnailBound = 10_000_000

var startupOnce sync.Once

type Processor struct {
	closeOnce sync.Once
	ready     atomic.Bool
}

func New(concurrency int) *Processor {
	startupOnce.Do(func() {
		// Disable libvips operation cache to prevent unbounded native memory growth.
		vips.Startup(&vips.Config{
			ConcurrencyLevel: concurrency,
			MaxCacheFiles:    0,
			MaxCacheMem:      0,
			MaxCacheSize:     0,
		})
	})
	p := &Processor{}
	p.ready.Store(true)
	return p
}

func (p *Processor) Close() {
	p.closeOnce.Do(func() {
		p.ready.Store(false)
	})
}

// Shutdown releases process-wide libvips resources; call once on process exit.
func (p *Processor) Shutdown() {
	p.Close()
	vips.Shutdown()
}

func (p *Processor) Ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.ready.Load() {
		return fmt.Errorf("vips processor is not initialized")
	}

	img, err := vips.NewBlack(1, 1, nil)
	if err != nil {
		return fmt.Errorf("vips readiness check: %w", err)
	}
	defer img.Close()

	return nil
}

func (p *Processor) Probe(ctx context.Context, src []byte) (domain.ImageMeta, error) {
	if err := ctx.Err(); err != nil {
		return domain.ImageMeta{}, err
	}
	if !p.ready.Load() {
		return domain.ImageMeta{}, fmt.Errorf("vips processor is not initialized")
	}

	format, err := detectFormat(src)
	if err != nil {
		return domain.ImageMeta{}, err
	}

	img, err := vips.NewImageFromBuffer(src, nil)
	if err != nil {
		return domain.ImageMeta{}, fmt.Errorf("%w: decode header: %v", domain.ErrUnprocessableImage, err)
	}
	defer img.Close()

	w := img.Width()
	h := img.Height()
	if w <= 0 || h <= 0 {
		return domain.ImageMeta{}, fmt.Errorf("%w: invalid image dimensions %dx%d", domain.ErrUnprocessableImage, w, h)
	}
	if int64(w)*int64(h) > domain.MaxImagePixels {
		return domain.ImageMeta{}, fmt.Errorf("%w: image dimensions %dx%d exceed %d pixels", domain.ErrUnprocessableImage, w, h, domain.MaxImagePixels)
	}
	if format == "gif" && img.Pages() > 1 {
		return domain.ImageMeta{}, fmt.Errorf("%w: animated gif is not supported", domain.ErrUnprocessableImage)
	}

	return domain.ImageMeta{
		Format: format,
		Width:  w,
		Height: h,
	}, nil
}

func (p *Processor) Transform(ctx context.Context, src []byte, meta domain.ImageMeta, spec domain.VariantSpec) (domain.EncodedVariant, error) {
	if meta.Format == "" || meta.Width <= 0 || meta.Height <= 0 {
		var err error
		meta, err = p.Probe(ctx, src)
		if err != nil {
			return domain.EncodedVariant{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return domain.EncodedVariant{}, err
	}

	if spec.Format == "original" {
		name := spec.Name
		if name == "" {
			name = "original"
		}
		return domain.EncodedVariant{
			Name:      name,
			Format:    meta.Format,
			Width:     meta.Width,
			Height:    meta.Height,
			Data:      src,
			SizeBytes: len(src),
		}, nil
	}

	var (
		img *vips.Image
		err error
	)
	if spec.Width <= 0 && spec.Height <= 0 {
		img, err = vips.NewImageFromBuffer(src, nil)
		if err != nil {
			return domain.EncodedVariant{}, fmt.Errorf("%w: transform %q: %v", domain.ErrUnprocessableImage, spec.Name, err)
		}
		defer img.Close()
		if err := img.Autorot(nil); err != nil {
			return domain.EncodedVariant{}, fmt.Errorf("%w: autorot %q: %v", domain.ErrUnprocessableImage, spec.Name, err)
		}
	} else {
		targetW, targetH, crop, err := resolveThumbnailParams(spec)
		if err != nil {
			return domain.EncodedVariant{}, err
		}

		// NewThumbnailBuffer applies EXIF auto-orientation and JPEG/WebP shrink-on-load.
		img, err = vips.NewThumbnailBuffer(src, targetW, &vips.ThumbnailBufferOptions{
			Height: targetH,
			Size:   vips.SizeDown,
			Crop:   crop,
		})
		if err != nil {
			return domain.EncodedVariant{}, fmt.Errorf("%w: transform %q: %v", domain.ErrUnprocessableImage, spec.Name, err)
		}
		defer img.Close()
	}

	if err := ctx.Err(); err != nil {
		return domain.EncodedVariant{}, err
	}

	if spec.Fit == "contain" && spec.Width > 0 && spec.Height > 0 && (img.Width() < spec.Width || img.Height() < spec.Height) {
		if err := padContain(img, spec.Width, spec.Height, spec.Format); err != nil {
			return domain.EncodedVariant{}, fmt.Errorf("%w: contain pad %q: %v", domain.ErrUnprocessableImage, spec.Name, err)
		}
	}

	keep := vips.KeepNone
	if spec.StripMetadata != nil && !*spec.StripMetadata {
		keep = vips.KeepAll
	}

	data, err := encodeImage(img, spec.Format, spec.Quality, spec.Effort, keep)
	if err != nil {
		return domain.EncodedVariant{}, fmt.Errorf("encode variant %q (%s): %w", spec.Name, spec.Format, err)
	}

	return domain.EncodedVariant{
		Name:      spec.Name,
		Format:    spec.Format,
		Width:     img.Width(),
		Height:    img.Height(),
		Data:      data,
		SizeBytes: len(data),
	}, nil
}

func resolveThumbnailParams(spec domain.VariantSpec) (int, int, vips.Interesting, error) {
	if spec.Width <= 0 && spec.Height <= 0 {
		return 0, 0, vips.InterestingNone, fmt.Errorf("%w: variant %q requires width or height > 0", domain.ErrInvalidConfig, spec.Name)
	}

	if spec.Fit == "cover" && spec.Width > 0 && spec.Height > 0 {
		return spec.Width, spec.Height, mapGravity(spec.Gravity), nil
	}

	w, h := spec.Width, spec.Height
	if w <= 0 {
		w = maxThumbnailBound
	}
	if h <= 0 {
		h = maxThumbnailBound
	}
	return w, h, vips.InterestingNone, nil
}

func mapGravity(gravity string) vips.Interesting {
	if gravity == "smart" {
		return vips.InterestingAttention
	}
	return vips.InterestingCentre
}

func ptr[T any](v T) *T {
	return &v
}

func padContain(img *vips.Image, width, height int, format string) error {
	if format == "jpeg" {
		return img.Gravity(vips.CompassDirectionCentre, width, height, &vips.GravityOptions{
			Extend: vips.ExtendWhite,
		})
	}
	if !img.HasAlpha() {
		if err := img.Addalpha(); err != nil {
			return err
		}
	}
	return img.Gravity(vips.CompassDirectionCentre, width, height, &vips.GravityOptions{
		Extend:     vips.ExtendBackground,
		Background: []float64{0, 0, 0, 0},
	})
}

func encodeImage(img *vips.Image, format string, quality int, effort *int, keep vips.Keep) ([]byte, error) {
	switch format {
	case "webp":
		return img.WebpsaveBuffer(&vips.WebpsaveBufferOptions{
			Q:      ptr(qualityOrDefault(quality, 80)),
			Effort: ptr(effortOrDefault(effort, 4, 0, 6)),
			Keep:   ptr(keep),
		})
	case "avif":
		return img.HeifsaveBuffer(&vips.HeifsaveBufferOptions{
			Q:           qualityOrDefault(quality, 60),
			Bitdepth:    8,
			Compression: vips.HeifCompressionAv1,
			Effort:      ptr(effortOrDefault(effort, 4, 0, 9)),
			Keep:        ptr(keep),
		})
	case "jpeg":
		return img.JpegsaveBuffer(&vips.JpegsaveBufferOptions{
			Q:              qualityOrDefault(quality, 82),
			OptimizeCoding: true,
			Keep:           ptr(keep),
		})
	case "png":
		return img.PngsaveBuffer(&vips.PngsaveBufferOptions{
			Compression: ptr(6),
			Effort:      effortOrDefault(effort, 7, 1, 10),
			Keep:        ptr(keep),
		})
	default:
		return nil, fmt.Errorf("%w: unsupported output format %q", domain.ErrInvalidConfig, format)
	}
}

func effortOrDefault(effort *int, fallback, minVal, maxVal int) int {
	if effort == nil {
		return fallback
	}
	if *effort < minVal {
		return minVal
	}
	if *effort > maxVal {
		return maxVal
	}
	return *effort
}

func qualityOrDefault(q, fallback int) int {
	if q <= 0 {
		return fallback
	}
	if q > 100 {
		return 100
	}
	return q
}
