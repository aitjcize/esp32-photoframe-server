package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os/exec"
	"strings"
	"testing"

	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
)

func haveCLI(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("epaper-image-convert"); err != nil {
		t.Skip("epaper-image-convert not installed; skipping CLI repro")
	}
}

func grayImg() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 3), G: uint8(80), B: uint8(200), A: 255})
		}
	}
	return img
}

// Auto-rotate (/image) path for a grayscale device with NO stored settings and
// the firmware-reported 16-level gray palette.
func TestGrayscale_AutoRotate_FirmwarePalette(t *testing.T) {
	haveCLI(t)
	proc := NewProcessorService()

	// Exactly what the firmware reports for a GC16 panel.
	const fwPalette = `{"grays":[[0,0,0],[17,17,17],[34,34,34],[51,51,51],[68,68,68],[85,85,85],[102,102,102],[119,119,119],[136,136,136],[153,153,153],[170,170,170],[187,187,187],[204,204,204],[221,221,221],[238,238,238],[255,255,255]]}`
	var pal photoframe.Palette
	if err := json.Unmarshal([]byte(fwPalette), &pal); err != nil {
		t.Fatalf("unmarshal fw palette: %v", err)
	}

	opts := map[string]string{"dimension": "64x48", "format": "png"}
	for k, v := range proc.MapProcessingSettings(nil, &pal, 16) {
		opts[k] = v
	}
	t.Logf("opts: %+v", opts)

	if _, _, err := proc.ProcessImage(grayImg(), opts); err != nil {
		t.Fatalf("ProcessImage failed (this is the 500): %v", err)
	}
}

// Grayscale device with no palette at all (empty column / header).
func TestGrayscale_AutoRotate_NoPalette(t *testing.T) {
	haveCLI(t)
	proc := NewProcessorService()
	opts := map[string]string{"dimension": "64x48", "format": "png"}
	for k, v := range proc.MapProcessingSettings(nil, nil, 16) {
		opts[k] = v
	}
	t.Logf("opts: %+v", opts)
	if _, _, err := proc.ProcessImage(grayImg(), opts); err != nil {
		t.Fatalf("ProcessImage failed (this is the 500): %v", err)
	}
}

// Grayscale device whose X-Color-Palette / stored palette is a COLOR palette
// (named colors, grays empty) — e.g. a panel that was color before the
// display_type changed, or a stale palette row.
func TestGrayscale_AutoRotate_ColorPalette(t *testing.T) {
	haveCLI(t)
	proc := NewProcessorService()
	const colorPalette = `{"black":{"r":2,"g":2,"b":2},"white":{"r":190,"g":200,"b":200},"yellow":{"r":205,"g":202,"b":0},"red":{"r":135,"g":19,"b":0},"blue":{"r":5,"g":64,"b":158},"green":{"r":39,"g":102,"b":60}}`
	var pal photoframe.Palette
	if err := json.Unmarshal([]byte(colorPalette), &pal); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	opts := map[string]string{"dimension": "64x48", "format": "png"}
	for k, v := range proc.MapProcessingSettings(nil, &pal, 16) {
		opts[k] = v
	}
	t.Logf("opts: %+v", opts)
	if _, _, err := proc.ProcessImage(grayImg(), opts); err != nil {
		t.Fatalf("ProcessImage failed (this is the 500): %v", err)
	}
}

// The backend never hardcodes a gray ramp: a grayscale device with no
// calibration uses the CLI's built-in grayscale16 preset, and a device that
// reported its measured luminance endpoints passes those through for the CLI
// to derive the perceived ramp.
func TestGrayscale_OptsUsePresetOrEndpoints(t *testing.T) {
	proc := NewProcessorService()

	// No device palette -> built-in preset, no hardcoded palette JSON.
	opts := proc.MapProcessingSettings(nil, nil, 16)
	if got := opts["palette-preset"]; got != "grayscale16" {
		t.Errorf("no-palette grayscale: palette-preset = %q, want grayscale16", got)
	}
	if _, ok := opts["palette"]; ok {
		t.Error("no-palette grayscale: should not emit a hardcoded palette JSON")
	}

	// Device-reported luminance endpoints -> passed to the CLI for derivation.
	black, white := 0.02, 0.90
	pal := &photoframe.Palette{BlackY: &black, WhiteY: &white}
	opts = proc.MapProcessingSettings(nil, pal, 16)
	if opts["gray-black-y"] != "0.02" || opts["gray-white-y"] != "0.9" {
		t.Errorf("endpoints: gray-black-y=%q gray-white-y=%q, want 0.02/0.9",
			opts["gray-black-y"], opts["gray-white-y"])
	}
	if _, ok := opts["palette-preset"]; ok {
		t.Error("endpoints: should pass gray-*-y, not palette-preset")
	}
}

// /image (auto-rotate) path for a grayscale device that reported its measured
// luminance endpoints -- the CLI must accept --gray-black-y/--gray-white-y.
func TestGrayscale_AutoRotate_CalibratedEndpoints(t *testing.T) {
	haveCLI(t)
	proc := NewProcessorService()
	black, white := 0.03, 0.85
	pal := &photoframe.Palette{BlackY: &black, WhiteY: &white}
	opts := map[string]string{"dimension": "64x48", "format": "png"}
	for k, v := range proc.MapProcessingSettings(nil, pal, 16) {
		opts[k] = v
	}
	t.Logf("opts: %+v", opts)
	if _, _, err := proc.ProcessImage(grayImg(), opts); err != nil {
		t.Fatalf("ProcessImage with calibrated endpoints failed: %v", err)
	}
}

