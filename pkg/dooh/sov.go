// Package dooh provides deterministic Share-of-Voice (SoV) loop compilation with
// competitor separation and VAST / OpenRTB programmatic DOOH backfill parsing.
package dooh

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

// CampaignSpec represents an active DOOH Share-of-Voice campaign eligible for loop compilation.
type CampaignSpec struct {
	ID                   string
	Name                 string
	AdvertiserID         string
	AdvertiserName       string
	Category             string
	SharePercent         int
	MediaIDs             []string
	SlotDurationMs       int64
	MaxImpressionsTotal  int64
	MaxImpressionsDaily  int64
	UsedImpressionsTotal int64
	UsedImpressionsDaily int64
	CPMRate              float64
	BudgetCap            float64
	MediaTypes           map[string]string
}

// SoVSlotReport summarizes achieved slots & percentage for a single campaign.
type SoVSlotReport struct {
	CampaignID     string  `json:"campaign_id"`
	CampaignName   string  `json:"campaign_name"`
	AdvertiserID   string  `json:"advertiser_id"`
	AdvertiserName string  `json:"advertiser_name,omitempty"`
	Category       string  `json:"category,omitempty"`
	TargetPercent  int     `json:"target_percent"`
	AllocatedSlots int     `json:"allocated_slots"`
	ActualPercent  float64 `json:"actual_percent"`
}

// SoVCompilationReport summarizes the deterministic output of CompileSoVLoop.
type SoVCompilationReport struct {
	TotalSlots            int             `json:"total_slots"`
	EditorialSlots        int             `json:"editorial_slots"`
	UnfilledBackfillSlots int             `json:"unfilled_backfill_slots"`
	AdjacencyViolations   int             `json:"adjacency_violations"`
	Campaigns             []SoVSlotReport `json:"campaigns"`
}

type activeCampaignState struct {
	spec          CampaignSpec
	targetSlots   int
	emittedSlots  int
	remainderFrac float64
	mediaIdx      int
}

