package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
	_ "golang.org/x/image/bmp" // Register BMP decoder
)

type ProcessorService struct {
}

func NewProcessorService() *ProcessorService {
	return &ProcessorService{}
}

// ColorModel is how the converter reduces an image to what a panel shows:
// ColorPalette (0) quantizes and dithers to the 6-ink Spectra palette,
// calibrated by the device's measured palette when it reports one;
// ColorFourInks does so without blue and green; a positive value dithers to that many gray levels; ColorOnDevice sends
// tone-mapped full color to a panel that quantizes and dithers on its own,
// and would do it a second time.
type ColorModel int

const (
	ColorPalette  ColorModel = 0
	ColorOnDevice ColorModel = -1
	ColorFourInks ColorModel = -2
)

// GrayLevels is the number of gray levels to dither to, 0 for none.
func (c ColorModel) GrayLevels() int {
	if c < 0 {
		return 0
	}
	return int(c)
}

// Inks are the colors widgets can use on such a panel.
func (c ColorModel) Inks() widget.Inks {
	switch {
	case c == ColorFourInks:
		return widget.InksFour
	case c == ColorOnDevice:
		return widget.InksAny
	case c.GrayLevels() == 2:
		return widget.InksTwo
	case c.GrayLevels() > 0:
		return widget.InksGray
	default:
		return widget.InksSix
	}
}

// ColorModelFor picks a known device's color model.
func ColorModelFor(d *model.Device) ColorModel {
	if d.DithersOnDevice() {
		return ColorOnDevice
	}
	if d.DisplayType == model.DisplayTypeBWRY {
		return ColorFourInks
	}
	return ColorModel(d.GrayLevels())
}

// fourInkPalette is the palette of a panel without blue and green: the two
// look like black, so the converter, which takes the first of equally near
// colors, never picks them. A panel that reported no colors gets the PicPak's.
func fourInkPalette(p *photoframe.Palette) *photoframe.Palette {
	four := photoframe.Palette{
		Black:  photoframe.PaletteColor{R: 18, G: 20, B: 18},
		White:  photoframe.PaletteColor{R: 205, G: 206, B: 198},
		Yellow: photoframe.PaletteColor{R: 202, G: 174, B: 62},
		Red:    photoframe.PaletteColor{R: 164, G: 63, B: 55},
	}
	if p != nil && !p.IsGrayscale() {
		four = *p
	}
	four.Blue, four.Green = four.Black, four.Black
	return &four
}

