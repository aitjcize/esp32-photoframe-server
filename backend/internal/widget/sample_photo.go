package widget

import (
	"image"
	"image/color"
	"math"
	"sync"
)

// SamplePhoto is the photo in previews: hills under an evening sky.
var SamplePhoto = sync.OnceValue(func() image.Image {
	const w, h = 800, 600
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		far := 330 + 40*math.Sin(float64(x)/90)
		near := 430 + 50*math.Sin(float64(x)/140+2)
		for y := range h {
			t := float64(y) / h
			c := color.RGBA{uint8(90 + 260*t*0.6), uint8(140 + 60*t), uint8(210 - 90*t), 255}
			switch {
			case float64(y) > near:
				c = color.RGBA{40, 92, 52, 255}
			case float64(y) > far:
				c = color.RGBA{78, 120, 108, 255}
			case (x-560)*(x-560)+(y-190)*(y-190) < 45*45:
				c = color.RGBA{250, 214, 120, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return Prepare(img)
})
