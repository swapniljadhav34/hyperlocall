package media

// The upload pipeline (MASTER_PROMPT 5.10 and 5.6 "Uploads"):
//   - the real type is read from the content, never from the name or the header;
//   - images: dimensions are checked before decoding (no decompression bombs), the picture is fully
//     decoded and re-encoded (hidden data and the phone's GPS position are gone), and static WebP
//     copies of 320 px (thumbnail) and 1080 px (detail) are made at upload time with a blurhash
//     placeholder (no resizing service at request time; AVIF is deferred);
//   - animations (Lottie JSON), 3D models (GLB) and short videos (MP4) are checked by shape and size
//     and always need an image fallback.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"strings"

	"github.com/gen2brain/webp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers WebP decoding for image.Decode
)

// Limits of uploads.
const (
	maxImageBytes  = 8 << 20   // 8 MB
	maxLottieBytes = 500 << 10 // 500 KB (5.9: each animation under 500 KB)
	maxModelBytes  = 8 << 20   // 8 MB
	maxVideoBytes  = 15 << 20  // 15 MB (short videos only)
	maxSide        = 8000
	maxPixels      = 40_000_000
)

// Sizes are the widths of the static WebP copies made of every image: a 320 px thumbnail for
// cards and lists and a 1080 px detail picture. A smaller upload is never enlarged.
var Sizes = []int{320, 1080}

// variantQuality is the WebP quality of the copies (lossy; good for photos at a small size).
const variantQuality = 80

// Processed is a checked file ready to store.
type Processed struct {
	Kind, ContentType, Ext string
	Data                   []byte
	Width, Height          int
	Blurhash               string
	// Variants are the WebP copies by width (images only); their type is VariantType.
	Variants map[int][]byte
	// VariantType and VariantExt describe the copies (image/webp, webp).
	VariantType, VariantExt string
}

// Errors for people.
var (
	errTooLarge    = errors.New("the file is too large")
	errBadImage    = errors.New("this is not a JPEG, PNG or WebP picture we can read")
	errTooBig      = errors.New("the picture is too big (at most 8000 px a side and 40 megapixels)")
	errBadLottie   = errors.New("this is not a Lottie animation we can use (JSON with layers, no outside links)")
	errBadModel    = errors.New("this is not a GLB 3D model")
	errBadVideo    = errors.New("this is not an MP4 video")
	errUnknownKind = errors.New("choose image, lottie, model or video")
)

// Process checks and prepares one upload of a kind.
func Process(kind string, raw []byte) (*Processed, error) {
	switch kind {
	case "image":
		return processImage(raw)
	case "lottie":
		return processLottie(raw)
	case "model":
		return processModel(raw)
	case "video":
		return processVideo(raw)
	}
	return nil, errUnknownKind
}

// processImage decodes, re-encodes and sizes a picture.
func processImage(raw []byte) (*Processed, error) {
	if len(raw) > maxImageBytes {
		return nil, errTooLarge
	}
	if moving, err := processMoving(raw); moving != nil || err != nil {
		return moving, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") {
		return nil, errBadImage
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxSide || cfg.Height > maxSide || cfg.Width*cfg.Height > maxPixels {
		return nil, errTooBig
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errBadImage
	}
	// Pictures with see-through parts stay PNG; everything else becomes JPEG.
	opaque := true
	if o, ok := img.(interface{ Opaque() bool }); ok {
		opaque = o.Opaque()
	}
	out := &Processed{Kind: "image", Width: cfg.Width, Height: cfg.Height, Variants: map[int][]byte{}}
	encode := func(m image.Image) ([]byte, error) {
		var buf bytes.Buffer
		var err error
		if opaque {
			err = jpeg.Encode(&buf, m, &jpeg.Options{Quality: 82})
		} else {
			err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, m)
		}
		return buf.Bytes(), err
	}
	if opaque {
		out.ContentType, out.Ext = "image/jpeg", "jpg"
	} else {
		out.ContentType, out.Ext = "image/png", "png"
	}
	if out.Data, err = encode(img); err != nil {
		return nil, err
	}
	// Static WebP copies, made once now. A picture narrower than a size is copied at its own width
	// (never enlarged), so both sizes always exist and the apps need no fallback logic.
	out.VariantType, out.VariantExt = "image/webp", "webp"
	for _, w := range Sizes {
		var buf bytes.Buffer
		if err := webp.Encode(&buf, resize(img, w), webp.Options{Quality: variantQuality, Method: 4, Exact: !opaque}); err != nil {
			return nil, err
		}
		out.Variants[w] = buf.Bytes()
	}
	out.Blurhash = Blurhash(resize(img, min(32, cfg.Width)), 4, 3)
	return out, nil
}

