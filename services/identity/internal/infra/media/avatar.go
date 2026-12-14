// Package media implements memory-bounded avatar decoding, EXIF orientation
// normalization, square cropping, resizing, and clean metadata-free re-encoding
// sized for the Identity service's 96 MiB container limit.
package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"time"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
	"teamie/services/identity/internal/domain"
)

const avatarDecodeDeadline = 2 * time.Second

// avatarDecodeSlots enforces a strict 1-slot decode semaphore so peak decoded
// pixel buffers never multiply under concurrent uploads inside 96m / GOMEMLIMIT=72MiB.
var avatarDecodeSlots = make(chan struct{}, 1)

// AvatarProcessor implements domain.AvatarProcessor.
type AvatarProcessor struct{}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (cr *ctxReader) Read(p []byte) (int, error) {
	if err := cr.ctx.Err(); err != nil {
		return 0, err
	}
	return cr.r.Read(p)
}

// ProcessAvatar validates magic bytes and image bounds, acquires the 1-slot
// decode semaphore, normalizes JPEG EXIF orientation, center-crops to a square,
// scales to <= 256x256, and re-encodes clean JPEG or PNG bytes <= 128 KiB.
func (AvatarProcessor) ProcessAvatar(ctx context.Context, raw []byte) (string, []byte, string, error) {
	if len(raw) == 0 {
		return "", nil, "", domain.ErrInvalidAvatar()
	}
	if len(raw) > domain.MaxAvatarUploadBytes {
		return "", nil, "", domain.ErrAvatarTooLarge()
	}

	mediaType := http.DetectContentType(raw)
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return "", nil, "", domain.ErrInvalidAvatar()
	}

	decodeCtx, cancel := context.WithTimeout(ctx, avatarDecodeDeadline)
	defer cancel()

	cfg, err := decodeConfig(decodeCtx, mediaType, raw)
	if err != nil {
		return "", nil, "", domain.ErrInvalidAvatar()
	}
	w, h := cfg.Width, cfg.Height
	if w < 1 || h < 1 || w > domain.MaxAvatarSourceDimension || h > domain.MaxAvatarSourceDimension {
		return "", nil, "", domain.ErrInvalidAvatar()
	}
	if estimatedDecodedBytes(cfg.ColorModel, w, h) > domain.MaxAvatarDecodedBytes {
		return "", nil, "", domain.ErrInvalidAvatar()
	}

	orientation := 1
	if mediaType == "image/jpeg" {
		orientation = parseJPEGExifOrientation(raw)
	}

	select {
	case avatarDecodeSlots <- struct{}{}:
	case <-decodeCtx.Done():
		return "", nil, "", domain.ErrAvatarBusy()
	}

	square := func() *image.NRGBA {
		defer func() { <-avatarDecodeSlots }()
		src, decErr := decodeFirstFrame(decodeCtx, mediaType, raw)
		if decErr != nil || decodeCtx.Err() != nil {
			return nil
		}
		b := src.Bounds()
		if b.Dx() != w || b.Dy() != h {
			return nil
		}
		side := min(w, h)
		cropX := b.Min.X + (w-side)/2
		cropY := b.Min.Y + (h-side)/2
		cropRect := image.Rect(cropX, cropY, cropX+side, cropY+side)

		target := min(side, domain.AvatarDimension)
		dst := image.NewNRGBA(image.Rect(0, 0, target, target))
		if target == side {
			draw.Draw(dst, dst.Bounds(), src, cropRect.Min, draw.Src)
		} else {
			draw.BiLinear.Scale(dst, dst.Bounds(), src, cropRect, draw.Src, nil)
		}
		return dst
	}()
	if square == nil || decodeCtx.Err() != nil {
		return "", nil, "", domain.ErrInvalidAvatar()
	}

	oriented := applyExifOrientation(square, orientation)
	outType, outBytes, ok := encodeCleanAvatar(decodeCtx, oriented)
	if !ok {
		return "", nil, "", domain.ErrInvalidAvatar()
	}
	sum := sha256.Sum256(outBytes)
	version := hex.EncodeToString(sum[:8])
	return outType, outBytes, version, nil
}

func estimatedDecodedBytes(m color.Model, w, h int) int64 {
	var bpp int64 = 4
	switch m {
	case color.RGBA64Model, color.NRGBA64Model:
		bpp = 8
	case color.Alpha16Model, color.Gray16Model:
		bpp = 2
	case color.AlphaModel, color.GrayModel:
		bpp = 1
	case color.YCbCrModel:
		bpp = 3
	default:
		if _, ok := m.(color.Palette); ok {
			bpp = 1
		}
	}
	return int64(w) * int64(h) * bpp
}

func decodeConfig(ctx context.Context, mediaType string, raw []byte) (image.Config, error) {
	r := &ctxReader{ctx: ctx, r: bytes.NewReader(raw)}
	switch mediaType {
	case "image/png":
		return png.DecodeConfig(r)
	case "image/jpeg":
		return jpeg.DecodeConfig(r)
	case "image/gif":
		return gif.DecodeConfig(r)
	case "image/webp":
		return webp.DecodeConfig(r)
	default:
		return image.Config{}, image.ErrFormat
	}
}

