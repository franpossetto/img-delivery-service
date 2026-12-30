package vips_test

import (
	"bytes"
	"context"
	"errors"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"

	vips816 "github.com/cshum/vipsgen/v2/vips816"
	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/processor/vips"
)

func boolPtr(b bool) *bool { return &b }
func intPtr(i int) *int    { return &i }

func makeTestImage(t testing.TB, w, h int, format string) []byte {
	t.Helper()
	img, err := vips816.NewBlack(w, h, &vips816.BlackOptions{Bands: 3})
	if err != nil {
		t.Fatalf("NewBlack(%dx%d): %v", w, h, err)
	}
	defer img.Close()

	switch format {
	case "jpeg":
		b, err := img.JpegsaveBuffer(nil)
		if err != nil {
			t.Fatalf("JpegsaveBuffer: %v", err)
		}
		return b
	case "png":
		b, err := img.PngsaveBuffer(nil)
		if err != nil {
			t.Fatalf("PngsaveBuffer: %v", err)
		}
		return b
	case "webp":
		b, err := img.WebpsaveBuffer(nil)
		if err != nil {
			t.Fatalf("WebpsaveBuffer: %v", err)
		}
		return b
	case "avif":
		pngBytes, err := img.PngsaveBuffer(nil)
		if err != nil {
			t.Fatalf("PngsaveBuffer for avif fixture: %v", err)
		}
		srgb, err := vips816.NewImageFromBuffer(pngBytes, nil)
		if err != nil {
			t.Fatalf("NewImageFromBuffer for avif fixture: %v", err)
		}
		defer srgb.Close()
		b, err := srgb.HeifsaveBuffer(&vips816.HeifsaveBufferOptions{
			Compression: vips816.HeifCompressionAv1,
		})
		if err != nil {
			t.Fatalf("HeifsaveBuffer: %v", err)
		}
		return b
	default:
		t.Fatalf("unsupported fixture format %q", format)
		return nil
	}
}

// Minimal valid 1x1 static GIF89a.
var minimalStaticGIF = []byte{
	'G', 'I', 'F', '8', '9', 'a',
	0x01, 0x00, 0x01, 0x00, 0x80, 0x00, 0x00,
	0x00, 0x00, 0x00, 0xff, 0xff, 0xff,
	0x2c, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,
	0x02, 0x02, 0x44, 0x01, 0x00,
	0x3b,
}

// Minimal valid 1x1 2-frame animated GIF89a.
var minimalAnimatedGIF = []byte{
	'G', 'I', 'F', '8', '9', 'a',
	0x01, 0x00, 0x01, 0x00, 0x80, 0x00, 0x00,
	0x00, 0x00, 0x00, 0xff, 0xff, 0xff,
	0x2c, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,
	0x02, 0x02, 0x44, 0x01, 0x00,
	0x2c, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,
	0x02, 0x02, 0x44, 0x01, 0x00,
	0x3b,
}

