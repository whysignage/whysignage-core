package wayfinder

import (
	"container/heap"
	"errors"
	"fmt"
	"math"
	"strings"
)

var (
	// ErrInvalidEndpoint is returned when source or destination node/POI cannot be resolved.
	ErrInvalidEndpoint = errors.New("invalid route endpoint")
	// ErrNoRoute is returned when no valid path exists under the requested constraints.
	ErrNoRoute = errors.New("no route found")
)

type adjEdge struct {
	toNodeID  string
	distanceM float64
	kind      string
}

type pqItem struct {
	nodeID string
	fScore float64
	index  int
}

type priorityQueue []*pqItem

func (pq priorityQueue) Len() int           { return len(pq) }
func (pq priorityQueue) Less(i, j int) bool { return pq[i].fScore < pq[j].fScore }
func (pq priorityQueue) Swap(i, j int) {
	pq[i], pq[j] = pq[j], pq[i]
	pq[i].index = i
	pq[j].index = j
}
func (pq *priorityQueue) Push(x any) {
	it := x.(*pqItem)
	it.index = len(*pq)
	*pq = append(*pq, it)
}
func (pq *priorityQueue) Pop() any {
	old := *pq
	n := len(old)
	it := old[n-1]
	old[n-1] = nil
	*pq = old[:n-1]
	return it
}

// FindRoute executes multi-floor A* pathfinding on Building, respecting accessibleOnly.
func FindRoute(b Building, req RouteRequest) (RouteResult, error) {
	locale := strings.ToLower(strings.TrimSpace(req.Locale))
	if locale == "" {
		locale = strings.ToLower(strings.TrimSpace(b.DefaultLocale))
	}
	if locale == "" {
		locale = "it"
	}

	nodesByID := make(map[string]NavNode, len(b.Nodes))
	for _, n := range b.Nodes {
		nodesByID[n.ID] = n
	}
	floorLevel := make(map[string]int, len(b.Floors))
	floorLabel := make(map[string]string, len(b.Floors))
	for _, f := range b.Floors {
		floorLevel[f.ID] = f.Level
		floorLabel[f.ID] = f.Label
	}

	toNodeID := strings.TrimSpace(req.ToNodeID)
	if toNodeID == "" && req.ToPOIID != "" {
		for _, p := range b.POIs {
			if p.ID == req.ToPOIID {
				toNodeID = p.NodeID
				break
			}
		}
	}

	fromNode, okFrom := nodesByID[req.FromNodeID]
	toNode, okTo := nodesByID[toNodeID]
	if !okFrom || !okTo {
		return RouteResult{}, ErrInvalidEndpoint
	}
	if req.AccessibleOnly && (!fromNode.Accessible || !toNode.Accessible) {
		return RouteResult{}, ErrNoRoute
	}

	if fromNode.ID == toNode.ID {
		return RouteResult{
			BuildingID:       b.ID,
			FromNodeID:       fromNode.ID,
			ToNodeID:         toNode.ID,
			AccessibleOnly:   req.AccessibleOnly,
			Locale:           locale,
			NodeIDs:          []string{fromNode.ID},
			Steps:            []RouteStep{},
			FloorsTraversed:  []string{fromNode.FloorID},
			TotalDistanceM:   0,
			EstimatedWalkSec: 0,
		}, nil
	}

	adj := make(map[string][]adjEdge, len(b.Nodes))
	for _, e := range b.Edges {
		if req.AccessibleOnly && !e.Accessible {
			continue
		}
		fn, ok1 := nodesByID[e.FromNodeID]
		tn, ok2 := nodesByID[e.ToNodeID]
		if !ok1 || !ok2 {
			continue
		}
		if req.AccessibleOnly && (!fn.Accessible || !tn.Accessible) {
			continue
		}
		kind := e.Kind
		if kind == "" {
			kind = "walk"
		}
		if req.AccessibleOnly && (kind == "stairs" || fn.Kind == "stairs" || tn.Kind == "stairs") {
			continue
		}
		adj[e.FromNodeID] = append(adj[e.FromNodeID], adjEdge{
			toNodeID:  e.ToNodeID,
			distanceM: e.DistanceM,
			kind:      kind,
		})
		if e.Bidirectional {
			adj[e.ToNodeID] = append(adj[e.ToNodeID], adjEdge{
				toNodeID:  e.FromNodeID,
				distanceM: e.DistanceM,
				kind:      kind,
			})
		}
	}

	heuristic := func(a, c NavNode) float64 {
		dx := a.X - c.X
		dy := a.Y - c.Y
		dFloor := math.Abs(float64(floorLevel[a.FloorID] - floorLevel[c.FloorID]))
		return math.Hypot(dx, dy) + dFloor*5.0
	}

	gScore := map[string]float64{fromNode.ID: 0}
	cameFrom := make(map[string]string)
	cameVia := make(map[string]adjEdge)
	closed := make(map[string]bool)

	pq := &priorityQueue{}
	heap.Init(pq)
	heap.Push(pq, &pqItem{nodeID: fromNode.ID, fScore: heuristic(fromNode, toNode)})

	found := false
	for pq.Len() > 0 {
		cur := heap.Pop(pq).(*pqItem)
		if cur.nodeID == toNode.ID {
			found = true
			break
		}
		if closed[cur.nodeID] {
			continue
		}
		closed[cur.nodeID] = true

		curG := gScore[cur.nodeID]
		for _, edge := range adj[cur.nodeID] {
			if closed[edge.toNodeID] {
				continue
			}
			tentative := curG + edge.distanceM
			prevG, exists := gScore[edge.toNodeID]
			if !exists || tentative < prevG {
				cameFrom[edge.toNodeID] = cur.nodeID
				cameVia[edge.toNodeID] = edge
				gScore[edge.toNodeID] = tentative
				nextNode := nodesByID[edge.toNodeID]
				heap.Push(pq, &pqItem{
					nodeID: edge.toNodeID,
					fScore: tentative + heuristic(nextNode, toNode),
				})
			}
		}
	}

	if !found {
		return RouteResult{}, ErrNoRoute
	}

	// Reconstruct path forward
	var rev []string
	curID := toNode.ID
	for curID != "" {
		rev = append(rev, curID)
		if curID == fromNode.ID {
			break
		}
		curID = cameFrom[curID]
	}
	nodeIDs := make([]string, len(rev))
	for i := range rev {
		nodeIDs[i] = rev[len(rev)-1-i]
	}

	steps := make([]RouteStep, 0, len(nodeIDs)-1)
	seenFloors := make(map[string]bool)
	var floorsTraversed []string
	recordFloor := func(fid string) {
		if fid != "" && !seenFloors[fid] {
			seenFloors[fid] = true
			floorsTraversed = append(floorsTraversed, fid)
		}
	}
	recordFloor(fromNode.FloorID)

	var totalDist float64
	for i := 0; i+1 < len(nodeIDs); i++ {
		u := nodesByID[nodeIDs[i]]
		v := nodesByID[nodeIDs[i+1]]
		edge := cameVia[v.ID]
		totalDist += edge.distanceM
		recordFloor(v.FloorID)
		steps = append(steps, RouteStep{
			FromNodeID:  u.ID,
			ToNodeID:    v.ID,
			FloorID:     u.FloorID,
			ToFloorID:   v.FloorID,
			Kind:        edge.kind,
			DistanceM:   math.Round(edge.distanceM*10) / 10,
			Instruction: formatInstruction(locale, u, v, edge, floorLabel),
		})
	}

	totalDist = math.Round(totalDist*10) / 10
	walkSec := int(math.Ceil(totalDist / 1.2))

	return RouteResult{
		BuildingID:       b.ID,
		FromNodeID:       fromNode.ID,
		ToNodeID:         toNode.ID,
		AccessibleOnly:   req.AccessibleOnly,
		Locale:           locale,
		NodeIDs:          nodeIDs,
		Steps:            steps,
		FloorsTraversed:  floorsTraversed,
		TotalDistanceM:   totalDist,
		EstimatedWalkSec: walkSec,
	}, nil
}