func decodeFirstFrame(ctx context.Context, mediaType string, raw []byte) (image.Image, error) {
	r := &ctxReader{ctx: ctx, r: bytes.NewReader(raw)}
	switch mediaType {
	case "image/png":
		return png.Decode(r)
	case "image/jpeg":
		return jpeg.Decode(r)
	case "image/gif":
		return gif.Decode(r)
	case "image/webp":
		return webp.Decode(r)
	default:
		return nil, image.ErrFormat
	}
}

func hasNonOpaqueAlpha(img *image.NRGBA) bool {
	pix := img.Pix
	for i := 3; i < len(pix); i += 4 {
		if pix[i] != 0xff {
			return true
		}
	}
	return false
}

func flattenOnWhite(img *image.NRGBA) *image.RGBA {
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
	return dst
}

func encodeCleanAvatar(ctx context.Context, img *image.NRGBA) (string, []byte, bool) {
	var buf bytes.Buffer
	if hasNonOpaqueAlpha(img) {
		for _, level := range []png.CompressionLevel{png.DefaultCompression, png.BestCompression} {
			if ctx.Err() != nil {
				return "", nil, false
			}
			buf.Reset()
			enc := png.Encoder{CompressionLevel: level}
			if err := enc.Encode(&buf, img); err != nil {
				return "", nil, false
			}
			if buf.Len() > 0 && buf.Len() <= domain.MaxAvatarStoredBytes {
				out := make([]byte, buf.Len())
				copy(out, buf.Bytes())
				return "image/png", out, true
			}
		}
		// Fallback to white-flattened JPEG if transparent PNG exceeds 128 KiB.
		flat := flattenOnWhite(img)
		for _, quality := range []int{85, 72, 58, 45} {
			if ctx.Err() != nil {
				return "", nil, false
			}
			buf.Reset()
			if err := jpeg.Encode(&buf, flat, &jpeg.Options{Quality: quality}); err != nil {
				return "", nil, false
			}
			if buf.Len() > 0 && buf.Len() <= domain.MaxAvatarStoredBytes {
				out := make([]byte, buf.Len())
				copy(out, buf.Bytes())
				return "image/jpeg", out, true
			}
		}
		return "", nil, false
	}

	for _, quality := range []int{85, 72, 58, 45} {
		if ctx.Err() != nil {
			return "", nil, false
		}
		buf.Reset()
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
			return "", nil, false
		}
		if buf.Len() > 0 && buf.Len() <= domain.MaxAvatarStoredBytes {
			out := make([]byte, buf.Len())
			copy(out, buf.Bytes())
			return "image/jpeg", out, true
		}
	}
	return "", nil, false
}

func applyExifOrientation(src *image.NRGBA, orientation int) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	switch orientation {
	case 2:
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetNRGBA(w-1-x, y, src.NRGBAAt(x, y))
			}
		}
		return dst
	case 3:
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetNRGBA(w-1-x, h-1-y, src.NRGBAAt(x, y))
			}
		}
		return dst
	case 4:
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetNRGBA(x, h-1-y, src.NRGBAAt(x, y))
			}
		}
		return dst
	case 5:
		dst := image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetNRGBA(y, x, src.NRGBAAt(x, y))
			}
		}
		return dst
	case 6:
		dst := image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetNRGBA(h-1-y, x, src.NRGBAAt(x, y))
			}
		}
		return dst
	case 7:
		dst := image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetNRGBA(h-1-y, w-1-x, src.NRGBAAt(x, y))
			}
		}
		return dst
	case 8:
		dst := image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetNRGBA(y, w-1-x, src.NRGBAAt(x, y))
			}
		}
		return dst
	default:
		return src
	}
}

func parseJPEGExifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return 1
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xff {
			return 1
		}
		for pos < len(data) && data[pos] == 0xff {
			pos++
		}
		if pos >= len(data) {
			return 1
		}
		marker := data[pos]
		pos++
		if marker == 0xd9 || marker == 0xda {
			return 1
		}
		if marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			continue
		}
		if pos+2 > len(data) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			return 1
		}
		payload := data[pos+2 : pos+segLen]
		pos += segLen
		if marker == 0xe1 && len(payload) >= 14 && string(payload[:6]) == "Exif\x00\x00" {
			if o := parseTIFFOrientation(payload[6:]); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(tiff[2:4]) != 0x002a {
		return 1
	}
	ifdOffset := int(bo.Uint32(tiff[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
		return 1
	}
	count := int(bo.Uint16(tiff[ifdOffset : ifdOffset+2]))
	entries := tiff[ifdOffset+2:]
	for i := 0; i < count && (i+1)*12 <= len(entries); i++ {
		entry := entries[i*12 : (i+1)*12]
		tag := bo.Uint16(entry[0:2])
		fieldType := bo.Uint16(entry[2:4])
		numValues := bo.Uint32(entry[4:8])
		if tag == 0x0112 && fieldType == 3 && numValues == 1 {
			val := int(bo.Uint16(entry[8:10]))
			if val >= 1 && val <= 8 {
				return val
			}
			return 1
		}
	}
	return 1
}
