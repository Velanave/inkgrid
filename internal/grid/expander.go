package grid

import (
	"fmt"
	"sort"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/inkgrid/inkgrid/internal/expr"
	"github.com/inkgrid/inkgrid/pkg/schema"
)

const MaxExpandedCells = 500000

// DataContext holds normalized dataset rows and parameters for rendering.
type DataContext struct {
	Params   map[string]expr.Value
	Datasets map[string][]map[string]expr.Value
}

func NewDataContext(params map[string]any, datasets map[string][]map[string]any) *DataContext {
	dc := &DataContext{
		Params:   make(map[string]expr.Value, len(params)),
		Datasets: make(map[string][]map[string]expr.Value, len(datasets)),
	}
	for k, v := range params {
		dc.Params[k] = expr.FromAny(v)
	}
	for dsName, rows := range datasets {
		out := make([]map[string]expr.Value, len(rows))
		for i, r := range rows {
			m := make(map[string]expr.Value, len(r))
			for fk, fv := range r {
				m[fk] = expr.FromAny(fv)
			}
			out[i] = m
		}
		dc.Datasets[dsName] = out
	}
	return dc
}

type ExpandedRow struct {
	TemplateRow int
	Band        schema.BandType
	HeightMm    float64
	AutoHeight  bool
	GroupKey    string
}

type ExpandedCell struct {
	Row               int
	Col               int
	RowSpan           int
	ColSpan           int
	OriginCoord       string // e.g. "F3" for PAGE_SUM(F3) tracking
	Kind              schema.CellKind
	Value             expr.Value
	DisplayText       string
	DeferredExpr      string
	DeferredIsFormula bool
	Style             schema.ResolvedStyle
	Diagonal          *schema.DiagonalDef
	Image             *schema.ImageSpec
	Barcode           *schema.BarcodeSpec
	QRCode            *schema.QRCodeSpec
	Chart             *schema.ChartSpec
	ChartPoints       []ChartPoint
	// Internal ancestor lineage for scoped formula evaluation
	vAncestors map[int]int // templateCellIdx -> vInstanceID
	hAncestors map[int]int // templateCellIdx -> hInstanceID
	rowNum     int
	groupRow   int
	cellDef    *schema.GridCellDef
}

type ChartPoint struct {
	Label string
	Value float64
}

type ExpandedSheet struct {
	RowCount    int
	ColCount    int
	ColWidthsMm []float64
	Rows        []ExpandedRow
	Cells       []ExpandedCell
	Pagination  schema.PaginationDef
	Template    *schema.Template
	// BlankRowCells template for fixed-row blank padding
	BlankRowCells []ExpandedCell
}

type cellMeta struct {
	idx        int
	def        *schema.GridCellDef
	coord      string
	leftParent int // -1 if none
	topParent  int // -1 if none
}

type vNode struct {
	id         int
	cellIdx    int
	dataset    string
	rowIndices []int // indices into DataContext.Datasets[dataset]
	value      expr.Value
	children   []*vNode // child expanding cells in same template row
	extraRows  []*vSubRow
	parent     *vNode
	startRow   int
	rowSpan    int
}

type vSubRow struct {
	tplRow     int
	ownerNode  *vNode
	band       schema.BandType
	finalRow   int
}

type hNode struct {
	id         int
	cellIdx    int
	dataset    string
	rowIndices []int
	value      expr.Value
	children   []*hNode
	parent     *hNode
	startCol   int
	colSpan    int
}

