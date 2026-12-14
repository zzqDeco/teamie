package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"teamie/services/identity/internal/domain"
)

func makeOpaquePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 255), G: uint8(y % 255), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTransparentPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			alpha := uint8(255)
			if x < w/4 {
				alpha = 0
			}
			img.SetNRGBA(x, y, color.NRGBA{R: 90, G: 110, B: 240, A: alpha})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAvatarProcessorCropsResizesReencodesAndRejectsUnsafeInputs(t *testing.T) {
	p := AvatarProcessor{}
	ctx := context.Background()

	// 1. Opaque rectangular 600x400 PNG -> center-cropped & scaled to 256x256 JPEG <= 128 KiB.
	mt, out, ver, err := p.ProcessAvatar(ctx, makeOpaquePNG(t, 600, 400))
	if err != nil {
		t.Fatalf("ProcessAvatar opaque PNG failed: %v", err)
	}
	if mt != "image/jpeg" || len(out) == 0 || len(out) > domain.MaxAvatarStoredBytes || len(ver) != 16 {
		t.Fatalf("unexpected output: mt=%s len=%d ver=%q", mt, len(out), ver)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != 256 || cfg.Height != 256 {
		t.Fatalf("expected 256x256 JPEG, got %dx%d err=%v", cfg.Width, cfg.Height, err)
	}

	// 2. Transparent 300x300 PNG -> preserved as 256x256 PNG <= 128 KiB.
	mt2, out2, ver2, err := p.ProcessAvatar(ctx, makeTransparentPNG(t, 300, 300))
	if err != nil {
		t.Fatalf("ProcessAvatar transparent PNG failed: %v", err)
	}
	if mt2 != "image/png" || len(out2) > domain.MaxAvatarStoredBytes || len(ver2) != 16 {
		t.Fatalf("unexpected transparent output: mt=%s len=%d ver=%q", mt2, len(out2), ver2)
	}
	cfg2, err := png.DecodeConfig(bytes.NewReader(out2))
	if err != nil || cfg2.Width != 256 || cfg2.Height != 256 {
		t.Fatalf("expected 256x256 PNG, got %dx%d err=%v", cfg2.Width, cfg2.Height, err)
	}

	// 3. Reject SVG, plain text, empty, and >2 MiB payloads.
	for _, bad := range [][]byte{
		nil,
		[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		[]byte("not an image at all"),
	} {
		if _, _, _, err := p.ProcessAvatar(ctx, bad); err == nil {
			t.Fatalf("expected rejection for unsafe input %q", string(bad))
		}
	}
	oversized := make([]byte, domain.MaxAvatarUploadBytes+1)
	if _, _, _, err := p.ProcessAvatar(ctx, oversized); err == nil {
		t.Fatal("expected ErrAvatarTooLarge for >2 MiB upload")
	} else {
		var de *domain.Error
		if !errors.As(err, &de) || de.Status != 413 {
			t.Fatalf("expected 413 error, got %v", err)
		}
	}
}