func formatInstruction(locale string, from, to NavNode, edge adjEdge, floorLabel map[string]string) string {
	targetName := to.Label
	if targetName == "" {
		targetName = to.ID
	}
	toFloor := floorLabel[to.FloorID]
	if toFloor == "" {
		toFloor = to.FloorID
	}

	switch {
	case strings.HasPrefix(locale, "en"):
		if from.FloorID != to.FloorID {
			if edge.kind == "elevator" {
				return fmt.Sprintf("Take elevator to %s (%.0fm)", toFloor, edge.distanceM)
			}
			return fmt.Sprintf("Take %s to %s (%.0fm)", edge.kind, toFloor, edge.distanceM)
		}
		return fmt.Sprintf("Proceed %.1fm to %s", edge.distanceM, targetName)
	case strings.HasPrefix(locale, "ar"):
		if from.FloorID != to.FloorID {
			if edge.kind == "elevator" {
				return fmt.Sprintf("استخدم المصعد إلى %s (%.0fم)", toFloor, edge.distanceM)
			}
			return fmt.Sprintf("انتقل إلى %s (%.0fم)", toFloor, edge.distanceM)
		}
		return fmt.Sprintf("تابع السير %.1fم نحو %s", edge.distanceM, targetName)
	case strings.HasPrefix(locale, "he"):
		if from.FloorID != to.FloorID {
			if edge.kind == "elevator" {
				return fmt.Sprintf("עלה במעלית אל %s (%.0fמ׳)", toFloor, edge.distanceM)
			}
			if edge.kind == "stairs" {
				return fmt.Sprintf("עלה במדרגות אל %s (%.0fמ׳)", toFloor, edge.distanceM)
			}
			return fmt.Sprintf("עבור אל %s (%.0fמ׳)", toFloor, edge.distanceM)
		}
		return fmt.Sprintf("המשך %.1fמ׳ אל %s", edge.distanceM, targetName)
	default:
		if from.FloorID != to.FloorID {
			if edge.kind == "elevator" {
				return fmt.Sprintf("Prendi l'ascensore fino a %s (%.0fm)", toFloor, edge.distanceM)
			}
			if edge.kind == "stairs" {
				return fmt.Sprintf("Prendi le scale fino a %s (%.0fm)", toFloor, edge.distanceM)
			}
			return fmt.Sprintf("Raggiungi %s tramite %s (%.0fm)", toFloor, edge.kind, edge.distanceM)
		}
		return fmt.Sprintf("Prosegui per %.1fm verso %s", edge.distanceM, targetName)
	}
}
