package jsonui

import (
	"math"
	"strconv"
)

// gridState is how many cells a grid has now, and what it was filled with.
type gridState struct {
	columns, rows int
	count         int
	template      string
}

const maxCells = 4096

// fillGrid makes as many items as the grid has cells.
func (c *Control) fillGrid(depth int) {
	g := c.grid
	if g == nil {
		return
	}
	var size []float64
	if name, ok := c.props["grid_dimension_binding"].(string); ok {
		v, ok := c.bag[name]
		if !ok {
			v, _ = c.screen.model.Global(name)
		}
		size = numbers(v)
	}
	if size == nil {
		size = c.Numbers("grid_dimensions")
	}
	most := c.Number("maximum_grid_items", 0)
	columns, rows := 0, 0
	if len(size) == 2 {
		columns, rows = int(size[0]), int(size[1])
	}
	template := c.Text("grid_item_template")
	count := columns * rows
	if kind := c.Text("grid_rescaling_type"); kind == "horizontal" || kind == "vertical" {
		// As many to a row as fit, and as many rows as that takes.
		count = int(most)
		if first := c.firstItem(); first != nil && count > 0 {
			if kind == "horizontal" {
				columns = max(1, int(math.Floor(c.extent(0)/math.Max(1, first.looseExtent(0))+1e-6)))
				rows = (count + columns - 1) / columns
			} else {
				rows = max(1, int(math.Floor(c.extent(1)/math.Max(1, first.looseExtent(1))+1e-6)))
				columns = (count + rows - 1) / rows
			}
		} else {
			columns, rows = count, 1
		}
	} else if most > 0 {
		count = min(count, int(most))
	}
	count = max(0, min(count, maxCells))
	if g.columns != columns || g.rows != rows {
		g.columns, g.rows = columns, rows
		c.screen.changed = true
		c.screen.forget()
	}
	if template == "" || g.template == template && g.count == count {
		return
	}
	g.template, g.count = template, count
	wanted := make([]Product, count)
	for i := range wanted {
		wanted[i] = Product{Key: strconv.Itoa(i), Since: c.since}
	}
	c.replace(wanted, depth, func(Product) string { return template })
}

func (c *Control) firstItem() *Control {
	for _, child := range c.Children {
		if child.dynamic {
			return child
		}
	}
	return nil
}

// cell is the column and row of an item.
func (c *Control) cell(child *Control, i int) (int, int) {
	if at := child.Numbers("grid_position"); len(at) == 2 {
		return int(at[1]), int(at[0])
	}
	g := c.grid
	if c.Text("grid_fill_direction") == "vertical" && g.rows > 0 {
		return i / g.rows, i % g.rows
	}
	return i % max(1, g.columns), i / max(1, g.columns)
}

func (c *Control) gridExtent(axis int) float64 {
	largest := 0.
	for _, child := range c.Children {
		if child.seen() {
			largest = math.Max(largest, child.looseExtent(axis))
		}
	}
	return largest * float64([2]int{c.grid.columns, c.grid.rows}[axis])
}

func (c *Control) placeGrid(depth int) {
	i := 0
	for _, child := range c.Children {
		column, row := c.cell(child, i)
		if child.dynamic {
			i++
		}
		if !child.seen() {
			continue
		}
		w, h := child.extent(0), child.extent(1)
		x := float64(column)*w + child.shift(0, c.box.W, [2]float64{w, h})
		y := float64(row)*h + child.shift(1, c.box.H, [2]float64{w, h})
		child.place(box{c.box.X + x, c.box.Y + y, w, h}, depth+1)
	}
}