// resize scales an image to a width, keeping its shape.
func resize(img image.Image, width int) image.Image {
	b := img.Bounds()
	if width >= b.Dx() {
		return img
	}
	height := max(1, b.Dy()*width/b.Dx())
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

// processLottie checks a Lottie animation: JSON with the animation's main fields, under the size
// limit, and no outside links (images must be embedded, so nothing is fetched from anywhere).
func processLottie(raw []byte) (*Processed, error) {
	if len(raw) > maxLottieBytes {
		return nil, errTooLarge
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, errBadLottie
	}
	for _, field := range []string{"v", "fr", "ip", "op", "layers"} {
		if _, ok := doc[field]; !ok {
			return nil, errBadLottie
		}
	}
	lower := strings.ToLower(string(raw))
	if strings.Contains(lower, "http://") || strings.Contains(lower, "https://") || strings.Contains(lower, "<script") {
		return nil, errBadLottie
	}
	compact := new(bytes.Buffer)
	if err := json.Compact(compact, raw); err != nil {
		return nil, errBadLottie
	}
	return &Processed{Kind: "lottie", ContentType: "application/json", Ext: "json", Data: compact.Bytes()}, nil
}

// processModel checks a binary glTF (GLB) file: the magic word, version 2 and a matching length.
func processModel(raw []byte) (*Processed, error) {
	if len(raw) > maxModelBytes {
		return nil, errTooLarge
	}
	if len(raw) < 20 || string(raw[:4]) != "glTF" || binary.LittleEndian.Uint32(raw[4:8]) != 2 || int(binary.LittleEndian.Uint32(raw[8:12])) != len(raw) {
		return nil, errBadModel
	}
	return &Processed{Kind: "model", ContentType: "model/gltf-binary", Ext: "glb", Data: raw}, nil
}

// processVideo checks an MP4 file by its "ftyp" box.
func processVideo(raw []byte) (*Processed, error) {
	if len(raw) > maxVideoBytes {
		return nil, errTooLarge
	}
	if len(raw) < 12 || string(raw[4:8]) != "ftyp" {
		return nil, errBadVideo
	}
	brand := string(raw[8:12])
	if !strings.HasPrefix(brand, "mp4") && !strings.HasPrefix(brand, "iso") && brand != "avc1" && brand != "M4V " {
		return nil, errBadVideo
	}
	return &Processed{Kind: "video", ContentType: "video/mp4", Ext: "mp4", Data: raw}, nil
}

// ---------------------------------------------------------------- blurhash

// base83 is the blurhash alphabet.
const base83 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz#$%*+,-.:;=?@[]^_{|}~"

// encode83 writes value as length base-83 characters.
func encode83(value, length int) string {
	out := make([]byte, length)
	for i := 1; i <= length; i++ {
		digit := (value / int(math.Pow(83, float64(length-i)))) % 83
		out[i-1] = base83[digit]
	}
	return string(out)
}

// toLinear turns an sRGB channel (0–255) into linear light.
func toLinear(v uint32) float64 {
	x := float64(v) / 255
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

// toSRGB turns linear light into an sRGB channel (0–255).
func toSRGB(v float64) int {
	v = math.Max(0, math.Min(1, v))
	if v <= 0.0031308 {
		return int(v*12.92*255 + 0.5)
	}
	return int((1.055*math.Pow(v, 1/2.4)-0.055)*255 + 0.5)
}

// signPow raises |v| to p, keeping the sign.
func signPow(v, p float64) float64 { return math.Copysign(math.Pow(math.Abs(v), p), v) }

// Blurhash makes the short text the apps turn into a soft placeholder while a picture loads
// (https://blurha.sh). xComp and yComp are 1–9.
func Blurhash(img image.Image, xComp, yComp int) string {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	factors := make([][3]float64, 0, xComp*yComp)
	for j := 0; j < yComp; j++ {
		for i := 0; i < xComp; i++ {
			norm := 2.0
			if i == 0 && j == 0 {
				norm = 1
			}
			var f [3]float64
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					basis := norm * math.Cos(math.Pi*float64(i)*float64(x)/float64(w)) * math.Cos(math.Pi*float64(j)*float64(y)/float64(h))
					r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
					f[0] += basis * toLinear(r>>8)
					f[1] += basis * toLinear(g>>8)
					f[2] += basis * toLinear(bl>>8)
				}
			}
			scale := 1 / float64(w*h)
			factors = append(factors, [3]float64{f[0] * scale, f[1] * scale, f[2] * scale})
		}
	}
	hash := encode83((xComp-1)+(yComp-1)*9, 1)
	maxValue := 1.0
	if len(factors) > 1 {
		actual := 0.0
		for _, f := range factors[1:] {
			actual = math.Max(actual, math.Max(math.Abs(f[0]), math.Max(math.Abs(f[1]), math.Abs(f[2]))))
		}
		quant := int(math.Max(0, math.Min(82, math.Floor(actual*166-0.5))))
		maxValue = float64(quant+1) / 166
		hash += encode83(quant, 1)
	} else {
		hash += encode83(0, 1)
	}
	dc := factors[0]
	hash += encode83(toSRGB(dc[0])<<16+toSRGB(dc[1])<<8+toSRGB(dc[2]), 4)
	q := func(v float64) int { return int(math.Max(0, math.Min(18, math.Floor(signPow(v/maxValue, 0.5)*9+9.5)))) }
	for _, f := range factors[1:] {
		hash += encode83(q(f[0])*19*19+q(f[1])*19+q(f[2]), 2)
	}
	return hash
}

