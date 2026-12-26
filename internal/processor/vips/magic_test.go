package vips

import (
	"errors"
	"testing"

	"github.com/franpossetto/img-delivery-service/internal/domain"
)

func TestDetectFormat(t *testing.T) {
	oversized := make([]byte, domain.MaxUploadBytes+1)
	copy(oversized, []byte{0xFF, 0xD8, 0xFF, 0xE0})

	avifHeader := []byte{
		0x00, 0x00, 0x00, 0x18,
		'f', 't', 'y', 'p',
		'a', 'v', 'i', 'f',
		0x00, 0x00, 0x00, 0x00,
		'm', 'i', 'f', '1',
		'a', 'v', 'i', 'f',
	}

	avifCompatHeader := []byte{
		0x00, 0x00, 0x00, 0x18,
		'f', 't', 'y', 'p',
		'm', 'i', 'f', '1',
		0x00, 0x00, 0x00, 0x00,
		'm', 'i', 'f', '1',
		'a', 'v', 'i', 'f',
	}

	avisOnlyHeader := []byte{
		0x00, 0x00, 0x00, 0x18,
		'f', 't', 'y', 'p',
		'a', 'v', 'i', 's',
		0x00, 0x00, 0x00, 0x00,
		'm', 's', 'f', '1',
		'h', 'e', 'v', 'c',
	}

	tests := []struct {
		name    string
		data    []byte
		want    string
		wantErr error
	}{
		{name: "jpeg", data: []byte{0xFF, 0xD8, 0xFF, 0xE0}, want: "jpeg"},
		{name: "png", data: []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0x00}, want: "png"},
		{name: "webp", data: []byte("RIFF\x00\x00\x00\x00WEBP"), want: "webp"},
		{name: "gif87a", data: []byte("GIF87a\x01\x00\x01\x00"), want: "gif"},
		{name: "gif89a", data: []byte("GIF89a\x01\x00\x01\x00"), want: "gif"},
		{name: "avif major", data: avifHeader, want: "avif"},
		{name: "avif compat", data: avifCompatHeader, want: "avif"},
		{name: "avis sequence rejected", data: avisOnlyHeader, wantErr: domain.ErrUnsupportedMediaType},
		{name: "text spoofed", data: []byte("<html>not an image</html>"), wantErr: domain.ErrUnsupportedMediaType},
		{name: "empty", data: nil, wantErr: domain.ErrUnprocessableImage},
		{name: "oversized", data: oversized, wantErr: domain.ErrPayloadTooLarge},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := detectFormat(tc.data)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected error %v, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("expected %q, got %q", tc.want, got)
			}
		})
	}
}
