package rumptytoml

import (
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

const maxPathDepth = 2

type position struct{ line, column int }

type positions map[string]position

func pathKey(path []string) string {
	return strings.Join(path, "\x00")
}

func (ps positions) at(path ...string) position {
	for i := min(len(path), maxPathDepth); i > 0; i-- {
		if p, ok := ps[pathKey(path[:i])]; ok {
			return p
		}
	}
	return position{}
}

type indexer struct {
	ps         positions
	lineStarts []int
	keys       int
}

func indexPositions(data []byte) (positions, int) {
	ix := &indexer{ps: positions{}, lineStarts: []int{0}}
	for i, b := range data {
		if b == '\n' {
			ix.lineStarts = append(ix.lineStarts, i+1)
		}
	}
	p := &unstable.Parser{}
	p.Reset(data)
	var table []string
	for p.NextExpression() {
		expr := p.Expression()
		switch expr.Kind {
		case unstable.Table, unstable.ArrayTable:
			ix.keys++
			table = ix.recordKey(nil, expr.Key())
		case unstable.KeyValue:
			ix.recordKeyValue(table, expr)
		}
	}
	return ix.ps, ix.keys
}

func (ix *indexer) recordKeyValue(prefix []string, kv *unstable.Node) {
	ix.keys++
	path := ix.recordKey(prefix, kv.Key())
	value := kv.Value()
	if value.Kind != unstable.InlineTable {
		return
	}
	children := value.Children()
	for children.Next() {
		if child := children.Node(); child.Kind == unstable.KeyValue {
			ix.recordKeyValue(path, child)
		}
	}
}

func (ix *indexer) recordKey(prefix []string, it unstable.Iterator) []string {
	path := append(make([]string, 0, maxPathDepth), prefix...)
	for len(path) < maxPathDepth && it.Next() {
		n := it.Node()
		path = append(path, string(n.Data))
		k := pathKey(path)
		if _, ok := ix.ps[k]; !ok {
			ix.ps[k] = ix.position(int(n.Raw.Offset))
		}
	}
	return path
}

func (ix *indexer) position(offset int) position {
	line := sort.SearchInts(ix.lineStarts, offset+1) - 1
	return position{line: line + 1, column: offset - ix.lineStarts[line] + 1}
}
