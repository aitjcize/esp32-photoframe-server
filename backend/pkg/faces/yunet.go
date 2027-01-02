// Package faces finds the faces a photo is of, so a crop can keep them.
//
// The detector is YuNet (face_detection_yunet_2023mar in the OpenCV model
// zoo, MIT, LICENSE.yunet), written out here because it is small enough not
// to need a machine learning runtime. The app has the same one in Dart, with
// the same weights: a change here goes there too.
package faces

import (
	_ "embed"
	"encoding/binary"
	"image"
	"math"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"

	"golang.org/x/image/draw"
)

//go:embed yunet.bin
var weights []byte

const (
	// Longest side of what the detector is given. At half of it, a face seen
	// from the side is easily missed.
	inputSize = 640
	// The last level of the network sees blocks of this many pixels
	inputStep = 32
	minScore  = 0.7
	// Boxes overlapping more than this are the same face
	maxOverlap = 0.3
)

// Face is where a face is, as fractions of the photo's width and height.
type Face struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Score float64 `json:"score"`
	// How far the nose is to the right of between the eyes, of the face's
	// width: a face turned that way in the photo. Negative to the left.
	Turn float64 `json:"turn"`
}

// plane is channels × height × width numbers.
type plane struct {
	c, h, w int
	v       []float32
}

func newPlane(c, h, w int) plane { return plane{c, h, w, make([]float32, c*h*w)} }

func (p plane) channel(i int) []float32 { return p.v[i*p.h*p.w : (i+1)*p.h*p.w] }

type conv struct {
	in, out      int
	weight, bias []float32
}

// block is a 1×1 convolution across the channels, then a 3×3 one on each.
type block struct{ point, depth conv }

type network struct {
	stem     conv
	backbone [11]block // The stem's own second half first
	neck     [3]block  // For strides 32, 16 and 8
	heads    [4][3]block
}

const (
	cls = iota
	box
	obj
	marks // The eyes, then the nose
)

var load = sync.OnceValue(func() *network {
	values := make([]float32, len(weights)/4)
	for i := range values {
		values[i] = math.Float32frombits(binary.LittleEndian.Uint32(weights[i*4:]))
	}
	take := func(n int) []float32 {
		got := values[:n]
		values = values[n:]
		return got
	}
	read := func(in, out, size int) conv {
		return conv{in, out, take(in * out * size), take(out)}
	}
	pair := func(in, out int) block {
		return block{read(in, out, 1), read(1, out, 9)}
	}
	n := &network{stem: read(3, 16, 9)}
	channels := [...]int{16, 16, 16, 32, 32, 64, 64, 64, 64, 64, 64, 64}
	for i := range n.backbone {
		n.backbone[i] = pair(channels[i], channels[i+1])
	}
	for i := range n.neck {
		n.neck[i] = pair(64, 64)
	}
	for kind, out := range [...]int{cls: 1, box: 4, obj: 1, marks: 6} {
		for level := range 3 {
			n.heads[kind][level] = pair(64, out)
		}
	}
	return n
})

// Detect finds the faces in a photo, the largest first.
func Detect(photo image.Image) []Face {
	bounds := photo.Bounds()
	longest := max(bounds.Dx(), bounds.Dy())
	if longest == 0 {
		return nil
	}
	scale := float64(inputSize) / float64(longest)
	w := max(1, int(math.Round(float64(bounds.Dx())*scale)))
	h := max(1, int(math.Round(float64(bounds.Dy())*scale)))
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.BiLinear.Scale(small, small.Bounds(), photo, bounds, draw.Src, nil)

	up := func(n int) int { return (n + inputStep - 1) / inputStep * inputStep }
	in := newPlane(3, up(h), up(w))
	for y := range h {
		for x := range w {
			at := small.PixOffset(x, y)
			for c := range 3 { // It was trained on BGR
				in.v[c*in.h*in.w+y*in.w+x] = float32(small.Pix[at+2-c])
			}
		}
	}
	found := load().run(in)
	for i := range found {
		f := &found[i]
		// In the photo only, not the padding or beyond
		x1, y1 := clamp(f.X/float64(w)), clamp(f.Y/float64(h))
		x2, y2 := clamp((f.X+f.W)/float64(w)), clamp((f.Y+f.H)/float64(h))
		f.X, f.Y, f.W, f.H = x1, y1, x2-x1, y2-y1
	}
	sort.SliceStable(found, func(i, j int) bool {
		return found[i].W*found[i].H > found[j].W*found[j].H
	})
	return found
}

func clamp(v float64) float64 { return min(1, max(0, v)) }