func TestProcessorReadyAndClose(t *testing.T) {
	proc := vips.New(1)
	defer proc.Close()

	if err := proc.Ready(context.Background()); err != nil {
		t.Fatalf("expected Ready() to succeed, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := proc.Ready(ctx); err == nil {
		t.Fatal("expected Ready() with canceled context to fail")
	}

	proc.Close()
	if err := proc.Ready(context.Background()); err == nil {
		t.Fatal("expected Ready() after Close() to fail")
	}
}

func TestProbeFormatsAndGuards(t *testing.T) {
	proc := vips.New(2)
	defer proc.Close()
	ctx := context.Background()

	for _, fmtName := range []string{"jpeg", "png", "webp", "avif"} {
		t.Run("valid_"+fmtName, func(t *testing.T) {
			src := makeTestImage(t, 320, 240, fmtName)
			meta, err := proc.Probe(ctx, src)
			if err != nil {
				t.Fatalf("Probe(%s): %v", fmtName, err)
			}
			if meta.Format != fmtName || meta.Width != 320 || meta.Height != 240 {
				t.Fatalf("unexpected meta: %+v", meta)
			}
		})
	}

	t.Run("valid_static_gif", func(t *testing.T) {
		meta, err := proc.Probe(ctx, minimalStaticGIF)
		if err != nil {
			t.Fatalf("Probe(gif): %v", err)
		}
		if meta.Format != "gif" || meta.Width != 1 || meta.Height != 1 {
			t.Fatalf("unexpected gif meta: %+v", meta)
		}
	})

	t.Run("animated_gif_rejected", func(t *testing.T) {
		_, err := proc.Probe(ctx, minimalAnimatedGIF)
		if !errors.Is(err, domain.ErrUnprocessableImage) {
			t.Fatalf("expected ErrUnprocessableImage for animated gif, got %v", err)
		}
	})

	t.Run("corrupted_jpeg", func(t *testing.T) {
		corrupt := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0xFF}
		_, err := proc.Probe(ctx, corrupt)
		if !errors.Is(err, domain.ErrUnprocessableImage) {
			t.Fatalf("expected ErrUnprocessableImage, got %v", err)
		}
	})

	t.Run("spoofed_magic", func(t *testing.T) {
		_, err := proc.Probe(ctx, []byte("not-an-image-payload"))
		if !errors.Is(err, domain.ErrUnsupportedMediaType) {
			t.Fatalf("expected ErrUnsupportedMediaType, got %v", err)
		}
	})

	t.Run("oversized_pixels_25mp", func(t *testing.T) {
		// 5001 * 5001 = 25,010,001 > 25,000,000
		bomb := makeTestImage(t, 5001, 5001, "png")
		_, err := proc.Probe(ctx, bomb)
		if !errors.Is(err, domain.ErrUnprocessableImage) {
			t.Fatalf("expected ErrUnprocessableImage for >25MP, got %v", err)
		}
	})
}

func TestTransformVariantsAndOptions(t *testing.T) {
	proc := vips.New(2)
	defer proc.Close()
	ctx := context.Background()

	src := makeTestImage(t, 1200, 800, "jpeg")

	tests := []struct {
		name    string
		spec    domain.VariantSpec
		wantFmt string
		wantW   int
		wantH   int
	}{
		{
			name:    "cover_center_webp",
			spec:    domain.VariantSpec{Name: "thumb", Width: 400, Height: 300, Fit: "cover", Gravity: "center", Format: "webp", Quality: 80},
			wantFmt: "webp",
			wantW:   400,
			wantH:   300,
		},
		{
			name:    "cover_smart_avif",
			spec:    domain.VariantSpec{Name: "smart", Width: 300, Height: 300, Fit: "cover", Gravity: "smart", Format: "avif", Quality: 60},
			wantFmt: "avif",
			wantW:   300,
			wantH:   300,
		},
		{
			name:    "inside_width_only_jpeg",
			spec:    domain.VariantSpec{Name: "medium", Width: 600, Fit: "inside", Format: "jpeg", Quality: 85},
			wantFmt: "jpeg",
			wantW:   600,
			wantH:   400,
		},
		{
			name:    "contain_png",
			spec:    domain.VariantSpec{Name: "fit", Width: 600, Height: 600, Fit: "contain", Format: "png", StripMetadata: boolPtr(true)},
			wantFmt: "png",
			wantW:   600,
			wantH:   600,
		},
		{
			name:    "no_upscale_guard",
			spec:    domain.VariantSpec{Name: "huge", Width: 2400, Height: 1600, Fit: "inside", Format: "webp", Quality: 80},
			wantFmt: "webp",
			wantW:   1200,
			wantH:   800,
		},
		{
			name:    "contain_padded_webp",
			spec:    domain.VariantSpec{Name: "contain", Width: 400, Height: 400, Fit: "contain", Format: "webp", Quality: 80, Effort: intPtr(2)},
			wantFmt: "webp",
			wantW:   400,
			wantH:   400,
		},
		{
			name:    "keep_original",
			spec:    domain.VariantSpec{Name: "original", Format: "original"},
			wantFmt: "jpeg",
			wantW:   1200,
			wantH:   800,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := proc.Transform(ctx, src, domain.ImageMeta{}, tc.spec)
			if err != nil {
				t.Fatalf("Transform(%s): %v", tc.name, err)
			}
			if out.Format != tc.wantFmt {
				t.Fatalf("expected format %q, got %q", tc.wantFmt, out.Format)
			}
			if out.Width != tc.wantW || out.Height != tc.wantH {
				t.Fatalf("expected %dx%d, got %dx%d", tc.wantW, tc.wantH, out.Width, out.Height)
			}
			if out.SizeBytes == 0 || len(out.Data) != out.SizeBytes {
				t.Fatalf("invalid output size: %d / %d", out.SizeBytes, len(out.Data))
			}
			if tc.spec.Format == "original" && !bytes.Equal(out.Data, src) {
				t.Fatal("expected keep_original data to match source bytes")
			}
		})
	}
}