// Expand executes the 7-stage Chinese-style parent-child cell expansion pipeline (D02).
func Expand(tpl *schema.Template, dc *DataContext) (*ExpandedSheet, error) {
	if tpl == nil || tpl.Grid == nil {
		return nil, fmt.Errorf("inkgrid.grid.invalid_template: 模板缺少 grid 定义")
	}
	if dc == nil {
		dc = &DataContext{Params: map[string]expr.Value{}, Datasets: map[string][]map[string]expr.Value{}}
	}
	// Fill fallback sampleData for any dataset missing in dc
	for _, ds := range tpl.Datasets {
		if _, ok := dc.Datasets[ds.Name]; !ok && len(ds.SampleData) > 0 {
			rows := make([]map[string]expr.Value, len(ds.SampleData))
			for i, r := range ds.SampleData {
				m := make(map[string]expr.Value, len(r))
				for k, v := range r {
					m[k] = expr.FromAny(v)
				}
				rows[i] = m
			}
			dc.Datasets[ds.Name] = rows
		}
	}

	g := tpl.Grid
	metas := make([]cellMeta, len(g.Cells))
	byCoord := make(map[string]int, len(g.Cells))
	byPos := make(map[[2]int]int, len(g.Cells))
	for i := range g.Cells {
		c := &g.Cells[i]
		coord := schema.CoordToA1(c.Row, c.Col)
		metas[i] = cellMeta{
			idx:        i,
			def:        c,
			coord:      coord,
			leftParent: -1,
			topParent:  -1,
		}
		byCoord[coord] = i
		byPos[[2]int{c.Row, c.Col}] = i
	}

	// Stage 1: Resolve LeftParent & TopParent and check DAG acyclicity
	for i := range metas {
		c := metas[i].def
		if c.LeftParent != "none" {
			if c.LeftParent == "auto" {
				// Nearest left cell on same row with ExpandDown
				for cc := c.Col - 1; cc >= 0; cc-- {
					if pidx, ok := byPos[[2]int{c.Row, cc}]; ok && metas[pidx].def.Expand == schema.ExpandDown {
						metas[i].leftParent = pidx
						break
					}
				}
			} else {
				if pidx, ok := byCoord[strings.ToUpper(c.LeftParent)]; ok {
					metas[i].leftParent = pidx
				} else {
					return nil, fmt.Errorf("inkgrid.grid.invalid_cell_ref: 单元格 %s 的左父格 %s 不存在", metas[i].coord, c.LeftParent)
				}
			}
		}
		if c.TopParent != "none" {
			if c.TopParent == "auto" {
				// Nearest top cell on same column with ExpandRight
				for rr := c.Row - 1; rr >= 0; rr-- {
					if pidx, ok := byPos[[2]int{rr, c.Col}]; ok && metas[pidx].def.Expand == schema.ExpandRight {
						metas[i].topParent = pidx
						break
					}
				}
			} else {
				if pidx, ok := byCoord[strings.ToUpper(c.TopParent)]; ok {
					metas[i].topParent = pidx
				} else {
					return nil, fmt.Errorf("inkgrid.grid.invalid_cell_ref: 单元格 %s 的上父格 %s 不存在", metas[i].coord, c.TopParent)
				}
			}
		}
	}
	if cycle := detectCycle(metas); len(cycle) > 0 {
		return nil, fmt.Errorf("inkgrid.grid.cyclic_parent: 检测到循环父格依赖: %s", strings.Join(cycle, " -> "))
	}

	// Stage 2: Build Vertical Expansion per template row (supporting multi-level groups, subtotals, side-by-side datasets)
	nextVID := 1
	// Identify template rows that are "dependent subtotal/group-footer rows" whose primary cell has a leftParent on an earlier template row
	depRowOwner := make(map[int]int) // tplRow -> ownerCellIdx (on another row)
	for i := range metas {
		lp := metas[i].leftParent
		if lp >= 0 && metas[lp].def.Row != metas[i].def.Row && metas[lp].def.Expand == schema.ExpandDown {
			depRowOwner[metas[i].def.Row] = lp
		}
	}

	// Build child adjacency for same-row vertical expansion
	vSameRowChildren := make(map[int][]int)
	vRowRoots := make(map[int][]int) // tplRow -> root expanding cell indices
	for i := range metas {
		if metas[i].def.Expand == schema.ExpandDown {
			lp := metas[i].leftParent
			if lp >= 0 && metas[lp].def.Row == metas[i].def.Row {
				vSameRowChildren[lp] = append(vSameRowChildren[lp], i)
			} else {
				vRowRoots[metas[i].def.Row] = append(vRowRoots[metas[i].def.Row], i)
			}
		}
	}
	// Dependent rows attached to a parent cell
	vDepRowsByOwner := make(map[int][]int)
	for depR, ownerIdx := range depRowOwner {
		vDepRowsByOwner[ownerIdx] = append(vDepRowsByOwner[ownerIdx], depR)
	}
	for k := range vDepRowsByOwner {
		sort.Ints(vDepRowsByOwner[k])
	}

	var expandVTree func(cellIdx int, parent *vNode) []*vNode
	expandVTree = func(cellIdx int, parent *vNode) []*vNode {
		c := metas[cellIdx].def
		if c.Binding == nil {
			// Expanding cell without binding produces 1 static node
			n := &vNode{id: nextVID, cellIdx: cellIdx, value: expr.StrVal(c.Value), parent: parent}
			nextVID++
			return []*vNode{n}
		}
		dsName := c.Binding.Dataset
		allRows := dc.Datasets[dsName]
		var candidateIdx []int
		if parent != nil && parent.dataset == dsName {
			candidateIdx = parent.rowIndices
		} else {
			candidateIdx = make([]int, len(allRows))
			for i := range allRows {
				candidateIdx[i] = i
			}
		}
		candidateIdx = filterRows(allRows, candidateIdx, c.Binding.Filter, dc, parent)
		candidateIdx = sortRows(allRows, candidateIdx, c.Binding.Sort)

		var nodes []*vNode
		mode := c.Binding.Mode
		if mode == "" {
			mode = "list"
		}
		if mode == "group" {
			type grp struct {
				key     string
				val     expr.Value
				indices []int
			}
			var order []string
			groups := map[string]*grp{}
			for _, ri := range candidateIdx {
				val := allRows[ri][c.Binding.Field]
				key := val.AsString()
				gItem, exists := groups[key]
				if !exists {
					gItem = &grp{key: key, val: val}
					groups[key] = gItem
					order = append(order, key)
				}
				gItem.indices = append(gItem.indices, ri)
			}
			for _, k := range order {
				gItem := groups[k]
				n := &vNode{
					id:         nextVID,
					cellIdx:    cellIdx,
					dataset:    dsName,
					rowIndices: gItem.indices,
					value:      gItem.val,
					parent:     parent,
				}
				nextVID++
				nodes = append(nodes, n)
			}
		} else {
			for _, ri := range candidateIdx {
				val := allRows[ri][c.Binding.Field]
				n := &vNode{
					id:         nextVID,
					cellIdx:    cellIdx,
					dataset:    dsName,
					rowIndices: []int{ri},
					value:      val,
					parent:     parent,
				}
				nextVID++
				nodes = append(nodes, n)
			}
		}
		// Recurse into same-row children
		for _, n := range nodes {
			for _, childIdx := range vSameRowChildren[cellIdx] {
				n.children = append(n.children, expandVTree(childIdx, n)...)
			}
		}
		return nodes
	}

	// Calculate row span of each vNode (including dependent subtotal rows!)
	var calcVSpan func(n *vNode) int
	calcVSpan = func(n *vNode) int {
		// Group children by child cellIdx (usually 1 child expanding col, or multiple parallel)
		byChildCell := map[int][]*vNode{}
		for _, ch := range n.children {
			byChildCell[ch.cellIdx] = append(byChildCell[ch.cellIdx], ch)
		}
		maxChildRows := 1
		if len(byChildCell) > 0 {
			maxChildRows = 0
			for _, list := range byChildCell {
				sum := 0
				for _, ch := range list {
					sum += calcVSpan(ch)
				}
				if sum > maxChildRows {
					maxChildRows = sum
				}
			}
			if maxChildRows == 0 {
				maxChildRows = 1
			}
		}
		extra := len(vDepRowsByOwner[n.cellIdx])
		n.rowSpan = maxChildRows + extra
		return n.rowSpan
	}

	// Assign final rows for every template row
	type rowMapping struct {
		tplRow     int
		finalRow   int
		vInstances map[int]*vNode // cellIdx -> active vNode on this finalRow
		isDepRow   bool
		depOwner   *vNode
	}

	var finalRows []ExpandedRow
	var rowMaps []rowMapping
	tplRowFinalStart := make([]int, len(g.Rows))
	tplRowFinalEnd := make([]int, len(g.Rows)) // exclusive

	var assignVPositions func(n *vNode, startRow int, tplRow int, rowsSlice []rowMapping)
	assignVPositions = func(n *vNode, startRow int, tplRow int, rowsSlice []rowMapping) {
		n.startRow = startRow
		// Mark n active across its detail span (excluding extra dep rows unless attached)
		extraCount := len(vDepRowsByOwner[n.cellIdx])
		detailSpan := n.rowSpan - extraCount
		for r := startRow; r < startRow+detailSpan && r < len(rowsSlice); r++ {
			rowsSlice[r].vInstances[n.cellIdx] = n
		}
		// Assign children
		byChildCell := map[int][]*vNode{}
		for _, ch := range n.children {
			byChildCell[ch.cellIdx] = append(byChildCell[ch.cellIdx], ch)
		}
		for _, list := range byChildCell {
			cur := startRow
			for _, ch := range list {
				assignVPositions(ch, cur, tplRow, rowsSlice)
				cur += ch.rowSpan
			}
		}
		// Assign dependent subtotal rows at the end of n's span
		for idx, depR := range vDepRowsByOwner[n.cellIdx] {
			rr := startRow + detailSpan + idx
			if rr < len(rowsSlice) {
				rowsSlice[rr].tplRow = depR
				rowsSlice[rr].isDepRow = true
				rowsSlice[rr].depOwner = n
				rowsSlice[rr].vInstances[n.cellIdx] = n
				// Propagate ancestors of n
				for anc := n.parent; anc != nil; anc = anc.parent {
					rowsSlice[rr].vInstances[anc.cellIdx] = anc
				}
			}
		}
	}

	for tr := 0; tr < len(g.Rows); tr++ {
		if _, isDep := depRowOwner[tr]; isDep {
			// Materialized inline inside its owner's expansion
			tplRowFinalStart[tr] = len(finalRows)
			tplRowFinalEnd[tr] = len(finalRows)
			continue
		}
		tplRowFinalStart[tr] = len(finalRows)
		roots := vRowRoots[tr]
		if len(roots) == 0 {
			// Static row (1 final row)
			rm := rowMapping{
				tplRow:     tr,
				finalRow:   len(finalRows),
				vInstances: map[int]*vNode{},
			}
			rowMaps = append(rowMaps, rm)
			finalRows = append(finalRows, ExpandedRow{
				TemplateRow: tr,
				Band:        g.Rows[tr].Band,
				HeightMm:    g.Rows[tr].HeightMm,
				AutoHeight:  g.Rows[tr].AutoHeight,
			})
		} else {
			// Expand each independent vertical root in this row (supports side-by-side multi-datasets!)
			rootTrees := make([][]*vNode, len(roots))
			maxSpan := 0
			for ri, rootIdx := range roots {
				nodes := expandVTree(rootIdx, nil)
				rootTrees[ri] = nodes
				total := 0
				for _, n := range nodes {
					total += calcVSpan(n)
				}
				if total > maxSpan {
					maxSpan = total
				}
			}
			if maxSpan == 0 {
				// Empty dataset: emit 0 detail rows (blank padding handled by paginator if configured!)
				tplRowFinalEnd[tr] = len(finalRows)
				continue
			}
			baseRow := len(finalRows)
			blockMaps := make([]rowMapping, maxSpan)
			for i := 0; i < maxSpan; i++ {
				blockMaps[i] = rowMapping{
					tplRow:     tr,
					finalRow:   baseRow + i,
					vInstances: map[int]*vNode{},
				}
			}
			for _, nodes := range rootTrees {
				cur := 0
				for _, n := range nodes {
					assignVPositions(n, cur, tr, blockMaps)
					cur += n.rowSpan
				}
			}
			for i := range blockMaps {
				srcR := blockMaps[i].tplRow
				rowMaps = append(rowMaps, blockMaps[i])
				finalRows = append(finalRows, ExpandedRow{
					TemplateRow: srcR,
					Band:        g.Rows[srcR].Band,
					HeightMm:    g.Rows[srcR].HeightMm,
					AutoHeight:  g.Rows[srcR].AutoHeight,
				})
			}
		}
		tplRowFinalEnd[tr] = len(finalRows)
	}

	// Stage 3: Build Horizontal Expansion per template column
	nextHID := 1
	hSameColChildren := make(map[int][]int)
	hColRoots := make(map[int][]int)
	for i := range metas {
		if metas[i].def.Expand == schema.ExpandRight {
			tp := metas[i].topParent
			if tp >= 0 && metas[tp].def.Col == metas[i].def.Col {
				hSameColChildren[tp] = append(hSameColChildren[tp], i)
			} else {
				hColRoots[metas[i].def.Col] = append(hColRoots[metas[i].def.Col], i)
			}
		}
	}

	var expandHTree func(cellIdx int, parent *hNode) []*hNode
	expandHTree = func(cellIdx int, parent *hNode) []*hNode {
		c := metas[cellIdx].def
		if c.Binding == nil {
			n := &hNode{id: nextHID, cellIdx: cellIdx, value: expr.StrVal(c.Value), parent: parent}
			nextHID++
			return []*hNode{n}
		}
		dsName := c.Binding.Dataset
		allRows := dc.Datasets[dsName]
		var candidateIdx []int
		if parent != nil && parent.dataset == dsName {
			candidateIdx = parent.rowIndices
		} else {
			candidateIdx = make([]int, len(allRows))
			for i := range allRows {
				candidateIdx[i] = i
			}
		}
		candidateIdx = sortRows(allRows, candidateIdx, c.Binding.Sort)
		var nodes []*hNode
		mode := c.Binding.Mode
		if mode == "" {
			mode = "group"
		}
		if mode == "group" {
			type grp struct {
				val     expr.Value
				indices []int
			}
			var order []string
			groups := map[string]*grp{}
			for _, ri := range candidateIdx {
				val := allRows[ri][c.Binding.Field]
				key := val.AsString()
				gItem, exists := groups[key]
				if !exists {
					gItem = &grp{val: val}
					groups[key] = gItem
					order = append(order, key)
				}
				gItem.indices = append(gItem.indices, ri)
			}
			for _, k := range order {
				gItem := groups[k]
				n := &hNode{
					id:         nextHID,
					cellIdx:    cellIdx,
					dataset:    dsName,
					rowIndices: gItem.indices,
					value:      gItem.val,
					parent:     parent,
				}
				nextHID++
				nodes = append(nodes, n)
			}
		} else {
			for _, ri := range candidateIdx {
				val := allRows[ri][c.Binding.Field]
				n := &hNode{
					id:         nextHID,
					cellIdx:    cellIdx,
					dataset:    dsName,
					rowIndices: []int{ri},
					value:      val,
					parent:     parent,
				}
				nextHID++
				nodes = append(nodes, n)
			}
		}
		for _, n := range nodes {
			for _, childIdx := range hSameColChildren[cellIdx] {
				n.children = append(n.children, expandHTree(childIdx, n)...)
			}
		}
		return nodes
	}

	var calcHSpan func(n *hNode) int
	calcHSpan = func(n *hNode) int {
		byChild := map[int][]*hNode{}
		for _, ch := range n.children {
			byChild[ch.cellIdx] = append(byChild[ch.cellIdx], ch)
		}
		maxSpan := 1
		if len(byChild) > 0 {
			maxSpan = 0
			for _, list := range byChild {
				s := 0
				for _, ch := range list {
					s += calcHSpan(ch)
				}
				if s > maxSpan {
					maxSpan = s
				}
			}
			if maxSpan == 0 {
				maxSpan = 1
			}
		}
		n.colSpan = maxSpan
		return n.colSpan
	}

	type colMapping struct {
		tplCol     int
		finalCol   int
		hInstances map[int]*hNode
	}

	var colWidths []float64
	var colMaps []colMapping
	tplColFinalStart := make([]int, len(g.Columns))
	tplColFinalEnd := make([]int, len(g.Columns))

	var assignHPositions func(n *hNode, startCol int, colsSlice []colMapping)
	assignHPositions = func(n *hNode, startCol int, colsSlice []colMapping) {
		n.startCol = startCol
		for c := startCol; c < startCol+n.colSpan && c < len(colsSlice); c++ {
			colsSlice[c].hInstances[n.cellIdx] = n
		}
		byChild := map[int][]*hNode{}
		for _, ch := range n.children {
			byChild[ch.cellIdx] = append(byChild[ch.cellIdx], ch)
		}
		for _, list := range byChild {
			cur := startCol
			for _, ch := range list {
				assignHPositions(ch, cur, colsSlice)
				cur += ch.colSpan
			}
		}
	}

	for tc := 0; tc < len(g.Columns); tc++ {
		tplColFinalStart[tc] = len(colWidths)
		roots := hColRoots[tc]
		if len(roots) == 0 {
			colMaps = append(colMaps, colMapping{tplCol: tc, finalCol: len(colWidths), hInstances: map[int]*hNode{}})
			colWidths = append(colWidths, g.Columns[tc].WidthMm)
		} else {
			rootTrees := make([][]*hNode, len(roots))
			maxSpan := 0
			for ri, rootIdx := range roots {
				nodes := expandHTree(rootIdx, nil)
				rootTrees[ri] = nodes
				total := 0
				for _, n := range nodes {
					total += calcHSpan(n)
				}
				if total > maxSpan {
					maxSpan = total
				}
			}
			if maxSpan == 0 {
				maxSpan = 1
			}
			baseCol := len(colWidths)
			blockCols := make([]colMapping, maxSpan)
			for i := 0; i < maxSpan; i++ {
				blockCols[i] = colMapping{tplCol: tc, finalCol: baseCol + i, hInstances: map[int]*hNode{}}
			}
			for _, nodes := range rootTrees {
				cur := 0
				for _, n := range nodes {
					assignHPositions(n, cur, blockCols)
					cur += n.colSpan
				}
			}
			for i := range blockCols {
				colMaps = append(colMaps, blockCols[i])
				colWidths = append(colWidths, g.Columns[tc].WidthMm)
			}
		}
		tplColFinalEnd[tc] = len(colWidths)
	}

	if len(finalRows)*len(colWidths) > MaxExpandedCells {
		return nil, fmt.Errorf("inkgrid.grid.row_limit_exceeded: 展开后单元格数 %d 超过上限 %d", len(finalRows)*len(colWidths), MaxExpandedCells)
	}

	// Stage 4 & 5: Materialize Cell Instances into ExpandedSheet
	var expandedCells []ExpandedCell
	originIndex := make(map[string][]int) // coord -> indices in expandedCells
	emittedVNode := make(map[[2]int]bool) // (cellIdx, vNode.id)
	emittedHNode := make(map[[2]int]bool) // (cellIdx, hNode.id)
	emittedStatic := make(map[[3]int]bool) // (cellIdx, finalRow, finalCol)

	rowCounterByCell := make(map[int]int)
	groupCounterByCell := make(map[[2]int]int)

	for fr, rm := range rowMaps {
		for fc, cm := range colMaps {
			cellIdx, ok := byPos[[2]int{rm.tplRow, cm.tplCol}]
			if !ok {
				continue
			}
			meta := &metas[cellIdx]
			c := meta.def

			// Determine vertical span & skip duplicates for parent vNodes spanning multiple rows
			vSpan := 1
			var activeV *vNode
			if c.Expand == schema.ExpandDown {
				vn := rm.vInstances[cellIdx]
				if vn == nil {
					continue
				}
				if emittedVNode[[2]int{cellIdx, vn.id}] {
					continue
				}
				emittedVNode[[2]int{cellIdx, vn.id}] = true
				activeV = vn
				vSpan = vn.rowSpan
			} else {
				if c.RowSpan > 1 {
					endTpl := c.Row + c.RowSpan - 1
					if endTpl < len(tplRowFinalEnd) && tplRowFinalEnd[endTpl] > fr {
						vSpan = tplRowFinalEnd[endTpl] - fr
					}
				}
				if meta.leftParent >= 0 {
					activeV = rm.vInstances[meta.leftParent]
				}
			}

			// Determine horizontal span & skip duplicates for parent hNodes spanning multiple cols
			hSpan := 1
			var activeH *hNode
			if c.Expand == schema.ExpandRight {
				hn := cm.hInstances[cellIdx]
				if hn == nil {
					continue
				}
				if emittedHNode[[2]int{cellIdx, hn.id}] {
					continue
				}
				emittedHNode[[2]int{cellIdx, hn.id}] = true
				activeH = hn
				hSpan = hn.colSpan
			} else {
				if c.ColSpan > 1 {
					endTpl := c.Col + c.ColSpan - 1
					if endTpl < len(tplColFinalEnd) && tplColFinalEnd[endTpl] > fc {
						hSpan = tplColFinalEnd[endTpl] - fc
					}
				}
				if meta.topParent >= 0 {
					activeH = cm.hInstances[meta.topParent]
				}
			}

			if emittedStatic[[3]int{cellIdx, fr, fc}] {
				continue
			}
			emittedStatic[[3]int{cellIdx, fr, fc}] = true

			// Record ancestor lineage
			vAnc := map[int]int{}
			for k, vn := range rm.vInstances {
				vAnc[k] = vn.id
			}
			if activeV != nil {
				for cur := activeV; cur != nil; cur = cur.parent {
					vAnc[cur.cellIdx] = cur.id
				}
			}
			hAnc := map[int]int{}
			for k, hn := range cm.hInstances {
				hAnc[k] = hn.id
			}
			if activeH != nil {
				for cur := activeH; cur != nil; cur = cur.parent {
					hAnc[cur.cellIdx] = cur.id
				}
			}

			rowCounterByCell[cellIdx]++
			rowNum := rowCounterByCell[cellIdx]
			grpID := 0
			if activeV != nil && activeV.parent != nil {
				grpID = activeV.parent.id
			} else if activeV != nil {
				grpID = activeV.id
			}
			groupCounterByCell[[2]int{cellIdx, grpID}]++
			grpNum := groupCounterByCell[[2]int{cellIdx, grpID}]

			// Compute non-formula cell value (Stage 4 Cross-Tab Intersection!)
			val := expr.NullVal()
			switch c.Kind {
			case schema.CellText:
				val = expr.StrVal(c.Value)
			case schema.CellField:
				if c.Expand == schema.ExpandDown && activeV != nil {
					val = activeV.value
				} else if c.Expand == schema.ExpandRight && activeH != nil {
					val = activeH.value
				} else if c.Binding != nil {
					val = resolveFieldIntersection(c.Binding, activeV, activeH, dc)
				}
			}

			resStyle := schema.ResolveStyle(tpl.Styles, c.StyleRef, c.Style)
			ec := ExpandedCell{
				Row:         fr,
				Col:         fc,
				RowSpan:     vSpan,
				ColSpan:     hSpan,
				OriginCoord: meta.coord,
				Kind:        c.Kind,
				Value:       val,
				Style:       resStyle,
				Diagonal:    c.Diagonal,
				Image:       c.Image,
				Barcode:     c.Barcode,
				QRCode:      c.QRCode,
				Chart:       c.Chart,
				ChartPoints: extractChartPoints(c.Chart, dc),
				vAncestors:  vAnc,
				hAncestors:  hAnc,
				rowNum:      rowNum,
				groupRow:    grpNum,
				cellDef:     c,
			}
			expandedCells = append(expandedCells, ec)
			originIndex[meta.coord] = append(originIndex[meta.coord], len(expandedCells)-1)
		}
	}

	// Stage 6: Scoped Formula & Interpolation Evaluation (two passes to support formula-referencing-formula)
	baseVars := buildBaseVars(dc)
	idxCache := buildCellIndex(expandedCells, originIndex)
	// Pre-parse formula ASTs once per template cell (avoids 10K redundant lex/parse passes!)
	parsedFormulas := make(map[*schema.GridCellDef]expr.Node, len(g.Cells))
	deferredMap := make(map[*schema.GridCellDef]bool, len(g.Cells))
	for i := range g.Cells {
		c := &g.Cells[i]
		if c.Kind == schema.CellFormula && c.Formula != "" {
			if expr.ContainsDeferredPageFunc(c.Formula, true) {
				deferredMap[c] = true
				continue
			}
			n, err := expr.Parse(c.Formula)
			if err != nil {
				return nil, fmt.Errorf("单元格 %s 公式 %q 语法错误: %w", schema.CoordToA1(c.Row, c.Col), c.Formula, err)
			}
			parsedFormulas[c] = n
		} else if c.Kind == schema.CellText && strings.Contains(c.Value, "${") {
			if expr.ContainsDeferredPageFunc(c.Value, false) {
				deferredMap[c] = true
			}
		}
	}

	// Only run pass 2 if any formula actually references another formula cell
	needSecondPass := false
	for i := range g.Cells {
		if g.Cells[i].Kind == schema.CellFormula {
			needSecondPass = true
			break
		}
	}
	passes := 1
	if needSecondPass {
		passes = 2
	}

	for pass := 0; pass < passes; pass++ {
		for i := range expandedCells {
			ec := &expandedCells[i]
			c := ec.cellDef
			if c == nil {
				continue
			}
			if c.Kind == schema.CellFormula {
				if deferredMap[c] {
					ec.DeferredExpr = c.Formula
					ec.DeferredIsFormula = true
					continue
				}
				// On pass 2, skip formulas that don't depend on other formula cells? Even simpler: fast O(1) eval!
				env := makeScopedEnv(ec, expandedCells, idxCache, baseVars)
				v, err := expr.EvalNode(parsedFormulas[c], env)
				if err != nil {
					return nil, fmt.Errorf("单元格 %s 公式 %q 求值失败: %w", ec.OriginCoord, c.Formula, err)
				}
				ec.Value = v
			} else if pass == 0 && c.Kind == schema.CellText && strings.Contains(c.Value, "${") {
				if deferredMap[c] {
					ec.DeferredExpr = c.Value
					ec.DeferredIsFormula = false
					continue
				}
				env := makeScopedEnv(ec, expandedCells, idxCache, baseVars)
				s, err := expr.Interpolate(c.Value, env)
				if err != nil {
					return nil, fmt.Errorf("单元格 %s 文本插值 %q 失败: %w", ec.OriginCoord, c.Value, err)
				}
				ec.Value = expr.StrVal(s)
			} else if pass == 0 && c.Kind == schema.CellBarcode && c.Barcode != nil && strings.Contains(c.Barcode.Value, "${") {
				env := makeScopedEnv(ec, expandedCells, idxCache, baseVars)
				s, _ := expr.Interpolate(c.Barcode.Value, env)
				cp := *c.Barcode
				cp.Value = s
				ec.Barcode = &cp
			} else if pass == 0 && c.Kind == schema.CellQRCode && c.QRCode != nil && strings.Contains(c.QRCode.Value, "${") {
				env := makeScopedEnv(ec, expandedCells, idxCache, baseVars)
				s, _ := expr.Interpolate(c.QRCode.Value, env)
				cp := *c.QRCode
				cp.Value = s
				ec.QRCode = &cp
			}
		}
	}

	// Stage 7: Format DisplayText, Conditional Styles, and MergeSameValue
	for i := range expandedCells {
		ec := &expandedCells[i]
		c := ec.cellDef
		if ec.DeferredExpr == "" {
			if ec.Value.IsNull() && c != nil && c.EmptyValue != "" {
				ec.DisplayText = c.EmptyValue
			} else {
				ec.DisplayText = expr.FormatValue(ec.Value, ec.Style.Format)
			}
		}
		if c != nil && len(c.ConditionalStyles) > 0 {
			env := makeScopedEnv(ec, expandedCells, idxCache, baseVars)
			localVars := make(map[string]expr.Value, 4)
			for k, v := range env.Vars {
				localVars[k] = v
			}
			localVars["value"] = ec.Value
			env.Vars = localVars
			for _, cs := range c.ConditionalStyles {
				cond, err := expr.Eval(cs.When, env)
				if err == nil && cond.AsBool() {
					ec.Style = schema.ApplyStyleOverlay(ec.Style, cs.Style)
				}
			}
		}
	}

	expandedCells = applyMergeSameValue(expandedCells)

	// Build blank row prototype for fixedDetailRowsPerPage + padBlankRows
	var blankProto []ExpandedCell
	if g.Pagination.PadBlankRows && g.Pagination.BlankRowTemplateRow >= 0 && g.Pagination.BlankRowTemplateRow < len(g.Rows) {
		btRow := g.Pagination.BlankRowTemplateRow
		for fc, cm := range colMaps {
			if cellIdx, ok := byPos[[2]int{btRow, cm.tplCol}]; ok {
				c := &g.Cells[cellIdx]
				blankProto = append(blankProto, ExpandedCell{
					Col:     fc,
					RowSpan: 1,
					ColSpan: 1,
					Kind:    schema.CellText,
					Style:   schema.ResolveStyle(tpl.Styles, c.StyleRef, c.Style),
				})
			}
		}
	}

	return &ExpandedSheet{
		RowCount:      len(finalRows),
		ColCount:      len(colWidths),
		ColWidthsMm:   colWidths,
		Rows:          finalRows,
		Cells:         expandedCells,
		Pagination:    g.Pagination,
		Template:      tpl,
		BlankRowCells: blankProto,
	}, nil
}

