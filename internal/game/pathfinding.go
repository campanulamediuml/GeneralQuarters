package game

import (
	"container/heap"
	"math"
)

type hexPathNode struct {
	coord     string
	steps     int
	estimate  int
	deviation float64
}

type hexPathQueue []hexPathNode

func (q hexPathQueue) Len() int { return len(q) }

func (q hexPathQueue) Less(i, j int) bool {
	if q[i].estimate != q[j].estimate {
		return q[i].estimate < q[j].estimate
	}
	if math.Abs(q[i].deviation-q[j].deviation) > 1e-9 {
		return q[i].deviation < q[j].deviation
	}
	if q[i].steps != q[j].steps {
		return q[i].steps > q[j].steps
	}
	return q[i].coord < q[j].coord
}

func (q hexPathQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }

func (q *hexPathQueue) Push(value any) {
	*q = append(*q, value.(hexPathNode))
}

func (q *hexPathQueue) Pop() any {
	old := *q
	last := len(old) - 1
	value := old[last]
	*q = old[:last]
	return value
}

func shortestHexPath(from, to string, canStep func(string, string) bool) ([]string, bool) {
	if from == to {
		return nil, true
	}
	if _, _, err := ParseCoord(from); err != nil {
		return nil, false
	}
	if _, _, err := ParseCoord(to); err != nil {
		return nil, false
	}

	bestSteps := map[string]int{from: 0}
	parent := map[string]string{from: ""}
	queue := &hexPathQueue{{coord: from, estimate: Distance(from, to)}}
	heap.Init(queue)
	for queue.Len() > 0 {
		current := heap.Pop(queue).(hexPathNode)
		if current.steps != bestSteps[current.coord] {
			continue
		}
		if current.coord == to {
			path := []string{}
			for node := to; node != from; node = parent[node] {
				path = append(path, node)
			}
			for left, right := 0, len(path)-1; left < right; left, right = left+1, right-1 {
				path[left], path[right] = path[right], path[left]
			}
			return path, true
		}
		for _, next := range Neighbors(current.coord) {
			if !canStep(current.coord, next) {
				continue
			}
			steps := current.steps + 1
			if previous, seen := bestSteps[next]; seen && previous <= steps {
				continue
			}
			bestSteps[next] = steps
			parent[next] = current.coord
			heap.Push(queue, hexPathNode{
				coord:     next,
				steps:     steps,
				estimate:  steps + Distance(next, to),
				deviation: hexPathDeviation(next, from, to),
			})
		}
	}
	return nil, false
}

func hexPathDeviation(coord, from, to string) float64 {
	row, col, err := ParseCoord(coord)
	if err != nil {
		return 0
	}
	fromRow, fromCol, err := ParseCoord(from)
	if err != nil {
		return 0
	}
	toRow, toCol, err := ParseCoord(to)
	if err != nil {
		return 0
	}
	px, py := hexCenter(row, col)
	ax, ay := hexCenter(fromRow, fromCol)
	bx, by := hexCenter(toRow, toCol)
	dx, dy := bx-ax, by-ay
	if dx == 0 && dy == 0 {
		return 0
	}
	return math.Abs((px-ax)*dy-(py-ay)*dx) / math.Hypot(dx, dy)
}
