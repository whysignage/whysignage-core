package api

import (
	"bytes"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"strings"
)

// fitImageToCanvas crops raw raster bytes centered to the target aspect ratio and bilinear-resizes
// cleanly to (targetW, targetH) in pure Go. SVG and WebP payloads are preserved verbatim.
func fitImageToCanvas(raw []byte, mimeType string, targetW, targetH int) ([]byte, string, int, int, error) {
	m := strings.ToLower(strings.TrimSpace(mimeType))
	if strings.Contains(m, "svg") || strings.Contains(m, "webp") || targetW <= 0 || targetH <= 0 {
		return raw, mimeType, targetW, targetH, nil
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		// If upstream returned unknown format, keep bytes intact without failing request.
		return raw, mimeType, targetW, targetH, nil
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw == targetW && sh == targetH && m == "image/png" {
		return raw, "image/png", targetW, targetH, nil
	}
	if sw <= 0 || sh <= 0 {
		return raw, mimeType, targetW, targetH, nil
	}

	targetRatio := float64(targetW) / float64(targetH)
	srcRatio := float64(sw) / float64(sh)

	cropX, cropY, cropW, cropH := sb.Min.X, sb.Min.Y, sw, sh
	if srcRatio > targetRatio {
		cropW = int(math.Round(float64(sh) * targetRatio))
		if cropW < 1 {
			cropW = 1
		}
		cropX = sb.Min.X + (sw-cropW)/2
	} else if srcRatio < targetRatio {
		cropH = int(math.Round(float64(sw) / targetRatio))
		if cropH < 1 {
			cropH = 1
		}
		cropY = sb.Min.Y + (sh-cropH)/2
	}

	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	xScale := float64(cropW) / float64(targetW)
	yScale := float64(cropH) / float64(targetH)

	for y := 0; y < targetH; y++ {
		sy := float64(cropY) + (float64(y)+0.5)*yScale - 0.5
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		if y0 < cropY {
			y0 = cropY
		}
		if y1 >= cropY+cropH {
			y1 = cropY + cropH - 1
		}
		fy := sy - float64(y0)
		if fy < 0 {
			fy = 0
		}
		for x := 0; x < targetW; x++ {
			sx := float64(cropX) + (float64(x)+0.5)*xScale - 0.5
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			if x0 < cropX {
				x0 = cropX
			}
			if x1 >= cropX+cropW {
				x1 = cropX + cropW - 1
			}
			fx := sx - float64(x0)
			if fx < 0 {
				fx = 0
			}

			c00 := color.RGBAModel.Convert(src.At(x0, y0)).(color.RGBA)
			c10 := color.RGBAModel.Convert(src.At(x1, y0)).(color.RGBA)
			c01 := color.RGBAModel.Convert(src.At(x0, y1)).(color.RGBA)
			c11 := color.RGBAModel.Convert(src.At(x1, y1)).(color.RGBA)

			lerp := func(a, b, c, d uint8) uint8 {
				top := (1-fx)*float64(a) + fx*float64(b)
				bot := (1-fx)*float64(c) + fx*float64(d)
				val := math.Round((1-fy)*top + fy*bot)
				if val < 0 {
					return 0
				}
				if val > 255 {
					return 255
				}
				return uint8(val)
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: lerp(c00.R, c10.R, c01.R, c11.R),
				G: lerp(c00.G, c10.G, c01.G, c11.G),
				B: lerp(c00.B, c10.B, c01.B, c11.B),
				A: lerp(c00.A, c10.A, c01.A, c11.A),
			})
		}
	}

	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, "", 0, 0, err
	}
	return out.Bytes(), "image/png", targetW, targetH, nil
}