func (n *network) run(in plane) []Face {
	x := relu(n.stem.stride2(in))
	var levels [3]plane // Strides 8, 16 and 32
	for i, b := range n.backbone {
		x = relu(b.run(x))
		switch i {
		case 0, 4:
			x = halve(x)
		case 6, 8:
			levels[(i-6)/2] = x
			x = halve(x)
		case 10:
			levels[2] = x
		}
	}
	for i, b := range n.neck {
		level := 2 - i
		if i > 0 {
			addDoubled(levels[level], levels[level+1])
		}
		levels[level] = relu(b.run(levels[level]))
	}

	var found []Face
	for level, x := range levels {
		stride := float64(int(8) << level)
		sure, where, there := n.heads[cls][level].run(x), n.heads[box][level].run(x), n.heads[obj][level].run(x)
		points := n.heads[marks][level].run(x)
		size := x.h * x.w
		for i := range size {
			score := math.Sqrt(sigmoid(sure.v[i]) * sigmoid(there.v[i]))
			if score < minScore {
				continue
			}
			at := func(k int) float64 { return float64(where.v[k*size+i]) }
			w, h := math.Exp(at(2))*stride, math.Exp(at(3))*stride
			mark := func(k int) float64 { return float64(points.v[2*k*size+i]) * stride }
			found = append(found, Face{
				X:     (float64(i%x.w)+at(0))*stride - w/2,
				Y:     (float64(i/x.w)+at(1))*stride - h/2,
				W:     w,
				H:     h,
				Score: score,
				Turn:  (mark(2) - (mark(0)+mark(1))/2) / w,
			})
		}
	}
	return distinct(found)
}

func sigmoid(v float32) float64 { return 1 / (1 + math.Exp(-float64(v))) }

// distinct keeps the surest box of each face.
func distinct(found []Face) []Face {
	sort.SliceStable(found, func(i, j int) bool { return found[i].Score > found[j].Score })
	var kept []Face
next:
	for _, f := range found {
		for _, k := range kept {
			w := min(f.X+f.W, k.X+k.W) - max(f.X, k.X)
			h := min(f.Y+f.H, k.Y+k.H) - max(f.Y, k.Y)
			if w > 0 && h > 0 && w*h > maxOverlap*(f.W*f.H+k.W*k.H-w*h) {
				continue next
			}
		}
		kept = append(kept, f)
	}
	return kept
}

// each runs do for the channels 0 to n-1, on all the processor's cores. None of
// them may depend on another.
func each(n int, do func(channel int)) {
	var wg sync.WaitGroup
	var next atomic.Int64
	for range min(n, runtime.GOMAXPROCS(0)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				do(i)
			}
		}()
	}
	wg.Wait()
}

// stride2 is a 3×3 convolution at every other pixel.
func (k conv) stride2(x plane) plane {
	y := newPlane(k.out, x.h/2, x.w/2)
	each(k.out, func(o int) {
		to := y.channel(o)
		for i := range to {
			to[i] = k.bias[o]
		}
		for c := range k.in {
			from, w := x.channel(c), k.weight[(o*k.in+c)*9:][:9]
			for r := range y.h {
				for s := range y.w {
					var sum float32
					for j := range 9 {
						yy, xx := r*2+j/3-1, s*2+j%3-1
						if yy >= 0 && yy < x.h && xx >= 0 && xx < x.w {
							sum += w[j] * from[yy*x.w+xx]
						}
					}
					to[r*y.w+s] += sum
				}
			}
		}
	})
	return y
}

func (b block) run(x plane) plane {
	mixed := newPlane(b.point.out, x.h, x.w)
	each(b.point.out, func(o int) {
		to := mixed.channel(o)
		for i := range to {
			to[i] = b.point.bias[o]
		}
		for c := range b.point.in {
			w := b.point.weight[o*b.point.in+c]
			for i, v := range x.channel(c) {
				to[i] += w * v
			}
		}
	})
	y := newPlane(b.depth.out, x.h, x.w)
	each(b.depth.out, func(o int) {
		from, to, w := mixed.channel(o), y.channel(o), b.depth.weight[o*9:][:9]
		for i := range to {
			to[i] = b.depth.bias[o]
		}
		for j := range 9 {
			dy, dx := j/3-1, j%3-1
			for r := max(0, -dy); r < min(x.h, x.h-dy); r++ {
				first, last := max(0, -dx), min(x.w, x.w-dx)
				at := (r+dy)*x.w + dx
				for s := first; s < last; s++ {
					to[r*x.w+s] += w[j] * from[at+s]
				}
			}
		}
	})
	return y
}

func relu(x plane) plane {
	for i, v := range x.v {
		x.v[i] = max(0, v)
	}
	return x
}

// halve takes the largest of each 2×2 pixels.
func halve(x plane) plane {
	y := newPlane(x.c, x.h/2, x.w/2)
	for c := range x.c {
		from, to := x.channel(c), y.channel(c)
		for r := range y.h {
			for s := range y.w {
				at := r*2*x.w + s*2
				to[r*y.w+s] = max(from[at], from[at+1], from[at+x.w], from[at+x.w+1])
			}
		}
	}
	return y
}

// addDoubled adds small to x, each of its pixels to 2×2 of them.
func addDoubled(x, small plane) {
	for c := range x.c {
		to, from := x.channel(c), small.channel(c)
		for r := range x.h {
			for s := range x.w {
				to[r*x.w+s] += from[r/2*small.w+s/2]
			}
		}
	}
}