// CompileSoVLoop deterministically allocates [totalSlots] playback slots proportionally
// to each campaign's SharePercent while spreading ads evenly and avoiding consecutive
// slots from the same AdvertiserID or non-empty Category (competitor separation).
func CompileSoVLoop(
	campaigns []CampaignSpec,
	editorial []protocol.PlaylistItemSpec,
	totalSlots int,
	defaultSlotDurationMs int64,
) ([]protocol.PlaylistItemSpec, SoVCompilationReport, error) {
	if totalSlots <= 0 {
		totalSlots = 20
	}
	if defaultSlotDurationMs <= 0 {
		defaultSlotDurationMs = 10000
	}

	eligible := make([]*activeCampaignState, 0, len(campaigns))
	sumPct := 0
	var baselineDur int64
	varyingDur := false
	for _, c := range campaigns {
		if c.SharePercent < 0 {
			return nil, SoVCompilationReport{}, fmt.Errorf("campaign %q has negative share_percent", c.Name)
		}
		if c.SharePercent == 0 || len(c.MediaIDs) == 0 {
			continue
		}
		if c.MaxImpressionsTotal > 0 && c.UsedImpressionsTotal >= c.MaxImpressionsTotal {
			continue
		}
		if c.MaxImpressionsDaily > 0 && c.UsedImpressionsDaily >= c.MaxImpressionsDaily {
			continue
		}
		if c.BudgetCap > 0 && c.CPMRate > 0 && (float64(c.UsedImpressionsTotal)/1000.0*c.CPMRate) >= c.BudgetCap {
			continue
		}
		sumPct += c.SharePercent
		effDur := c.SlotDurationMs
		if effDur <= 0 {
			effDur = defaultSlotDurationMs
		}
		if baselineDur == 0 {
			baselineDur = effDur
		} else if effDur != baselineDur {
			varyingDur = true
		}
		exact := float64(c.SharePercent*totalSlots) / 100.0
		base := int(math.Floor(exact))
		eligible = append(eligible, &activeCampaignState{
			spec:          c,
			targetSlots:   base,
			remainderFrac: exact - float64(base),
		})
	}
	if sumPct > 100 {
		return nil, SoVCompilationReport{}, fmt.Errorf("total campaign share_percent (%d%%) exceeds 100%%", sumPct)
	}

	desiredAdSlots := int(math.Round(float64(sumPct*totalSlots) / 100.0))
	if desiredAdSlots > totalSlots {
		desiredAdSlots = totalSlots
	}

	if varyingDur && len(eligible) > 0 && desiredAdSlots > 0 {
		// Weight slot counts by SharePercent / SlotDurationMs so loop time shares match SharePercent.
		type weighted struct {
			st     *activeCampaignState
			weight float64
		}
		ws := make([]weighted, len(eligible))
		totalW := 0.0
		for i, st := range eligible {
			effDur := st.spec.SlotDurationMs
			if effDur <= 0 {
				effDur = defaultSlotDurationMs
			}
			w := float64(st.spec.SharePercent) * float64(defaultSlotDurationMs) / float64(effDur)
			ws[i] = weighted{st: st, weight: w}
			totalW += w
		}
		if totalW > 0 {
			for _, entry := range ws {
				exact := float64(desiredAdSlots) * entry.weight / totalW
				base := int(math.Floor(exact))
				if base == 0 && entry.st.spec.SharePercent > 0 {
					base = 1
				}
				entry.st.targetSlots = base
				entry.st.remainderFrac = exact - float64(base)
			}
		}
	}

	totalAllocated := 0
	for _, st := range eligible {
		totalAllocated += st.targetSlots
	}
	// Hamilton largest-remainder slot allocation
	remNeeded := desiredAdSlots - totalAllocated
	if remNeeded > 0 && len(eligible) > 0 {
		byRem := make([]*activeCampaignState, len(eligible))
		copy(byRem, eligible)
		sort.SliceStable(byRem, func(i, j int) bool {
			if byRem[i].remainderFrac != byRem[j].remainderFrac {
				return byRem[i].remainderFrac > byRem[j].remainderFrac
			}
			return byRem[i].spec.ID < byRem[j].spec.ID
		})
		for i := 0; i < remNeeded && i < len(byRem); i++ {
			byRem[i].targetSlots++
		}
	}

	type slotEntry struct {
		kind     string // "campaign", "editorial", "backfill"
		campaign *activeCampaignState
		item     protocol.PlaylistItemSpec
	}

	resultSlots := make([]slotEntry, 0, totalSlots)
	lastAdv := ""
	lastCat := ""
	violations := 0
	editorialIdx := 0
	editorialRemaining := totalSlots - desiredAdSlots

	// Interleave campaigns & editorial using deficit scoring (smooth distribution + competitor separation)
	for slotIdx := 0; slotIdx < totalSlots; slotIdx++ {
		var bestCamp *activeCampaignState
		bestScore := -1e9
		bestViolates := true

		for _, st := range eligible {
			if st.emittedSlots >= st.targetSlots {
				continue
			}
			cat := strings.ToLower(strings.TrimSpace(st.spec.Category))
			adv := strings.ToLower(strings.TrimSpace(st.spec.AdvertiserID))
			violates := (adv != "" && adv == lastAdv) || (cat != "" && cat == lastCat)

			// Smooth spacing score: desired progress at slotIdx minus actual emitted ratio
			idealByNow := float64(slotIdx+1) * float64(st.targetSlots) / float64(totalSlots)
			score := idealByNow - float64(st.emittedSlots)

			if bestCamp == nil || (!violates && bestViolates) || (violates == bestViolates && score > bestScore) {
				bestCamp = st
				bestScore = score
				bestViolates = violates
			}
		}

		// Check if editorial slot has higher pressure than selected campaign (or when only violating ad left)
		edEmitted := 0
		for _, r := range resultSlots {
			if r.kind == "editorial" {
				edEmitted++
			}
		}
		edTargetTotal := totalSlots - desiredAdSlots
		edIdealByNow := float64(slotIdx+1) * float64(edTargetTotal) / float64(totalSlots)
		edScore := edIdealByNow - float64(edEmitted)

		useEditorial := false
		if editorialRemaining > 0 {
			if bestCamp == nil || bestViolates || edScore > bestScore {
				useEditorial = true
			}
		}

		if useEditorial {
			editorialRemaining--
			if len(editorial) > 0 {
				it := editorial[editorialIdx%len(editorial)]
				editorialIdx++
				if it.DurationMs <= 0 {
					it.DurationMs = defaultSlotDurationMs
				}
				it.Order = slotIdx
				resultSlots = append(resultSlots, slotEntry{kind: "editorial", item: it})
				lastAdv = ""
				lastCat = ""
				continue
			}
			// No editorial items -> open programmatic backfill slot
			resultSlots = append(resultSlots, slotEntry{kind: "backfill"})
			lastAdv = ""
			lastCat = ""
			continue
		}

		if bestCamp == nil {
			resultSlots = append(resultSlots, slotEntry{kind: "backfill"})
			lastAdv = ""
			lastCat = ""
			continue
		}

		if bestViolates {
			violations++
		}
		mediaID := bestCamp.spec.MediaIDs[bestCamp.mediaIdx%len(bestCamp.spec.MediaIDs)]
		bestCamp.mediaIdx++
		bestCamp.emittedSlots++
		dur := bestCamp.spec.SlotDurationMs
		if dur <= 0 {
			dur = defaultSlotDurationMs
		}
		itemType := "image"
		if bestCamp.spec.MediaTypes != nil {
			if t := strings.TrimSpace(bestCamp.spec.MediaTypes[mediaID]); t != "" {
				itemType = t
			}
		}
		item := protocol.PlaylistItemSpec{
			ID:         fmt.Sprintf("sov-%s-%d", bestCamp.spec.ID, slotIdx),
			MediaID:    mediaID,
			Type:       itemType,
			DurationMs: dur,
			Order:      slotIdx,
		}
		resultSlots = append(resultSlots, slotEntry{kind: "campaign", campaign: bestCamp, item: item})
		lastAdv = strings.ToLower(strings.TrimSpace(bestCamp.spec.AdvertiserID))
		lastCat = strings.ToLower(strings.TrimSpace(bestCamp.spec.Category))
	}

	// Enforce wrap-around competitor separation (last slot vs first slot).
	conflictsWith := func(a, b slotEntry) bool {
		if a.kind != "campaign" || b.kind != "campaign" || a.campaign == nil || b.campaign == nil {
			return false
		}
		advA := strings.ToLower(strings.TrimSpace(a.campaign.spec.AdvertiserID))
		advB := strings.ToLower(strings.TrimSpace(b.campaign.spec.AdvertiserID))
		catA := strings.ToLower(strings.TrimSpace(a.campaign.spec.Category))
		catB := strings.ToLower(strings.TrimSpace(b.campaign.spec.Category))
		return (advA != "" && advA == advB) || (catA != "" && catA == catB)
	}
	if n := len(resultSlots); n > 2 && conflictsWith(resultSlots[n-1], resultSlots[0]) {
		last := n - 1
		for k := 1; k < last; k++ {
			if !conflictsWith(resultSlots[k], resultSlots[0]) &&
				!conflictsWith(resultSlots[k], resultSlots[last-1]) &&
				!conflictsWith(resultSlots[last], resultSlots[k-1]) &&
				!conflictsWith(resultSlots[last], resultSlots[k+1]) {
				resultSlots[last], resultSlots[k] = resultSlots[k], resultSlots[last]
				break
			}
		}
		// Recount adjacency + wrap-around violations after swap.
		violations = 0
		for i := 0; i < n; i++ {
			next := (i + 1) % n
			if conflictsWith(resultSlots[i], resultSlots[next]) {
				violations++
			}
		}
	}

	items := make([]protocol.PlaylistItemSpec, 0, len(resultSlots))
	report := SoVCompilationReport{
		TotalSlots:          totalSlots,
		AdjacencyViolations: violations,
		Campaigns:           make([]SoVSlotReport, 0, len(eligible)),
	}
	orderIdx := 0
	for _, s := range resultSlots {
		if s.kind == "backfill" {
			report.UnfilledBackfillSlots++
			continue
		}
		if s.kind == "editorial" {
			report.EditorialSlots++
		}
		s.item.Order = orderIdx
		orderIdx++
		items = append(items, s.item)
	}
	for _, st := range eligible {
		pct := 0.0
		if totalSlots > 0 {
			pct = math.Round((float64(st.emittedSlots)*100.0/float64(totalSlots))*10) / 10
		}
		report.Campaigns = append(report.Campaigns, SoVSlotReport{
			CampaignID:     st.spec.ID,
			CampaignName:   st.spec.Name,
			AdvertiserID:   st.spec.AdvertiserID,
			AdvertiserName: st.spec.AdvertiserName,
			Category:       st.spec.Category,
			TargetPercent:  st.spec.SharePercent,
			AllocatedSlots: st.emittedSlots,
			ActualPercent:  pct,
		})
	}
	if len(items) == 0 && len(eligible) == 0 && len(editorial) == 0 {
		return nil, report, errors.New("no campaigns or editorial items available to compile")
	}
	return items, report, nil
}

// InterleaveBackfillSlots distributes programmatic backfill slots evenly throughout an already-compiled
// SoV playlist rather than clustering them all at the end of the loop.
func InterleaveBackfillSlots(
	items []protocol.PlaylistItemSpec,
	unfilled int,
	backfill []protocol.PlaylistItemSpec,
) []protocol.PlaylistItemSpec {
	if unfilled <= 0 || len(backfill) == 0 {
		return items
	}
	total := len(items) + unfilled
	out := make([]protocol.PlaylistItemSpec, 0, total)
	itemIdx := 0
	fillEmitted := 0
	for pos := 0; pos < total; pos++ {
		idealFill := float64(pos+1) * float64(unfilled) / float64(total)
		if fillEmitted < unfilled && (itemIdx >= len(items) || idealFill-float64(fillEmitted) >= 0.5) {
			pa := backfill[fillEmitted%len(backfill)]
			pa.ID = fmt.Sprintf("backfill-%s-%d", pa.MediaID, pos)
			pa.Order = len(out)
			out = append(out, pa)
			fillEmitted++
		} else if itemIdx < len(items) {
			it := items[itemIdx]
			it.Order = len(out)
			out = append(out, it)
			itemIdx++
		}
	}
	return out
}