func extractChartPoints(ch *schema.ChartSpec, dc *DataContext) []ChartPoint {
	if ch == nil || ch.Dataset == "" || ch.LabelField == "" || ch.ValueField == "" {
		return nil
	}
	rows := dc.Datasets[ch.Dataset]
	if len(rows) == 0 {
		return nil
	}
	// Aggregate by label preserving first-seen order
	type agg struct {
		label string
		sum   decimal.Decimal
	}
	var order []string
	byLbl := map[string]*agg{}
	for _, r := range rows {
		lbl := r[ch.LabelField].AsString()
		d, _ := r[ch.ValueField].AsDecimal()
		it, ok := byLbl[lbl]
		if !ok {
			it = &agg{label: lbl}
			byLbl[lbl] = it
			order = append(order, lbl)
		}
		it.sum = it.sum.Add(d)
	}
	pts := make([]ChartPoint, 0, len(order))
	for _, k := range order {
		f64, _ := byLbl[k].sum.Float64()
		pts = append(pts, ChartPoint{Label: k, Value: f64})
	}
	return pts
}

func detectCycle(metas []cellMeta) []string {
	n := len(metas)
	inDeg := make([]int, n)
	adj := make([][]int, n)
	for i := range metas {
		if metas[i].leftParent >= 0 {
			p := metas[i].leftParent
			adj[p] = append(adj[p], i)
			inDeg[i]++
		}
		if metas[i].topParent >= 0 {
			p := metas[i].topParent
			adj[p] = append(adj[p], i)
			inDeg[i]++
		}
	}
	var q []int
	for i := 0; i < n; i++ {
		if inDeg[i] == 0 {
			q = append(q, i)
		}
	}
	visited := 0
	for len(q) > 0 {
		u := q[0]
		q = q[1:]
		visited++
		for _, v := range adj[u] {
			inDeg[v]--
			if inDeg[v] == 0 {
				q = append(q, v)
			}
		}
	}
	if visited == n {
		return nil
	}
	var cyc []string
	for i := 0; i < n; i++ {
		if inDeg[i] > 0 {
			cyc = append(cyc, metas[i].coord)
		}
	}
	return cyc
}

