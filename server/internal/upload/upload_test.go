package upload

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// tinyJPEG returns a small real JPEG with a fake EXIF block containing "GPSLatitude" inserted.
func tinyJPEG(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	exif := append([]byte{0xFF, 0xE1, 0x00, 0x14}, []byte("Exif\x00\x00GPSLatitude18")...)
	return append(append(append([]byte{}, raw[:2]...), exif...), raw[2:]...)
}

// pngWithSize returns a PNG header claiming a huge size (a decompression bomb shape).
func pngWithSize(w, h uint32) []byte {
	var b bytes.Buffer
	b.Write([]byte("\x89PNG\r\n\x1a\n"))
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2
	chunk := append([]byte("IHDR"), ihdr...)
	binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

// TestCheckDocument covers PDFs, re-encoded images, bombs and refused types.
func TestCheckDocument(t *testing.T) {
	f, err := CheckDocument([]byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n"))
	if err != nil || f.ContentType != "application/pdf" {
		t.Fatalf("pdf: %v %v", f.ContentType, err)
	}
	j, err := CheckDocument(tinyJPEG(t))
	if err != nil || j.ContentType != "image/jpeg" {
		t.Fatalf("jpeg: %v", err)
	}
	if bytes.Contains(j.Bytes, []byte("GPSLatitude")) {
		t.Fatal("SECURITY: EXIF location survived re-encoding")
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var pb bytes.Buffer
	_ = png.Encode(&pb, img)
	if p, err := CheckDocument(pb.Bytes()); err != nil || p.ContentType != "image/png" {
		t.Fatalf("png: %v", err)
	}
	if _, err := CheckDocument(pngWithSize(100000, 100000)); err != ErrBadImage {
		t.Fatalf("SECURITY: decompression bomb accepted: %v", err)
	}
	for _, bad := range [][]byte{nil, []byte("hello world"), []byte("<html><script>alert(1)</script>"), []byte("GIF89a......")} {
		if _, err := CheckDocument(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if _, err := CheckDocument(make([]byte, MaxDocumentBytes+1)); err != ErrTooLarge {
		t.Fatalf("too large: %v", err)
	}
}
