// Package stock supports operator-selected stock media for the media library.
package stock

type Item struct {
	Provider string `json:"provider"`
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Author   string `json:"author"`
	Page     string `json:"page"`
	Preview  string `json:"preview"`
	URL      string `json:"-"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Token    string `json:"token"`
}

type Query struct {
	Provider    string `json:"provider"`
	Kind        string `json:"kind"`
	Orientation string `json:"orientation"`
	Query       string `json:"query"`
}
