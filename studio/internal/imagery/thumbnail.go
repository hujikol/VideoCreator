package imagery

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/fogleman/gg"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
)

// CoverCropJPEG resizes and center-crops an artwork image to uniform targetW x targetH JPEG dimensions.
func CoverCropJPEG(imagePath string, targetW, targetH int, outPath string) error {
	img, err := loadAndCover(imagePath, targetW, targetH)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		return err
	}
	return os.WriteFile(outPath, buf.Bytes(), 0o644)
}

// RenderChannelBrandOverlay generates a transparent 1920x1080 PNG for the intro channel-name fade-in/fade-out.
func RenderChannelBrandOverlay(brandName, fontPath, outPath string) error {
	brand := strings.TrimSpace(brandName)
	if brand == "" {
		brand = "Midnight Vinyl Lounge"
	}
	dc := gg.NewContext(1920, 1080)
	dc.Clear()

	face := loadFontFace(fontPath, 54)
	dc.SetFontFace(face)

	// Subtle dark shadow + warm translucent underline + crisp channel title in lower center.
	yText := 890.0
	dc.SetRGBA(0, 0, 0, 0.72)
	dc.DrawStringAnchored(brand, 963, yText+3, 0.5, 0.5)

	dc.SetColor(color.NRGBA{R: 248, G: 250, B: 252, A: 240})
	dc.DrawStringAnchored(brand, 960, yText, 0.5, 0.5)

	dc.SetColor(color.NRGBA{R: 245, G: 199, B: 102, A: 210})
	dc.DrawRoundedRectangle(960-60, yText+38, 120, 4, 2)
	dc.Fill()

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dc.Image()); err != nil {
		return err
	}
	return os.WriteFile(outPath, buf.Bytes(), 0o644)
}

func loadAndCover(imagePath string, targetW, targetH int) (image.Image, error) {
	if imagePath == "" {
		return fallbackBackdrop(targetW, targetH), nil
	}
	f, err := os.Open(imagePath)
	if err != nil {
		return nil, fmt.Errorf("open artwork %s: %w", imagePath, err)
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode artwork %s: %w", imagePath, err)
	}

	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	scale := math.Max(float64(targetW)/float64(sw), float64(targetH)/float64(sh))
	nw := int(math.Round(float64(sw) * scale))
	nh := int(math.Round(float64(sh) * scale))

	scaled := image.NewRGBA(image.Rect(0, 0, nw, nh))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), src, sb, xdraw.Over, nil)

	ox := (nw - targetW) / 2
	oy := (nh - targetH) / 2
	cropped := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	xdraw.Copy(cropped, image.Point{}, scaled, image.Rect(ox, oy, ox+targetW, oy+targetH), xdraw.Src, nil)
	return cropped, nil
}

func fallbackBackdrop(w, h int) image.Image {
	dc := gg.NewContext(w, h)
	g := gg.NewLinearGradient(0, 0, float64(w), float64(h))
	g.AddColorStop(0, color.NRGBA{R: 15, G: 23, B: 42, A: 255})
	g.AddColorStop(1, color.NRGBA{R: 49, G: 46, B: 129, A: 255})
	dc.SetFillStyle(g)
	dc.DrawRectangle(0, 0, float64(w), float64(h))
	dc.Fill()
	return dc.Image()
}

func loadFontFace(fontPath string, size float64) font.Face {
	if fontPath != "" {
		if b, err := os.ReadFile(fontPath); err == nil {
			if ft, err := opentype.Parse(b); err == nil {
				if face, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull}); err == nil {
					return face
				}
			}
		}
	}
	return basicfont.Face7x13
}