func filterRows(allRows []map[string]expr.Value, indices []int, filterExpr string, dc *DataContext, parent *vNode) []int {
	if strings.TrimSpace(filterExpr) == "" {
		return indices
	}
	out := make([]int, 0, len(indices))
	for _, ri := range indices {
		vars := make(map[string]expr.Value, len(allRows[ri])+len(dc.Params)+2)
		for k, v := range dc.Params {
			vars[k] = v
		}
		for k, v := range allRows[ri] {
			vars[k] = v
		}
		if parent != nil {
			vars["parent"] = parent.value
		}
		v, err := expr.Eval(filterExpr, &expr.Env{Vars: vars})
		if err == nil && v.AsBool() {
			out = append(out, ri)
		}
	}
	return out
}

func sortRows(allRows []map[string]expr.Value, indices []int, specs []schema.SortSpec) []int {
	if len(specs) == 0 || len(indices) <= 1 {
		return indices
	}
	cp := append([]int(nil), indices...)
	sort.SliceStable(cp, func(i, j int) bool {
		ri, rj := allRows[cp[i]], allRows[cp[j]]
		for _, sp := range specs {
			cmp := expr.Compare(ri[sp.Field], rj[sp.Field])
			if cmp != 0 {
				if strings.EqualFold(sp.Dir, "desc") {
					return cmp > 0
				}
				return cmp < 0
			}
		}
		return false
	})
	return cp
}