// MapProcessingSettings maps a device's processing settings and palette to
// epaper-image-convert options for the panel's color model. For
// ColorOnDevice that includes PNG output: the epdgz format holds palette
// indices, not full color.
func (s *ProcessorService) MapProcessingSettings(settings *photoframe.ProcessingSettings, palette *photoframe.Palette, colors ColorModel) map[string]string {
	grayLevels := colors.GrayLevels()
	opts := make(map[string]string)
	if colors == ColorFourInks {
		palette = fourInkPalette(palette)
	}

	// Tone/dither options come from the device's stored settings. When settings
	// are absent (e.g. a push to a device that never saved any), emit none and
	// let the CLI use its sane defaults -- emitting zeros here would, for
	// example, force exposure/contrast to 0 and render a black image. The
	// palette below is still emitted so a grayscale panel dithers to gray.
	if settings == nil && grayLevels > 0 {
		// The frame's own default on a grayscale panel is the converter's
		// grayscale preset (processing_settings_get_defaults); the CLI's own
		// default, balanced, is the color panels' one
		opts["processing-preset"] = "grayscale"
	}
	if settings != nil {
		opts["exposure"] = fmt.Sprintf("%v", settings.Exposure)
		opts["saturation"] = fmt.Sprintf("%v", settings.Saturation)
		if settings.ToneMode != "" {
			opts["tone-mode"] = settings.ToneMode
		}
		opts["contrast"] = fmt.Sprintf("%v", settings.Contrast)
		if settings.ToneMode == "scurve" {
			opts["scurve-strength"] = fmt.Sprintf("%v", settings.Strength)
			opts["scurve-shadow"] = fmt.Sprintf("%v", settings.ShadowBoost)
			opts["scurve-highlight"] = fmt.Sprintf("%v", settings.HighlightCompress)
			opts["scurve-midpoint"] = fmt.Sprintf("%v", settings.Midpoint)
		}
		if colors != ColorOnDevice {
			if settings.ColorMethod != "" {
				opts["color-method"] = settings.ColorMethod
			}
			if settings.DitherAlgorithm != "" {
				opts["dither-algorithm"] = settings.DitherAlgorithm
			}
			// Both branches are needed: the CLI's default preset (balanced) has
			// compression on, so omitting the flag does not turn it off.
			if settings.CompressDynamicRange {
				opts["compress-dynamic-range"] = "" // Boolean flag
			} else {
				opts["no-compress-dynamic-range"] = ""
			}
		}
		// Device-synced layout (firmware >= scaleMode support); overrides the
		// legacy per-device display_mode the caller may have set
		if settings.ScaleMode != "" {
			opts["scale-mode"] = settings.ScaleMode
		}
		if settings.BackgroundColor != "" {
			opts["background-color"] = settings.BackgroundColor
		}
	}

	switch {
	case colors == ColorOnDevice:
		// Tone mapping above still applies; palette quantization, dithering
		// and compression to a measured palette don't. Even with no stored
		// settings: the CLI's defaults would compress and dither.
		opts["no-compress-dynamic-range"] = "" // Boolean flag
		opts["skip-dithering"] = ""            // Boolean flag
		opts["format"] = "png"
	case grayLevels > 0:
		// The whole gray palette (theoretical output ramp + the calibrated
		// perceived ramp) lives in epaper-image-convert -- we never hardcode a
		// gray ramp here. If the device reported its measured luminance endpoints
		// (Y of full black/white), pass them so the CLI derives the panel's
		// perceived ramp; otherwise fall back to the built-in ramp for its
		// number of levels: the grayscale16 / grayscale4 preset, or for any
		// other count (2 on a black and white panel, which has no preset)
		// --gray-levels alone with the CLI's default endpoints. 16 levels is
		// the CLI's default, and --gray-levels (new in 0.1.22) is passed only
		// for other counts so an older converter keeps working for GC16
		// devices.
		if grayLevels != 16 {
			opts["gray-levels"] = fmt.Sprintf("%d", grayLevels)
		}
		if palette != nil && palette.BlackY != nil && palette.WhiteY != nil {
			opts["gray-black-y"] = fmt.Sprintf("%v", *palette.BlackY)
			opts["gray-white-y"] = fmt.Sprintf("%v", *palette.WhiteY)
			if palette.Gamma != nil {
				opts["gray-gamma"] = fmt.Sprintf("%v", *palette.Gamma)
			}
		} else if grayLevels == 16 || grayLevels == 4 {
			opts["palette-preset"] = fmt.Sprintf("grayscale%d", grayLevels)
		}
	case palette != nil:
		blue, green := map[string]int{"r": 0, "g": 0, "b": 255}, map[string]int{"r": 0, "g": 255, "b": 0}
		if colors == ColorFourInks {
			// A background in one of them isn't dithered
			blue, green = map[string]int{"r": 0, "g": 0, "b": 0}, map[string]int{"r": 0, "g": 0, "b": 0}
		}
		paletteWrapper := map[string]interface{}{
			"theoretical": map[string]interface{}{
				"black":  map[string]int{"r": 0, "g": 0, "b": 0},
				"white":  map[string]int{"r": 255, "g": 255, "b": 255},
				"yellow": map[string]int{"r": 255, "g": 255, "b": 0},
				"red":    map[string]int{"r": 255, "g": 0, "b": 0},
				"blue":   blue,
				"green":  green,
			},
			"perceived": palette,
		}
		paletteJSON, err := json.Marshal(paletteWrapper)
		if err == nil {
			opts["palette"] = string(paletteJSON)
		}
	}

	return opts
}

// MapFlatSettings is MapProcessingSettings for a page of text and flat colors.
// The tone settings are for photos, and compressing white to the panel's range
// leaves stray dots all over the paper.
func (s *ProcessorService) MapFlatSettings(palette *photoframe.Palette, colors ColorModel) map[string]string {
	opts := s.MapProcessingSettings(&photoframe.ProcessingSettings{
		Exposure: 1, Saturation: 1, Contrast: 1, ToneMode: "contrast",
		ColorMethod: "rgb", DitherAlgorithm: "floyd-steinberg",
	}, palette, colors)
	opts[losslessInput] = ""
	return opts
}

