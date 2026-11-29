package dooh

import (
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func TestCompileSoVLoopAndCompetitorSeparation(t *testing.T) {
	campaigns := []CampaignSpec{
		{
			ID:           "camp-coke",
			Name:         "Cola Zero",
			AdvertiserID: "adv-cola",
			Category:     "beverage",
			SharePercent: 30,
			MediaIDs:     []string{"m-cola-1"},
		},
		{
			ID:           "camp-pepsi",
			Name:         "Fresh Soda",
			AdvertiserID: "adv-soda",
			Category:     "beverage",
			SharePercent: 20,
			MediaIDs:     []string{"m-soda-1"},
		},
		{
			ID:           "camp-shoes",
			Name:         "RunFast",
			AdvertiserID: "adv-shoes",
			Category:     "retail",
			SharePercent: 20,
			MediaIDs:     []string{"m-shoes-1"},
		},
	}
	editorial := []protocol.PlaylistItemSpec{
		{ID: "ed-1", MediaID: "m-ed-1", Type: "image", DurationMs: 10000},
	}

	items, report, err := CompileSoVLoop(campaigns, editorial, 10, 10000)
	if err != nil {
		t.Fatalf("CompileSoVLoop: %v", err)
	}
	if len(items) != 10 {
		t.Fatalf("expected 10 compiled slots, got %d", len(items))
	}
	if report.EditorialSlots != 3 || report.AdjacencyViolations != 0 {
		t.Fatalf("expected 3 editorial slots and 0 adjacency violations, got %+v", report)
	}
	if report.Campaigns[0].AllocatedSlots != 3 || report.Campaigns[1].AllocatedSlots != 2 || report.Campaigns[2].AllocatedSlots != 2 {
		t.Fatalf("unexpected slot breakdown: %+v", report.Campaigns)
	}
	for i := 1; i < len(items); i++ {
		if items[i].MediaID == "m-cola-1" && items[i-1].MediaID == "m-soda-1" {
			t.Fatalf("competitor beverage ads placed back-to-back at slots %d,%d", i-1, i)
		}
		if items[i].MediaID == "m-soda-1" && items[i-1].MediaID == "m-cola-1" {
			t.Fatalf("competitor beverage ads placed back-to-back at slots %d,%d", i-1, i)
		}
	}
}

func TestCompileSoVLoopRejectsOverAllocation(t *testing.T) {
	_, _, err := CompileSoVLoop([]CampaignSpec{
		{ID: "a", Name: "A", AdvertiserID: "1", SharePercent: 60, MediaIDs: []string{"m1"}},
		{ID: "b", Name: "B", AdvertiserID: "2", SharePercent: 50, MediaIDs: []string{"m2"}},
	}, nil, 10, 10000)
	if err == nil {
		t.Fatal("expected error when sum(share_percent) > 100")
	}
}

func TestParseVASTAndOpenRTB(t *testing.T) {
	vastXML := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<VAST version="3.0">
  <Ad id="ad-1">
    <InLine>
      <AdSystem>WhyAd</AdSystem>
      <Impression>https://ssp.local/imp?id=1</Impression>
      <Creatives>
        <Creative>
          <Linear>
            <Duration>00:00:15</Duration>
            <MediaFiles>
              <MediaFile delivery="progressive" type="video/mp4" width="1920" height="1080">https://cdn.local/spot.mp4</MediaFile>
            </MediaFiles>
          </Linear>
        </Creative>
      </Creatives>
    </InLine>
  </Ad>
</VAST>`)
	cr, err := ParseVASTCreative(vastXML)
	if err != nil {
		t.Fatalf("ParseVASTCreative: %v", err)
	}
	if cr.MediaURL != "https://cdn.local/spot.mp4" || cr.DurationMs != 15000 || len(cr.ImpressionURLs) != 1 {
		t.Fatalf("unexpected VAST creative: %+v", cr)
	}

	rtbJSON := []byte(`{"id":"req-1","seatbid":[{"bid":[{"id":"b1","price":4.5,"crid":"cr-9","iurl":"https://cdn.local/banner.jpg"}]}]}`)
	bid, err := ParseOpenRTBResponse(rtbJSON)
	if err != nil {
		t.Fatalf("ParseOpenRTBResponse: %v", err)
	}
	if bid.PriceCPM != 4.5 || bid.Creative == nil || bid.Creative.MediaURL != "https://cdn.local/banner.jpg" {
		t.Fatalf("unexpected OpenRTB bid: %+v", bid)
	}
}
