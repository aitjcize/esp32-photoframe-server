package faces

import (
	"encoding/json"
	"image"
	_ "image/jpeg"
	"os"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The photos are NASA's, in the public domain.
func photo(t *testing.T, name string) image.Image {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	require.NoError(t, err)
	defer f.Close()
	img, _, err := image.Decode(f)
	require.NoError(t, err)
	return img
}

func TestDetectFindsTheFaces(t *testing.T) {
	one := Detect(photo(t, "portrait.jpg"))
	require.NotEmpty(t, one)
	face := one[0]
	// Under the hair, to the left of the middle
	assert.InDelta(t, 0.48, face.X+face.W/2, 0.05)
	assert.InDelta(t, 0.24, face.Y+face.H/2, 0.06)
	assert.InDelta(t, 0.17, face.W, 0.05)
	assert.InDelta(t, 0, face.Turn, minTurn, "to the camera")

	crew := Detect(photo(t, "crew.jpg"))
	assert.Len(t, crew, 5)
	for i, f := range crew {
		assert.True(t, f.X >= 0 && f.Y >= 0 && f.X+f.W <= 1 && f.Y+f.H <= 1, "in the photo")
		if i > 0 {
			assert.LessOrEqual(t, f.W*f.H, crew[i-1].W*crew[i-1].H, "the largest first")
		}
	}
}

func TestDetectIsTheSameOnEveryNumberOfCores(t *testing.T) {
	crew := photo(t, "crew.jpg")
	all := Detect(crew)
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	assert.Equal(t, Detect(crew), all)
}

// Someone at the left who looks away, for a frame that hangs upright.
func TestCropKeepsAFaceFromTheSide(t *testing.T) {
	side := photo(t, "side.jpg")
	found := Detect(side)
	require.NotEmpty(t, found)
	assert.InDelta(t, 0.32, found[0].X+found[0].W/2, 0.04)
	assert.InDelta(t, 0.18, found[0].Y+found[0].H/2, 0.04)
	assert.InDelta(t, -0.19, found[0].Turn, 0.04, "to the left")
	x, y := Crop(side, 480, 800)
	assert.InDelta(t, 0.463, x, 0.01)
	assert.Equal(t, 0.5, y)
}

func TestDetectFindsNoneInAnEmptyPicture(t *testing.T) {
	assert.Empty(t, Detect(image.NewRGBA(image.Rect(0, 0, 300, 200))))
	assert.Empty(t, Detect(image.NewRGBA(image.Rect(0, 0, 1, 1000))))
	assert.Empty(t, Detect(image.NewRGBA(image.Rectangle{})))
}

func TestPosition(t *testing.T) {
	data, err := os.ReadFile("testdata/cover-position.json")
	require.NoError(t, err)
	var shared struct {
		Cases []struct {
			Name     string
			Photo    [2]int
			Box      [2]int
			Area     [4]float64
			Position [2]float64
		}
	}
	require.NoError(t, json.Unmarshal(data, &shared))
	require.NotEmpty(t, shared.Cases)
	for _, c := range shared.Cases {
		t.Run(c.Name, func(t *testing.T) {
			x, y := Position(Area{c.Area[0], c.Area[1], c.Area[2], c.Area[3]}, c.Photo[0], c.Photo[1], c.Box[0], c.Box[1])
			assert.InDelta(t, c.Position[0], x, 1e-5)
			assert.InDelta(t, c.Position[1], y, 1e-5)
		})
	}
}

func TestSubject(t *testing.T) {
	data, err := os.ReadFile("testdata/cover-position.json")
	require.NoError(t, err)
	var shared struct {
		Subjects []struct {
			Name  string
			Photo [2]int
			Box   [2]int
			Faces [][]float64
			Area  []float64
		}
	}
	require.NoError(t, json.Unmarshal(data, &shared))
	require.NotEmpty(t, shared.Subjects)
	for _, c := range shared.Subjects {
		t.Run(c.Name, func(t *testing.T) {
			var found []Face
			for _, f := range c.Faces {
				face := Face{X: f[0], Y: f[1], W: f[2], H: f[3]}
				if len(f) > 4 {
					face.Turn = f[4]
				}
				found = append(found, face)
			}
			got, ok := Subject(found, c.Photo[0], c.Photo[1], c.Box[0], c.Box[1])
			assert.Equal(t, c.Area != nil, ok)
			if c.Area != nil {
				assert.InDeltaSlice(t, c.Area, []float64{got.X, got.Y, got.W, got.H}, 1e-9)
			}
		})
	}
}

func TestCrop(t *testing.T) {
	portrait := photo(t, "portrait.jpg")
	x, y := Crop(portrait, 800, 480)
	assert.Equal(t, 0.5, x)
	assert.Less(t, y, 0.4, "up to the face")
	// Its own shape, and one whose center has the face
	for _, box := range [][2]int{{400, 430}, {480, 800}} {
		x, y = Crop(portrait, box[0], box[1])
		assert.Equal(t, [2]float64{0.5, 0.5}, [2]float64{x, y}, box)
	}
	// A crop with the face whole that would cut the hair moves too
	face := Detect(portrait)[0]
	h := 430 * 2 * (0.5 - (face.Y - 0.1*face.H))
	x, y = Crop(portrait, 400, int(h))
	assert.Less(t, y, 0.5, "the head is more than the face")
	x, y = Crop(image.NewRGBA(image.Rect(0, 0, 40, 50)), 800, 480)
	assert.Equal(t, [2]float64{0.5, 0.5}, [2]float64{x, y}, "no face")
}

func TestCropForNothingIsCentered(t *testing.T) {
	found := []Face{{X: 0.1, Y: 0, W: 0.3, H: 0.4}}
	for _, size := range [][4]int{{0, 0, 800, 480}, {400, 500, 0, 0}, {400, 500, 800, 0}} {
		x, y := CropFor(found, size[0], size[1], size[2], size[3])
		if x != 0.5 || y != 0.5 {
			t.Errorf("%v: %v, %v", size, x, y)
		}
	}
}
