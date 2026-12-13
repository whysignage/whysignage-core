package matchday

import (
	"bytes"
	"errors"
	"image/png"
)

const MaxLogoBytes = 250000

// NormalizePNG bounds the decoded raster and strips all metadata by encoding it again.
func NormalizePNG(raw []byte) ([]byte, error) {
	if len(raw) == 0 || len(raw) > MaxLogoBytes {
		return nil, errors.New("invalid PNG length")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 512 || cfg.Height > 512 {
		return nil, errors.New("invalid PNG dimensions")
	}
	im, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("invalid PNG")
	}
	var out bytes.Buffer
	if err := png.Encode(&out, im); err != nil || out.Len() > MaxLogoBytes {
		return nil, errors.New("PNG too large")
	}
	return out.Bytes(), nil
}