// Grayscale device with a full processing-settings preset (the grayscale preset
// the webapp applies) plus the firmware palette.
func TestGrayscale_AutoRotate_WithSettings(t *testing.T) {
	haveCLI(t)
	proc := NewProcessorService()
	settings := &photoframe.ProcessingSettings{
		Exposure: 1, Saturation: 1, Contrast: 1, ToneMode: "contrast",
		ColorMethod: "ordered", DitherAlgorithm: "floyd-steinberg", CompressDynamicRange: true,
	}
	const fwPalette = `{"grays":[[0,0,0],[17,17,17],[34,34,34],[51,51,51],[68,68,68],[85,85,85],[102,102,102],[119,119,119],[136,136,136],[153,153,153],[170,170,170],[187,187,187],[204,204,204],[221,221,221],[238,238,238],[255,255,255]]}`
	var pal photoframe.Palette
	_ = json.Unmarshal([]byte(fwPalette), &pal)
	opts := map[string]string{"dimension": "64x48", "format": "png"}
	for k, v := range proc.MapProcessingSettings(settings, &pal, 16) {
		opts[k] = v
	}
	t.Logf("opts: %+v", opts)
	if _, _, err := proc.ProcessImage(grayImg(), opts); err != nil {
		t.Fatalf("ProcessImage failed (this is the 500): %v", err)
	}
}

// A 4-gray ("gc4") device: the CLI is told its level count, both with and
// without the device's luminance endpoints.
func TestGrayscale_FourLevelOpts(t *testing.T) {
	proc := NewProcessorService()

	opts := proc.MapProcessingSettings(nil, nil, 4)
	if opts["palette-preset"] != "grayscale4" || opts["gray-levels"] != "4" {
		t.Errorf("no-palette gc4: palette-preset=%q gray-levels=%q, want grayscale4/4",
			opts["palette-preset"], opts["gray-levels"])
	}

	black, white := 0.02, 0.90
	opts = proc.MapProcessingSettings(nil, &photoframe.Palette{BlackY: &black, WhiteY: &white}, 4)
	if opts["gray-levels"] != "4" || opts["gray-black-y"] != "0.02" {
		t.Errorf("calibrated gc4: gray-levels=%q gray-black-y=%q, want 4/0.02",
			opts["gray-levels"], opts["gray-black-y"])
	}

	// A black and white ("bw") panel: two levels, and no palette preset (the
	// converter has none for two levels; --gray-levels builds the ramp)
	opts = proc.MapProcessingSettings(nil, nil, 2)
	if opts["gray-levels"] != "2" || opts["processing-preset"] != "grayscale" {
		t.Errorf("no-palette bw: gray-levels=%q processing-preset=%q, want 2/grayscale",
			opts["gray-levels"], opts["processing-preset"])
	}
	if p, ok := opts["palette-preset"]; ok {
		t.Errorf("no-palette bw: palette-preset=%q, want none", p)
	}
	opts = proc.MapProcessingSettings(nil, &photoframe.Palette{BlackY: &black, WhiteY: &white}, 2)
	if opts["gray-levels"] != "2" || opts["gray-white-y"] != "0.9" {
		t.Errorf("calibrated bw: gray-levels=%q gray-white-y=%q, want 2/0.9",
			opts["gray-levels"], opts["gray-white-y"])
	}

	// GC16 and color panels get no --gray-levels: converters before 0.1.22
	// don't know the flag
	if _, ok := proc.MapProcessingSettings(nil, nil, 16)["gray-levels"]; ok {
		t.Error("GC16: should not emit gray-levels")
	}
	if _, ok := proc.MapProcessingSettings(nil, &photoframe.Palette{BlackY: &black, WhiteY: &white}, 16)["gray-levels"]; ok {
		t.Error("calibrated GC16: should not emit gray-levels")
	}
	if _, ok := proc.MapProcessingSettings(nil, nil, 0)["gray-levels"]; ok {
		t.Error("color panel: should not emit gray-levels")
	}
}

// The converter dithers a gc4 device's picture to the four levels 0, 85, 170
// and 255, and a bw device's to 0 and 255 (needs epaper-image-convert 0.1.22
// or later).
func TestGrayscale_FewLevelOutput(t *testing.T) {
	haveCLI(t)
	out, err := exec.Command("epaper-image-convert", "--version").Output()
	if err != nil {
		t.Fatalf("epaper-image-convert --version: %v", err)
	}
	var major, minor, patch int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "%d.%d.%d", &major, &minor, &patch); err != nil {
		t.Fatalf("parse converter version %q: %v", out, err)
	}
	if major == 0 && (minor < 1 || (minor == 1 && patch < 22)) {
		t.Skipf("epaper-image-convert %s predates 4-level grayscale (0.1.22)", strings.TrimSpace(string(out)))
	}
	proc := NewProcessorService()
	black, white := 0.03, 0.85
	for _, levels := range []int{4, 2} {
		step := uint32(255 / (levels - 1))
		for _, pal := range []*photoframe.Palette{nil, {BlackY: &black, WhiteY: &white}} {
			opts := map[string]string{"dimension": "64x48", "format": "png"}
			for k, v := range proc.MapProcessingSettings(nil, pal, ColorModel(levels)) {
				opts[k] = v
			}
			out, _, err := proc.ProcessImage(grayImg(), opts)
			if err != nil {
				t.Fatalf("ProcessImage failed: %v", err)
			}
			img, err := png.Decode(bytes.NewReader(out))
			if err != nil {
				t.Fatalf("decode output: %v", err)
			}
			b := img.Bounds()
			for y := b.Min.Y; y < b.Max.Y; y++ {
				for x := b.Min.X; x < b.Max.X; x++ {
					r, _, _, _ := img.At(x, y).RGBA()
					if v := r >> 8; v%step != 0 {
						t.Fatalf("%d levels: pixel (%d,%d) = %d, not one of the levels", levels, x, y, v)
					}
				}
			}
		}
	}
}
