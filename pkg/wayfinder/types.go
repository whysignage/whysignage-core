package wayfinder

// Building defines a multi-floor indoor navigation graph matching wayfinder.schema.json.
type Building struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	DefaultLocale string    `json:"default_locale,omitempty"`
	UpdatedAtUTC  string    `json:"updated_at_utc,omitempty"`
	Floors        []Floor   `json:"floors"`
	Nodes         []NavNode `json:"nodes"`
	Edges         []NavEdge `json:"edges"`
	POIs          []POI     `json:"pois"`
}

// Floor describes a single level inside a building.
type Floor struct {
	ID             string  `json:"id"`
	Level          int     `json:"level"`
	Label          string  `json:"label"`
	SVGAssetSHA256 string  `json:"svg_asset_sha256,omitempty"`
	SVGData        string  `json:"svg_data,omitempty"`
	WidthM         float64 `json:"width_m"`
	HeightM        float64 `json:"height_m"`
}

// NavNode represents a vertex on a floor graph.
type NavNode struct {
	ID         string  `json:"id"`
	FloorID    string  `json:"floor_id"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Kind       string  `json:"kind"` // corridor, kiosk, poi, stairs, elevator, ramp, entrance
	Accessible bool    `json:"accessible"`
	Label      string  `json:"label,omitempty"`
}

// NavEdge connects two navigation nodes within the same floor or across floors.
type NavEdge struct {
	ID            string  `json:"id"`
	FromNodeID    string  `json:"from_node_id"`
	ToNodeID      string  `json:"to_node_id"`
	DistanceM     float64 `json:"distance_m"`
	Accessible    bool    `json:"accessible"`
	Bidirectional bool    `json:"bidirectional"`
	Kind          string  `json:"kind,omitempty"` // walk, stairs, elevator, ramp, shuttle
}

// POI identifies a searchable destination tied to a graph node.
type POI struct {
	ID          string            `json:"id"`
	NodeID      string            `json:"node_id"`
	FloorID     string            `json:"floor_id"`
	Name        string            `json:"name"`
	Category    string            `json:"category"`
	Description string            `json:"description,omitempty"`
	Keywords    []string          `json:"keywords,omitempty"`
	I18nNames   map[string]string `json:"i18n_names,omitempty"`
}

// RouteRequest asks A* to compute the best path between two nodes (or a node and POI).
type RouteRequest struct {
	FromNodeID     string `json:"from_node_id"`
	ToNodeID       string `json:"to_node_id,omitempty"`
	ToPOIID        string `json:"to_poi_id,omitempty"`
	AccessibleOnly bool   `json:"accessible_only"`
	Locale         string `json:"locale,omitempty"`
}

// RouteStep represents one segment along the computed route.
type RouteStep struct {
	FromNodeID  string  `json:"from_node_id"`
	ToNodeID    string  `json:"to_node_id"`
	FloorID     string  `json:"floor_id"`
	ToFloorID   string  `json:"to_floor_id"`
	Kind        string  `json:"kind"`
	DistanceM   float64 `json:"distance_m"`
	Instruction string  `json:"instruction"`
}

// RouteResult contains the ordered path, steps, and summary metadata.
type RouteResult struct {
	BuildingID       string      `json:"building_id"`
	FromNodeID       string      `json:"from_node_id"`
	ToNodeID         string      `json:"to_node_id"`
	AccessibleOnly   bool        `json:"accessible_only"`
	Locale           string      `json:"locale"`
	NodeIDs          []string    `json:"node_ids"`
	Steps            []RouteStep `json:"steps"`
	FloorsTraversed  []string    `json:"floors_traversed"`
	TotalDistanceM   float64     `json:"total_distance_m"`
	EstimatedWalkSec int         `json:"estimated_walk_sec"`
}