// maxMovingBytes bounds GIFs and animated WebPs (kept as uploaded, so their frames play).
const maxMovingBytes = 6 << 20

var errMovingTooBig = errors.New("the moving picture is too big (at most 6 MB; an animated WebP is usually far smaller than a GIF)")

// processMoving keeps a GIF or an animated WebP as it is: re-encoding would keep only the first
// frame. It returns nil, nil for any other picture.
func processMoving(raw []byte) (*Processed, error) {
	var w, h int
	var ct, ext string
	switch {
	case bytes.HasPrefix(raw, []byte("GIF87a")) || bytes.HasPrefix(raw, []byte("GIF89a")):
		cfg, err := gif.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			return nil, errBadImage
		}
		w, h, ct, ext = cfg.Width, cfg.Height, "image/gif", "gif"
	case len(raw) >= 30 && string(raw[0:4]) == "RIFF" && string(raw[8:12]) == "WEBP" && string(raw[12:16]) == "VP8X" && raw[20]&0x02 != 0:
		// VP8X header: flags at 20 (bit 1 = animation), canvas width-1 and height-1 as 24-bit numbers at 24 and 27.
		w = 1 + (int(raw[24]) | int(raw[25])<<8 | int(raw[26])<<16)
		h = 1 + (int(raw[27]) | int(raw[28])<<8 | int(raw[29])<<16)
		ct, ext = "image/webp", "webp"
	default:
		return nil, nil
	}
	if len(raw) > maxMovingBytes {
		return nil, errMovingTooBig
	}
	if w <= 0 || h <= 0 || w > maxSide || h > maxSide || w*h > maxPixels {
		return nil, errTooBig
	}
	return &Processed{Kind: "image", ContentType: ct, Ext: ext, Data: raw, Width: w, Height: h}, nil
}
