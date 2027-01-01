package widget

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// drawGrid shows a grid with a letter per card and a dot for each hole.
func drawGrid(g grid) string {
	rows := make([][]byte, g.Rows)
	for r := range rows {
		rows[r] = []byte(strings.Repeat(".", g.Cols))
	}
	for i, c := range g.Cells {
		for r := c.Row; r < c.Row+c.Rows; r++ {
			for x := c.Col; x < c.Col+c.Cols; x++ {
				rows[r][x] += byte('a' + i - '.')
			}
		}
	}
	lines := make([]string, len(rows))
	for r := range rows {
		lines[r] = string(rows[r])
	}
	return strings.Join(lines, " ")
}

func TestArrange(t *testing.T) {
	const landscape, portrait = 800.0 / 480, 480.0 / 800
	for _, c := range []struct {
		shape float64
		cards []string
		want  string
	}{
		{landscape, nil, "."},
		{landscape, []string{""}, "a"},
		{landscape, []string{"", ""}, "ab"},
		{portrait, []string{"", ""}, "a b"},
		{landscape, []string{"", "", "", ""}, "ab cd"},
		{portrait, []string{"", "", ""}, "a b c"},
		{landscape, []string{"", "", "", "", "", ""}, "abc def"},
		{landscape, []string{CardLarge, "", "", "", ""}, "aabc aade"},
		{portrait, []string{CardLarge, "", "", "", ""}, "aa aa bc de"},
		{landscape, []string{CardWide, "", "", ""}, "aab cdd"}, // The last fills the row
		{landscape, []string{CardTall, "", "", ""}, "abc add"},
		// Two short ones have the space of a small one
		{landscape, []string{CardShort, CardShort}, "a b"},
		{landscape, []string{"", CardShort, CardShort}, "ab ac"},
		{landscape, []string{"", CardShort, CardShort, ""}, "abd acd"},
		{portrait, []string{CardLarge, "", "", CardShort, CardShort, ""}, "aa aa aa aa bc bc df ef"},
		{landscape, []string{CardShort, "", CardShort}, "ab cb"}, // Also from after another
		{landscape, []string{"", CardShort}, "ab ab"},            // One alone fills it
	} {
		assert.Equal(t, c.want, drawGrid(arrange(c.cards, c.shape)), "%v on %v", c.cards, c.shape)
	}
}

// Whatever the cards, none overlap and all are on the grid.
func TestArrangeAnyCards(t *testing.T) {
	sizes := []string{"", CardWide, CardTall, CardLarge, CardShort}
	for n := range 5 * 5 * 5 * 5 * 5 {
		var cards []string
		for left := n; left > 0; left /= 5 {
			cards = append(cards, sizes[left%5])
		}
		for _, shape := range []float64{0.6, 1, 1.7} {
			g := arrange(cards, shape)
			covered := 0
			for _, c := range g.Cells {
				covered += c.Cols * c.Rows
			}
			shown := drawGrid(g)
			assert.Equal(t, covered, len(strings.ReplaceAll(strings.ReplaceAll(shown, " ", ""), ".", "")), shown)
			assert.Len(t, g.Cells, len(cards))
		}
	}
}

func TestCardShape(t *testing.T) {
	photo := Item{Zone: ZoneCards, Widget: Find(Photo), Card: CardLarge}
	card := Item{Zone: ZoneCards, Widget: Find(Date)}
	s := Scene{Page: Page{Layout: LayoutDashboard, Items: []Item{card, card, photo, card, card}}, Width: 800, Height: 480}
	w, h := s.CardShape(2)
	assert.Equal(t, []int{400, 480}, []int{w, h})
}
