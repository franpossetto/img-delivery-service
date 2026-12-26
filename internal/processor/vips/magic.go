package vips

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/franpossetto/img-delivery-service/internal/domain"
)

var (
	pngSignature  = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}
	jpegSignature = []byte{0xFF, 0xD8, 0xFF}
)

// detectFormat inspects magic bytes to identify the true image container format.
func detectFormat(src []byte) (string, error) {
	if len(src) == 0 {
		return "", fmt.Errorf("%w: empty image payload", domain.ErrUnprocessableImage)
	}
	if len(src) > domain.MaxUploadBytes {
		return "", fmt.Errorf("%w: payload size %d exceeds %d bytes", domain.ErrPayloadTooLarge, len(src), domain.MaxUploadBytes)
	}

	switch {
	case len(src) >= 3 && bytes.Equal(src[:3], jpegSignature):
		return "jpeg", nil
	case len(src) >= 8 && bytes.Equal(src[:8], pngSignature):
		return "png", nil
	case len(src) >= 12 && bytes.Equal(src[:4], []byte("RIFF")) && bytes.Equal(src[8:12], []byte("WEBP")):
		return "webp", nil
	case len(src) >= 6 && (bytes.Equal(src[:6], []byte("GIF87a")) || bytes.Equal(src[:6], []byte("GIF89a"))):
		return "gif", nil
	case isAVIF(src):
		return "avif", nil
	default:
		return "", fmt.Errorf("%w: allowed formats are jpeg, png, webp, avif, static gif", domain.ErrUnsupportedMediaType)
	}
}

func isAVIF(src []byte) bool {
	if len(src) < 16 || !bytes.Equal(src[4:8], []byte("ftyp")) {
		return false
	}
	boxSize := int(binary.BigEndian.Uint32(src[:4]))
	if boxSize < 16 {
		return false
	}
	if boxSize > len(src) {
		boxSize = len(src)
	}

	majorBrand := src[8:12]
	if bytes.Equal(majorBrand, []byte("avif")) {
		return true
	}
	// If major brand is "avis" (animated AVIF sequence), do not treat as still AVIF unless "avif" is present.
	for off := 16; off+4 <= boxSize; off += 4 {
		if bytes.Equal(src[off:off+4], []byte("avif")) {
			return true
		}
	}
	return false
}