func resolveFieldIntersection(b *schema.FieldBinding, v *vNode, h *hNode, dc *DataContext) expr.Value {
	allRows := dc.Datasets[b.Dataset]
	if len(allRows) == 0 {
		return expr.NullVal()
	}

	var matched []int
	vHas := v != nil && v.dataset == b.Dataset
	hHas := h != nil && h.dataset == b.Dataset

	switch {
	case vHas && hHas:
		matched = intersectSortedOrSet(v.rowIndices, h.rowIndices)
	case vHas:
		matched = v.rowIndices
	case hHas:
		matched = h.rowIndices
	default:
		matched = make([]int, len(allRows))
		for i := range allRows {
			matched[i] = i
		}
	}

	if len(matched) == 0 {
		return expr.NullVal()
	}

	op := strings.ToLower(b.SummaryOp)
	if b.Mode == "summary" || op != "" || (len(matched) > 1 && b.Mode != "list") {
		if op == "" {
			op = "sum"
		}
		switch op {
		case "count":
			return expr.IntVal(int64(len(matched)))
		case "first":
			return allRows[matched[0]][b.Field]
		case "avg":
			sum := decimal.Zero
			cnt := int64(0)
			for _, ri := range matched {
				if d, ok := allRows[ri][b.Field].AsDecimal(); ok {
					sum = sum.Add(d)
					cnt++
				}
			}
			if cnt == 0 {
				return expr.DecVal(decimal.Zero)
			}
			return expr.DecVal(sum.DivRound(decimal.NewFromInt(cnt), 6))
		case "min":
			var best *decimal.Decimal
			for _, ri := range matched {
				if d, ok := allRows[ri][b.Field].AsDecimal(); ok {
					if best == nil || d.LessThan(*best) {
						cp := d
						best = &cp
					}
				}
			}
			if best == nil {
				return expr.NullVal()
			}
			return expr.DecVal(*best)
		case "max":
			var best *decimal.Decimal
			for _, ri := range matched {
				if d, ok := allRows[ri][b.Field].AsDecimal(); ok {
					if best == nil || d.GreaterThan(*best) {
						cp := d
						best = &cp
					}
				}
			}
			if best == nil {
				return expr.NullVal()
			}
			return expr.DecVal(*best)
		default: // sum
			sum := decimal.Zero
			anyNum := false
			for _, ri := range matched {
				if d, ok := allRows[ri][b.Field].AsDecimal(); ok {
					sum = sum.Add(d)
					anyNum = true
				}
			}
			if !anyNum {
				return allRows[matched[0]][b.Field]
			}
			return expr.DecVal(sum)
		}
	}
	return allRows[matched[0]][b.Field]
}