func TestTransformExifAutoOrientAndMetadata(t *testing.T) {
	proc := vips.New(2)
	defer proc.Close()
	ctx := context.Background()

	// Create a 120x60 JPEG with EXIF Orientation=6 (90 deg CW) and a Make tag.
	base, err := vips816.NewBlack(120, 60, &vips816.BlackOptions{Bands: 3})
	if err != nil {
		t.Fatalf("NewBlack: %v", err)
	}
	defer base.Close()

	base.SetInt("orientation", 6)
	base.SetString("exif-ifd0-Make", "TestCam")

	keepAll := vips816.KeepAll
	src, err := base.JpegsaveBuffer(&vips816.JpegsaveBufferOptions{
		Keep: &keepAll,
	})
	if err != nil {
		t.Fatalf("JpegsaveBuffer: %v", err)
	}

	t.Run("auto_orient_and_strip_metadata_default", func(t *testing.T) {
		out, err := proc.Transform(ctx, src, domain.ImageMeta{}, domain.VariantSpec{
			Name:   "oriented",
			Width:  120,
			Height: 120,
			Fit:    "inside",
			Format: "jpeg",
		})
		if err != nil {
			t.Fatalf("Transform: %v", err)
		}
		if out.Width != 60 || out.Height != 120 {
			t.Fatalf("expected auto-oriented 60x120, got %dx%d", out.Width, out.Height)
		}

		checkImg, err := vips816.NewImageFromBuffer(out.Data, nil)
		if err != nil {
			t.Fatalf("NewImageFromBuffer: %v", err)
		}
		defer checkImg.Close()
		if makeVal, err := checkImg.GetString("exif-ifd0-Make"); err == nil && makeVal != "" {
			t.Fatalf("expected metadata to be stripped, got exif-ifd0-Make=%q", makeVal)
		}
	})

	t.Run("keep_metadata_when_strip_false", func(t *testing.T) {
		out, err := proc.Transform(ctx, src, domain.ImageMeta{}, domain.VariantSpec{
			Name:          "keep_meta",
			Width:         120,
			Height:        120,
			Fit:           "inside",
			Format:        "jpeg",
			StripMetadata: boolPtr(false),
		})
		if err != nil {
			t.Fatalf("Transform: %v", err)
		}
		checkImg, err := vips816.NewImageFromBuffer(out.Data, nil)
		if err != nil {
			t.Fatalf("NewImageFromBuffer: %v", err)
		}
		defer checkImg.Close()
		makeVal, err := checkImg.GetString("exif-ifd0-Make")
		if err != nil || !strings.Contains(makeVal, "TestCam") {
			t.Fatalf("expected exif-ifd0-Make containing %q, got %q (err=%v)", "TestCam", makeVal, err)
		}
	})
}

