package widget

import (
	"math"
	"slices"
)

// cell is where a card is on a dashboard's grid.
type cell struct{ Col, Row, Cols, Rows int }

// grid is a dashboard's cards in as many columns as suit the panel. With a
// short card on it, its rows are half as high.
type grid struct {
	Cols, Rows int
	Cells      []cell // As the cards
}

// cardSpan is the space a card asks for, in cells of rows half as high.
func cardSpan(card string) (cols, rows int) {
	switch card {
	case CardShort:
		return 1, 1
	case CardWide:
		return 2, 2
	case CardTall:
		return 1, 4
	case CardLarge:
		return 2, 4
	}
	return 1, 2
}

const (
	maxColumns = 5
	// The shape a cell should have: a little wider than high, as text is
	cellShape = 1.2
	// What an empty cell weighs against cells of an odd shape
	holeCost = 0.5
	// And a card that is narrower than asked
	narrowCost = 0.6
)

// arrange puts the cards in rows, in their order where that leaves no hole,
// and has them fill what is left. shape is the width of the room by its height.
func arrange(cards []string, shape float64) grid {
	best, least := grid{Cols: 1, Rows: 1}, math.Inf(1)
	halves := 1.0
	if slices.Contains(cards, CardShort) {
		halves = 2
	}
	for cols := 1; cols <= maxColumns; cols++ {
		one, holes, narrow := packed(cards, cols, int(halves))
		if one.Rows == 0 {
			break
		}
		cost := math.Abs(math.Log(shape * float64(one.Rows) / halves / float64(cols) / cellShape))
		cost += holeCost*float64(holes)/halves + narrowCost*float64(narrow)
		if cost < least-1e-9 {
			best, least = one, cost
		}
	}
	return best
}

// packed has halves rows for one of the cards that aren't short.
func packed(cards []string, cols, halves int) (g grid, holes, narrow int) {
	g.Cols = cols
	var taken [][]bool
	free := func(c cell) bool {
		if c.Col < 0 || c.Row < 0 || c.Col+c.Cols > cols {
			return false
		}
		for r := c.Row; r < c.Row+c.Rows && r < len(taken); r++ {
			for x := c.Col; x < c.Col+c.Cols; x++ {
				if taken[r][x] {
					return false
				}
			}
		}
		return true
	}
	take := func(c cell) {
		for len(taken) < c.Row+c.Rows {
			taken = append(taken, make([]bool, cols))
		}
		for r := c.Row; r < c.Row+c.Rows; r++ {
			for x := c.Col; x < c.Col+c.Cols; x++ {
				taken[r][x] = true
			}
		}
	}
	for i, card := range cards {
		wide, high := cardSpan(card)
		high = high * halves / 2
		step := halves
		if card == CardShort {
			step = 1
		}
		if wide > cols {
			wide = cols
			narrow++
		}
		at := cell{Cols: wide, Rows: high}
		if card == CardShort && i > 0 && cards[i-1] == CardShort && g.Cells[i-1].Row%2 == 0 {
			// Two of them share the space of a small one
			if below := g.Cells[i-1]; free(cell{below.Col, below.Row + 1, wide, high}) {
				at.Col, at.Row = below.Col, below.Row+1
			}
		}
		for !free(at) {
			if at.Col++; at.Col+wide > cols {
				at.Col, at.Row = 0, at.Row+step
			}
		}
		take(at)
		g.Cells = append(g.Cells, at)
	}
	g.Rows = len(taken)
	for _, row := range taken {
		for _, t := range row {
			if !t {
				holes++
			}
		}
	}
	// Whoever is next to a hole grows into it, the last cards first
	for grown := true; grown; {
		grown = false
		for i := len(g.Cells) - 1; i >= 0; i-- {
			c := &g.Cells[i]
			for _, more := range []struct{ next, whole cell }{
				{cell{c.Col + c.Cols, c.Row, 1, c.Rows}, cell{c.Col, c.Row, c.Cols + 1, c.Rows}},
				{cell{c.Col - 1, c.Row, 1, c.Rows}, cell{c.Col - 1, c.Row, c.Cols + 1, c.Rows}},
				{cell{c.Col, c.Row + c.Rows, c.Cols, 1}, cell{c.Col, c.Row, c.Cols, c.Rows + 1}},
				{cell{c.Col, c.Row - 1, c.Cols, 1}, cell{c.Col, c.Row - 1, c.Cols, c.Rows + 1}},
			} {
				if more.next.Row+more.next.Rows <= g.Rows && free(more.next) {
					take(more.next)
					*c, grown = more.whole, true
					break
				}
			}
		}
	}
	return g, holes, narrow
}

// grid is that of the scene's cards, without those left out. The second
// result is the item each cell is of.
func (s *Scene) grid(shown func(i int) bool) (grid, []int) {
	var cards []string
	var items []int
	heading := false
	for i, item := range s.Items {
		switch {
		case !shown(i):
		case item.Zone == ZoneCards:
			cards, items = append(cards, item.Card), append(items, i)
		default:
			heading = true
		}
	}
	w, h := float64(s.Width), float64(s.Height)
	if heading {
		h *= 0.86
	}
	return arrange(cards, w/h), items
}

// CardShape is about how wide and high a card is, in px.
func (s *Scene) CardShape(item int) (int, int) {
	g, items := s.grid(func(int) bool { return true })
	for n, i := range items {
		if i == item {
			c := g.Cells[n]
			return s.Width * c.Cols / g.Cols, s.Height * c.Rows / g.Rows
		}
	}
	return s.Width, s.Height
}