func intersectSortedOrSet(a, b []int) []int {
	if len(a) > len(b) {
		a, b = b, a
	}
	set := make(map[int]struct{}, len(a))
	for _, x := range a {
		set[x] = struct{}{}
	}
	var out []int
	for _, y := range b {
		if _, ok := set[y]; ok {
			out = append(out, y)
		}
	}
	return out
}

func buildBaseVars(dc *DataContext) map[string]expr.Value {
	vars := make(map[string]expr.Value, len(dc.Params)+len(dc.Datasets))
	for k, v := range dc.Params {
		vars[k] = v
	}
	for dsName, rows := range dc.Datasets {
		list := make([]expr.Value, len(rows))
		for i, r := range rows {
			list[i] = expr.MapVal(r)
		}
		vars[dsName] = expr.ListVal(list)
	}
	return vars
}

// cellIndex provides O(1) ancestor-indexed cell reference lookup instead of O(N) linear scan.
type cellIndex struct {
	allByOrigin map[string][]int
	// byOriginVAnc[coord][tplCellIdx][vNodeID] -> []expandedCellIdx
	byOriginVAnc map[string]map[int]map[int][]int
	// byOriginHAnc[coord][tplCellIdx][hNodeID] -> []expandedCellIdx
	byOriginHAnc map[string]map[int]map[int][]int
}

