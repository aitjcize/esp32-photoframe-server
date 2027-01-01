package service

import (
	"bytes"
	"context"
	"image/jpeg"
	"slices"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

// WidgetPicture is a widget alone in one of its sizes, with its sample data.
type WidgetPicture struct {
	Size  string `json:"size"`
	Image []byte `json:"image"` // JPEG
	// What is wrong with it, for its author
	Problems []string `json:"problems,omitempty"`
}

// WidgetPictures draws each size of a widget, installed or not.
func (p *PagePainter) WidgetPictures(ctx context.Context, w *widget.Widget) ([]WidgetPicture, error) {
	out := []WidgetPicture{}
	for _, size := range w.Sizes {
		if size == widget.SizePhoto {
			continue // Only ours, below a whole page
		}
		res, err := p.painter.Paint(ctx, widget.SampleScene(w, size, 800, 480, ColorModelFor(&model.Device{}).Inks(), false))
		if err != nil {
			return nil, err
		}
		var shot bytes.Buffer
		if err := jpeg.Encode(&shot, res.Image, &jpeg.Options{Quality: 90}); err != nil {
			return nil, err
		}
		one := WidgetPicture{Size: size, Image: shot.Bytes()}
		say := func(what string) {
			if !slices.Contains(one.Problems, what) {
				one.Problems = append(one.Problems, what)
			}
		}
		for _, item := range res.Items {
			if item.Err != nil {
				say(item.Err.Error())
			}
			for _, problem := range item.Problems {
				say(problem)
			}
			if item.Cut {
				say("part of it is outside its space")
			}
		}
		out = append(out, one)
	}
	return out, nil
}