// TonePhoto adjusts a photo for a panel as MapProcessingSettings has a whole
// picture adjusted, but without dithering it: for a page with flat colors
// around the photo.
func (s *ProcessorService) TonePhoto(photo image.Image, settings *photoframe.ProcessingSettings, palette *photoframe.Palette, colors ColorModel) (image.Image, error) {
	opts := s.MapProcessingSettings(settings, palette, colors)
	size := photo.Bounds()
	opts["dimension"] = fmt.Sprintf("%dx%d", size.Dx(), size.Dy())
	opts["scale-mode"] = "cover"
	opts["skip-dithering"] = ""
	opts["format"] = "png"
	delete(opts, "background-color")
	toned, _, err := s.ProcessImage(photo, opts)
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(toned))
}

// losslessInput is an option for ProcessImage itself: a picture with flat
// colors and text rather than a photo, which JPEG would blur.
const losslessInput = "lossless-input"

func (s *ProcessorService) ProcessImage(img image.Image, options map[string]string) ([]byte, []byte, error) {
	// 1. Create temp directory for this operation
	tmpDir, err := os.MkdirTemp("", "process-*")
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	// 2. Save input image: JPEG, except lossless PNG when the output is
	// full color (ColorOnDevice). Without dithering to hide them, JPEG
	// artifacts around overlay text would show on the panel.
	_, lossless := options["skip-dithering"]
	if _, ok := options[losslessInput]; ok {
		lossless = true
		delete(options, losslessInput)
	}
	inputPath := filepath.Join(tmpDir, "source.jpg")
	if lossless {
		inputPath = filepath.Join(tmpDir, "source.png")
	}
	f, err := os.Create(inputPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create input file: %w", err)
	}

	if lossless {
		// Thrown away after the conversion, so favour speed over size
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img)
	} else {
		err = jpeg.Encode(f, img, &jpeg.Options{Quality: 95})
	}
	if err != nil {
		f.Close()
		return nil, nil, fmt.Errorf("failed to encode input image: %w", err)
	}
	f.Close()

	// 3. Orientation is passed through to CLI as --orientation flag.
	// The CLI swaps dims, processes at oriented dimensions, then rotates
	// output to native panel layout.

	// Prepare output paths
	format := "epdgz"
	if f, ok := options["format"]; ok {
		format = f
		delete(options, "format")
	}
	outputExt := format
	if format == "epdgz" {
		outputExt = "epdgz"
	}
	outputPath := filepath.Join(tmpDir, "output."+outputExt)
	thumbPath := filepath.Join(tmpDir, "thumbnail.jpg")

	// 4. Prepare CLI arguments for epaper-image-convert
	// epaper-image-convert input.jpg output.{epdgz,png} -d WxH -f {format} -t thumbnail.jpg [options]
	args := []string{inputPath, outputPath, "-f", format}

	// Add dimension if specified
	if dimension, ok := options["dimension"]; ok {
		args = append(args, "-d", dimension)
	}

	// The thumbnail is the picture before dithering. As large as the panel, but
	// not enlarged: see Thumbnail for the frame's
	args = append(args, "-t", thumbPath)
	var w, h int
	if n, _ := fmt.Sscanf(options["dimension"], "%dx%d", &w, &h); n == 2 && max(w, h) > 0 {
		args = append(args, "--thumbnail-max-dimension", strconv.Itoa(min(max(w, h), frameLargeSide)))
	}

	// Add other options (excluding dimension which we already handled)
	for k, v := range options {
		if k != "dimension" {
			if v == "" {
				// Boolean flag
				args = append(args, "--"+k)
			} else {
				args = append(args, "--"+k, v)
			}
		}
	}

	// Make verbose
	args = append(args, "-v")
	log.Println("Processing image with arguments: ", args)

	cmd := exec.Command("epaper-image-convert", args...)

	// Capture output for debugging
	output, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Printf("CLI execution failed: %s\nOutput: %s\n", err, string(output))
		return nil, nil, fmt.Errorf("cli execution failed: %s", err)
	}

	// Log CLI output for debug
	log.Printf("CLI Output: %s\n", string(output))

	// 5. Read outputs
	processedBytes, err := os.ReadFile(outputPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read processed image: %s. CLI Output: %s", err, string(output))
	}

	thumbBytes, err := os.ReadFile(thumbPath)
	if err != nil {
		// If thumbnail missing, maybe acceptable? But CLI should generate it.
		// We'll return nil for thumbBytes if missing, handling it gracefully
		fmt.Printf("Warning: Thumbnail not generated by CLI. Path: %s\n", thumbPath)
		thumbBytes = nil
	} else {
		// fmt.Printf("Processor: Successfully generated thumb (%d bytes)\n", len(thumbBytes))
	}

	return processedBytes, thumbBytes, nil
}
