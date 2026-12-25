package faces

import "image"

// Cover crops a photo around its center, unless that would cut the head of the
// person it is of. The app has the same rule, and the same cases in its tests.

const (
	// Of a photo's shorter side: a smaller face is not what it is of
	minFaceSize = 0.12
	// Of the largest face: smaller ones are in the background
	minFaceShare = 0.5
	// A face ends at the forehead. Its head reaches this much further, of the
	// face's height and width. Measured on portraits, one of them from the side.
	hairAbove  = 0.4
	chinBelow  = 0.1
	headBeside = 0.3
	// Left around a head that has to be moved into view, of its size
	margin = 0.1
)

// Area is a part of a photo, as fractions of its width and height.
type Area struct{ X, Y, W, H float64 }

// Subject is the area of a photo of photoW × photoH to keep when it is
// cropped to the shape boxW × boxH: the heads of its main faces, or of the
// largest when they don't all fit. False when no face is large enough.
func Subject(found []Face, photoW, photoH, boxW, boxH int) (Area, bool) {
	var main []Face
	var largest float64
	for _, f := range found {
		size := max(f.W*float64(photoW), f.H*float64(photoH))
		if size < minFaceSize*float64(min(photoW, photoH)) {
			continue
		}
		if len(main) == 0 { // Detect gives the largest first
			largest = f.W * f.H
		} else if f.W*f.H < largest*minFaceShare*minFaceShare {
			continue
		}
		main = append(main, f)
	}
	if len(main) == 0 {
		return Area{}, false
	}
	first := head(main[0])
	x1, y1, x2, y2 := first.X, first.Y, first.X+first.W, first.Y+first.H
	for _, f := range main[1:] {
		h := head(f)
		x1, y1 = min(x1, h.X), min(y1, h.Y)
		x2, y2 = max(x2, h.X+h.W), max(y2, h.Y+h.H)
	}
	seenW, seenH := visible(photoW, photoH, boxW, boxH)
	if x2-x1 > seenW || y2-y1 > seenH {
		return first, true
	}
	return Area{x1, y1, x2 - x1, y2 - y1}, true
}

// head is where the head of a face is, as far as it is in the photo.
func head(f Face) Area {
	x1, y1 := max(0, f.X-headBeside*f.W), max(0, f.Y-hairAbove*f.H)
	x2, y2 := min(1, f.X+(1+headBeside)*f.W), min(1, f.Y+(1+chinBelow)*f.H)
	return Area{x1, y1, x2 - x1, y2 - y1}
}

// visible is how much of a photo's width and height cover shows in a box.
func visible(photoW, photoH, boxW, boxH int) (float64, float64) {
	photo, box := float64(photoW)*float64(boxH), float64(boxW)*float64(photoH)
	return min(1, box/photo), min(1, photo/box)
}

// Position is where to crop a photo to a box and keep the area in view: the
// share of what is cut off that is cut off at the left and at the top, as in
// CSS's object-position. Halves are the center.
func Position(keep Area, photoW, photoH, boxW, boxH int) (float64, float64) {
	w, h := visible(photoW, photoH, boxW, boxH)
	return position(keep.X, keep.X+keep.W, w), position(keep.Y, keep.Y+keep.H, h)
}

// position of the seen part of one side, for what is from a to b on it.
func position(a, b, seen float64) float64 {
	const slack = 1e-9
	cut := 1 - seen
	if cut < slack {
		return 0.5
	}
	start := cut / 2
	if a >= start-slack && b <= start+seen+slack {
		return 0.5
	}
	room := margin * (b - a)
	from, to := max(0, a-room), min(1, b+room)
	switch {
	case to-from > seen:
		start = (a + b - seen) / 2
	case from < start:
		start = from
	default:
		start = to - seen
	}
	return min(1, max(0, start/cut))
}

// Crop is the Position to crop a photo at to keep its faces: the center when
// there are none.
func Crop(photo image.Image, boxW, boxH int) (float64, float64) {
	size := photo.Bounds()
	if boxW <= 0 || boxH <= 0 { // Not worth a look
		return 0.5, 0.5
	}
	return CropFor(Detect(photo), size.Dx(), size.Dy(), boxW, boxH)
}

// CropFor is Crop with the faces already found, for several boxes.
func CropFor(found []Face, photoW, photoH, boxW, boxH int) (float64, float64) {
	if min(photoW, photoH, boxW, boxH) <= 0 {
		return 0.5, 0.5
	}
	keep, ok := Subject(found, photoW, photoH, boxW, boxH)
	if !ok {
		return 0.5, 0.5
	}
	return Position(keep, photoW, photoH, boxW, boxH)
}