func TestTransformQualityAffectsOutputSize(t *testing.T) {
	proc := vips.New(2)
	defer proc.Close()
	ctx := context.Background()

	// Build a deterministic 280x180 textured RGB JPEG (~13 KB).
	const w, h = 280, 180
	raw := make([]byte, w*h*3)
	rng := rand.New(rand.NewSource(42))
	for y := range h {
		for x := range w {
			i := (y*w + x) * 3
			raw[i] = byte((x*255/w + rng.Intn(40)) % 256)
			raw[i+1] = byte((y*255/h + rng.Intn(40)) % 256)
			raw[i+2] = byte(((x+y)*127/(w+h) + rng.Intn(40)) % 256)
		}
	}
	base, err := vips816.NewImageFromMemory(raw, w, h, 3)
	if err != nil {
		t.Fatalf("NewImageFromMemory: %v", err)
	}
	defer base.Close()

	src, err := base.JpegsaveBuffer(&vips816.JpegsaveBufferOptions{Q: 75, OptimizeCoding: true})
	if err != nil {
		t.Fatalf("JpegsaveBuffer: %v", err)
	}

	for _, format := range []string{"avif", "webp", "jpeg"} {
		t.Run(format, func(t *testing.T) {
			low, err := proc.Transform(ctx, src, domain.ImageMeta{}, domain.VariantSpec{
				Name: "low", Width: 800, Height: 800, Fit: "inside", Format: format, Quality: 40,
			})
			if err != nil {
				t.Fatalf("Transform(%s, q=40): %v", format, err)
			}
			mid, err := proc.Transform(ctx, src, domain.ImageMeta{}, domain.VariantSpec{
				Name: "mid", Width: 800, Height: 800, Fit: "inside", Format: format, Quality: 80,
			})
			if err != nil {
				t.Fatalf("Transform(%s, q=80): %v", format, err)
			}
			high, err := proc.Transform(ctx, src, domain.ImageMeta{}, domain.VariantSpec{
				Name: "high", Width: 800, Height: 800, Fit: "inside", Format: format, Quality: 100,
			})
			if err != nil {
				t.Fatalf("Transform(%s, q=100): %v", format, err)
			}
			if !(low.SizeBytes < mid.SizeBytes && mid.SizeBytes < high.SizeBytes) {
				t.Fatalf("%s: expected strictly increasing size with quality, got q40=%d q80=%d q100=%d",
					format, low.SizeBytes, mid.SizeBytes, high.SizeBytes)
			}
		})
	}
}

func TestTransformMemoryStability(t *testing.T) {
	proc := vips.New(2)
	defer proc.Close()
	ctx := context.Background()

	src := makeTestImage(t, 1600, 1200, "jpeg")
	spec := domain.VariantSpec{
		Name:    "thumb",
		Width:   400,
		Height:  300,
		Fit:     "cover",
		Gravity: "smart",
		Format:  "webp",
		Quality: 80,
	}

	// Warm up libvips thread pools and allocator.
	for range 5 {
		if _, err := proc.Transform(ctx, src, domain.ImageMeta{}, spec); err != nil {
			t.Fatalf("warmup Transform: %v", err)
		}
	}

	rssBefore := readProcRSSBytes(t)
	for range 50 {
		if _, err := proc.Transform(ctx, src, domain.ImageMeta{}, spec); err != nil {
			t.Fatalf("loop Transform: %v", err)
		}
	}
	rssAfter := readProcRSSBytes(t)

	if rssBefore > 0 && rssAfter > 0 {
		growthMB := float64(rssAfter-rssBefore) / (1024 * 1024)
		t.Logf("RSS before=%d MB, after=%d MB, delta=%.2f MB", rssBefore/(1024*1024), rssAfter/(1024*1024), growthMB)
		if growthMB > 64 {
			t.Fatalf("excessive RSS growth across 50 transforms: %.2f MB", growthMB)
		}
	}
}

func BenchmarkTransformWebP(b *testing.B) {
	proc := vips.New(2)
	defer proc.Close()
	src := makeTestImage(b, 1600, 1200, "jpeg")
	spec := domain.VariantSpec{Name: "thumb", Width: 400, Height: 300, Fit: "cover", Gravity: "smart", Format: "webp", Quality: 80}

	b.ResetTimer()
	for b.Loop() {
		if _, err := proc.Transform(context.Background(), src, domain.ImageMeta{}, spec); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTransformAVIF(b *testing.B) {
	proc := vips.New(2)
	defer proc.Close()
	src := makeTestImage(b, 1600, 1200, "jpeg")
	spec := domain.VariantSpec{Name: "hero", Width: 800, Height: 600, Fit: "inside", Format: "avif", Quality: 60}

	b.ResetTimer()
	for b.Loop() {
		if _, err := proc.Transform(context.Background(), src, domain.ImageMeta{}, spec); err != nil {
			b.Fatal(err)
		}
	}
}

func readProcRSSBytes(t *testing.T) int64 {
	t.Helper()
	data, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0 // Non-Linux host
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return 0
	}
	pages, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return pages * int64(os.Getpagesize())
}
