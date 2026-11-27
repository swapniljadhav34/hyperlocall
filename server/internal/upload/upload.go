// Package upload reads files people send to the server and makes them safe to keep:
//   - the size is limited before anything is read into memory;
//   - the real type is detected from the bytes (the file name and the browser's claim are ignored);
//   - images are checked for size in pixels before decoding (stops "decompression bombs") and are
//     re-encoded, which strips hidden data such as GPS location in EXIF;
//   - PDFs must start like a PDF and are kept as they are (they are only ever downloaded by staff,
//     never shown inside the apps).
//
// The media pipeline (step 11) builds on this for product and banner pictures.
package upload

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"

	"hyperlocall/internal/httpx"
)

// Limits for documents (KYC, licences, pilot papers).
const (
	// MaxDocumentBytes is the largest document accepted (5 MB).
	MaxDocumentBytes = 5 << 20
	// MaxImagePixels is the largest image accepted, in pixels (about 40 megapixels).
	MaxImagePixels = 40_000_000
	// MaxImageSide is the longest side accepted, in pixels.
	MaxImageSide = 12_000
)

// File is a checked upload.
type File struct {
	// Bytes is the safe content (re-encoded for images).
	Bytes []byte
	// ContentType is the detected type: application/pdf, image/jpeg or image/png.
	ContentType string
}

// ErrTooLarge, ErrBadType and ErrBadImage describe refused uploads (each is a 4xx API error).
var (
	ErrTooLarge = &httpx.Error{Status: 413, Code: "file_too_large", Message: "The file is too large (at most 5 MB)."}
	ErrBadType  = httpx.Unprocessable("bad_file_type", "Please upload a PDF, JPG or PNG file.")
	ErrBadImage = httpx.Unprocessable("bad_image", "This picture could not be read, or it is too large in pixels.")
)

// ReadMultipartDocument reads the form field `field` of a multipart request, limited to
// MaxDocumentBytes, and checks it with CheckDocument. Other form fields are returned as text.
func ReadMultipartDocument(w http.ResponseWriter, r *http.Request, field string) (File, map[string]string, error) {
	// The whole request is limited a little above the file limit (room for the other fields).
	r.Body = http.MaxBytesReader(w, r.Body, MaxDocumentBytes+64<<10)
	reader, err := r.MultipartReader()
	if err != nil {
		return File{}, nil, httpx.BadRequest("not_multipart", "Send the file as multipart/form-data.")
	}
	fields := map[string]string{}
	var raw []byte
	found := false
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				return File{}, nil, ErrTooLarge
			}
			return File{}, nil, httpx.BadRequest("bad_multipart", "The upload could not be read.")
		}
		name := part.FormName()
		if name == field && part.FileName() != "" {
			if found {
				return File{}, nil, httpx.BadRequest("one_file", "Send one file at a time.")
			}
			found = true
			if raw, err = readLimited(part, MaxDocumentBytes); err != nil {
				return File{}, nil, err
			}
			continue
		}
		if len(fields) >= 20 {
			return File{}, nil, httpx.BadRequest("too_many_fields", "Too many form fields.")
		}
		value, err := readLimited(part, 4<<10)
		if err != nil {
			return File{}, nil, httpx.BadRequest("field_too_long", "A form field is too long.")
		}
		fields[name] = string(value)
	}
	if !found {
		return File{}, nil, httpx.BadRequest("file_required", "Attach the file in the "+field+" field.")
	}
	f, err := CheckDocument(raw)
	return f, fields, err
}

// readLimited reads at most limit bytes from a part, failing if there are more.
func readLimited(part *multipart.Part, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(part, limit+1))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, ErrTooLarge
		}
		return nil, httpx.BadRequest("bad_multipart", "The upload could not be read.")
	}
	if int64(len(raw)) > limit {
		return nil, ErrTooLarge
	}
	return raw, nil
}

// CheckDocument detects the type of raw bytes and makes the file safe to keep.
func CheckDocument(raw []byte) (File, error) {
	if len(raw) == 0 {
		return File{}, ErrBadType
	}
	if len(raw) > MaxDocumentBytes {
		return File{}, ErrTooLarge
	}
	switch http.DetectContentType(raw) {
	case "application/pdf":
		if !bytes.HasPrefix(raw, []byte("%PDF-")) {
			return File{}, ErrBadType
		}
		return File{Bytes: raw, ContentType: "application/pdf"}, nil
	case "image/jpeg":
		out, err := reencode(raw, "jpeg")
		return File{Bytes: out, ContentType: "image/jpeg"}, err
	case "image/png":
		out, err := reencode(raw, "png")
		return File{Bytes: out, ContentType: "image/png"}, err
	default:
		return File{}, ErrBadType
	}
}

// reencode checks an image's size in pixels before decoding it, then decodes and encodes it again,
// which drops EXIF (including GPS position) and any data hidden after the image.
func reencode(raw []byte, format string) ([]byte, error) {
	cfg, got, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || got != format {
		return nil, ErrBadImage
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxImageSide || cfg.Height > MaxImageSide ||
		int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return nil, ErrBadImage
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrBadImage
	}
	var out bytes.Buffer
	switch format {
	case "jpeg":
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 88})
	case "png":
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img)
	default:
		err = fmt.Errorf("unknown format %q", format)
	}
	if err != nil {
		return nil, ErrBadImage
	}
	return out.Bytes(), nil
}