func buildCellIndex(all []ExpandedCell, originIndex map[string][]int) *cellIndex {
	ci := &cellIndex{
		allByOrigin:  originIndex,
		byOriginVAnc: make(map[string]map[int]map[int][]int, len(originIndex)),
		byOriginHAnc: make(map[string]map[int]map[int][]int, len(originIndex)),
	}
	for coord, idxs := range originIndex {
		vm := make(map[int]map[int][]int)
		hm := make(map[int]map[int][]int)
		for _, idx := range idxs {
			ec := &all[idx]
			for tCell, vID := range ec.vAncestors {
				if vm[tCell] == nil {
					vm[tCell] = make(map[int][]int)
				}
				vm[tCell][vID] = append(vm[tCell][vID], idx)
			}
			for tCell, hID := range ec.hAncestors {
				if hm[tCell] == nil {
					hm[tCell] = make(map[int][]int)
				}
				hm[tCell][hID] = append(hm[tCell][hID], idx)
			}
		}
		ci.byOriginVAnc[coord] = vm
		ci.byOriginHAnc[coord] = hm
	}
	return ci
}

func (ci *cellIndex) lookup(key string, cur *ExpandedCell, all []ExpandedCell) []int {
	idxs := ci.allByOrigin[key]
	if len(idxs) == 0 {
		return nil
	}
	// Pick the smallest candidate bucket via shared vertical or horizontal ancestor in O(1)!
	candidates := idxs
	if vm := ci.byOriginVAnc[key]; len(vm) > 0 && len(cur.vAncestors) > 0 {
		for tCell, vID := range cur.vAncestors {
			if bucketMap, ok := vm[tCell]; ok {
				b := bucketMap[vID]
				if len(b) < len(candidates) {
					candidates = b
				}
			}
		}
	}
	if hm := ci.byOriginHAnc[key]; len(hm) > 0 && len(cur.hAncestors) > 0 {
		for tCell, hID := range cur.hAncestors {
			if bucketMap, ok := hm[tCell]; ok {
				b := bucketMap[hID]
				if len(b) < len(candidates) {
					candidates = b
				}
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	// Exact compatibility filter on the already tiny candidate slice
	var out []int
	for _, idx := range candidates {
		cand := &all[idx]
		if isAncestorCompatible(cur.vAncestors, cand.vAncestors) && isAncestorCompatible(cur.hAncestors, cand.hAncestors) {
			out = append(out, idx)
		}
	}
	return out
}

func makeScopedEnv(cur *ExpandedCell, all []ExpandedCell, ci *cellIndex, baseVars map[string]expr.Value) *expr.Env {
	resolveCell := func(ref string) (expr.Value, bool) {
		if ref == "__row_num" {
			return expr.IntVal(int64(cur.rowNum)), true
		}
		if ref == "__group_row_num" {
			return expr.IntVal(int64(cur.groupRow)), true
		}
		if v, ok := baseVars[ref]; ok {
			return v, true
		}
		if _, _, ok := schema.ParseA1(ref); !ok {
			return expr.NullVal(), false
		}
		key := strings.ToUpper(ref)
		matchedIdxs := ci.lookup(key, cur, all)
		if len(matchedIdxs) == 1 {
			return all[matchedIdxs[0]].Value, true
		}
		vals := make([]expr.Value, len(matchedIdxs))
		for i, idx := range matchedIdxs {
			vals[i] = all[idx].Value
		}
		return expr.ListVal(vals), true
	}

	return &expr.Env{
		Vars: map[string]expr.Value{
			"__row_num":       expr.IntVal(int64(cur.rowNum)),
			"__group_row_num": expr.IntVal(int64(cur.groupRow)),
		},
		ResolveCell: resolveCell,
		ResolveFunc: func(name string, args []expr.Node, eval func(expr.Node) (expr.Value, error)) (expr.Value, bool, error) {
			if name == "RATIO" && len(args) == 2 {
				partV, err := eval(args[0])
				if err != nil {
					return expr.NullVal(), true, err
				}
				if id, ok := args[1].(expr.IdentNode); ok {
					key := strings.ToUpper(id.Name)
					sum := decimal.Zero
					for _, idx := range ci.allByOrigin[key] {
						if isAncestorCompatible(cur.hAncestors, all[idx].hAncestors) {
							if d, ok := all[idx].Value.AsDecimal(); ok {
								sum = sum.Add(d)
							}
						}
					}
					partD, _ := partV.AsDecimal()
					if sum.IsZero() {
						return expr.DecVal(decimal.Zero), true, nil
					}
					return expr.DecVal(partD.DivRound(sum, 6)), true, nil
				}
			}
			return expr.NullVal(), false, nil
		},
	}
}

// isAncestorCompatible returns true if every ancestor shared by cur and cand has the exact same instance ID.
func isAncestorCompatible(curAnc, candAnc map[int]int) bool {
	for cellIdx, curID := range curAnc {
		if candID, ok := candAnc[cellIdx]; ok && candID != curID {
			return false
		}
	}
	return true
}

func applyMergeSameValue(cells []ExpandedCell) []ExpandedCell {
	// Index cells by (col, row) for columns having mergeSameValue
	byCol := map[int][]int{}
	for i := range cells {
		if cells[i].cellDef != nil && cells[i].cellDef.MergeSameValue && cells[i].RowSpan == 1 {
			byCol[cells[i].Col] = append(byCol[cells[i].Col], i)
		}
	}
	removed := map[int]bool{}
	for _, idxs := range byCol {
		sort.Slice(idxs, func(i, j int) bool { return cells[idxs[i]].Row < cells[idxs[j]].Row })
		for k := 0; k < len(idxs); {
			head := idxs[k]
			span := 1
			for k+span < len(idxs) {
				next := idxs[k+span]
				if cells[next].Row == cells[head].Row+span &&
					cells[next].DisplayText == cells[head].DisplayText &&
					cells[next].OriginCoord == cells[head].OriginCoord {
					removed[next] = true
					span++
				} else {
					break
				}
			}
			cells[head].RowSpan = span
			k += span
		}
	}
	if len(removed) == 0 {
		return cells
	}
	out := make([]ExpandedCell, 0, len(cells)-len(removed))
	for i := range cells {
		if !removed[i] {
			out = append(out, cells[i])
		}
	}
	return out
}
