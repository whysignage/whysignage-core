package workers

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/dooh"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func extForDOOHMime(mime string) string {
	switch strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0])) {
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".bin"
	}
}

// BackfillFetchResult summarizes a VAST / OpenRTB programmatic fill saved to CAS.
type BackfillFetchResult struct {
	Creative *dooh.VASTCreative
	Bid      *dooh.OpenRTBBid
	Asset    *db.MediaAsset
}

// FetchAndStoreDOOHBackfill queries a configured VAST or OpenRTB source, enforces MinCPM,
// downloads & validates the creative into CAS, fires any OpenRTB NURL win notice, and saves MediaAsset.
func FetchAndStoreDOOHBackfill(
	ctx context.Context,
	repo *db.Repository,
	cas storage.CASStore,
	client *http.Client,
	src db.DOOHBackfillSource,
	strictMagicBytes bool,
) (*BackfillFetchResult, error) {
	if cas == nil {
		return nil, fmt.Errorf("CAS store not configured")
	}
	if err := netguard.ValidateURL(src.EndpointURL, netguard.AllowPrivateURLs()); err != nil {
		_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, time.Now().UTC().Format(time.RFC3339), "blocked endpoint_url: "+err.Error())
		return nil, err
	}
	if client == nil {
		timeout := time.Duration(max(500, src.TimeoutMs)) * time.Millisecond
		client = netguard.NewHTTPClient(timeout, netguard.AllowPrivateURLs())
	}

	var creative *dooh.VASTCreative
	var bid *dooh.OpenRTBBid

	if strings.EqualFold(src.Protocol, "openrtb") {
		payload := dooh.BuildOpenRTBRequest("req-"+src.ID, src.PublisherID, "fleet", 1920, 1080, src.MinCPM)
		req, rErr := http.NewRequestWithContext(ctx, http.MethodPost, src.EndpointURL, bytes.NewReader(payload))
		if rErr != nil {
			return nil, rErr
		}
		req.Header.Set("Content-Type", "application/json")
		resp, dErr := client.Do(req)
		if dErr != nil {
			_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, time.Now().UTC().Format(time.RFC3339), dErr.Error())
			return nil, dErr
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			errMsg := fmt.Sprintf("openrtb HTTP %d", resp.StatusCode)
			_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, time.Now().UTC().Format(time.RFC3339), errMsg)
			return nil, fmt.Errorf("%s", errMsg)
		}
		parsedBid, pErr := dooh.ParseOpenRTBResponse(body)
		if pErr != nil {
			_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, time.Now().UTC().Format(time.RFC3339), pErr.Error())
			return nil, pErr
		}
		if src.MinCPM > 0 && parsedBid.PriceCPM < src.MinCPM {
			errMsg := fmt.Sprintf("openrtb bid CPM %.2f below min_cpm %.2f", parsedBid.PriceCPM, src.MinCPM)
			_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, time.Now().UTC().Format(time.RFC3339), errMsg)
			return nil, fmt.Errorf("%s", errMsg)
		}
		bid = parsedBid
		creative = parsedBid.Creative
	} else {
		parsedCr, pErr := dooh.FetchAndParseVAST(ctx, client, src.EndpointURL, 3)
		if pErr != nil {
			_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, time.Now().UTC().Format(time.RFC3339), pErr.Error())
			return nil, pErr
		}
		creative = parsedCr
	}

	if err := netguard.ValidateURL(creative.MediaURL, netguard.AllowPrivateURLs()); err != nil {
		_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, time.Now().UTC().Format(time.RFC3339), "blocked creative media_url: "+err.Error())
		return nil, err
	}
	mediaReq, err := http.NewRequestWithContext(ctx, http.MethodGet, creative.MediaURL, nil)
	if err != nil {
		return nil, err
	}
	mediaResp, err := client.Do(mediaReq)
	if err != nil {
		_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, time.Now().UTC().Format(time.RFC3339), err.Error())
		return nil, err
	}
	defer mediaResp.Body.Close()
	if mediaResp.StatusCode < 200 || mediaResp.StatusCode >= 300 {
		errMsg := fmt.Sprintf("creative download HTTP %d", mediaResp.StatusCode)
		_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, time.Now().UTC().Format(time.RFC3339), errMsg)
		return nil, fmt.Errorf("%s", errMsg)
	}
	creativeBytes, err := io.ReadAll(io.LimitReader(mediaResp.Body, 25<<20))
	if err != nil {
		return nil, err
	}

	mime := creative.MimeType
	if ct := strings.TrimSpace(strings.Split(mediaResp.Header.Get("Content-Type"), ";")[0]); ct != "" && ct != "application/octet-stream" {
		mime = ct
	}
	if strictMagicBytes {
		if detected, vErr := dooh.ValidateCreativeBytes(creativeBytes, mime); vErr != nil {
			_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, time.Now().UTC().Format(time.RFC3339), vErr.Error())
			return nil, vErr
		} else if detected != "" {
			mime = detected
		}
	}

	meta, err := cas.Put(ctx, bytes.NewReader(creativeBytes))
	if err != nil {
		return nil, err
	}

	var nurl string
	if bid != nil && strings.TrimSpace(bid.NURL) != "" {
		nurl = strings.TrimSpace(bid.NURL)
	}
	var asset *db.MediaAsset
	if existingAssets, lErr := repo.ListMediaAssets(ctx, src.WorkspaceID); lErr == nil {
		for i := range existingAssets {
			m := existingAssets[i]
			if m.ArchivedAt == "" && strings.EqualFold(m.SHA256Hash, meta.SHA256) && m.SourceAssetID == src.ID {
				cp := m
				asset = &cp
				break
			}
		}
	}
	if asset == nil {
		asset = &db.MediaAsset{
			WorkspaceID:    src.WorkspaceID,
			Filename:       "dooh-" + src.ID + "-" + meta.SHA256[:8] + extForDOOHMime(mime),
			MimeType:       mime,
			SizeBytes:      meta.SizeBytes,
			DurationMs:     creative.DurationMs,
			SHA256Hash:     meta.SHA256,
			Tags:           []string{"dooh", "programmatic", src.Name},
			SourceAssetID:  src.ID,
			ImpressionURLs: creative.ImpressionURLs,
			NURL:           nurl,
		}
		if err := repo.CreateMediaAsset(ctx, asset); err != nil {
			return nil, err
		}
	}
	_ = repo.ClearPurgedMediaHash(ctx, src.WorkspaceID, meta.SHA256)
	nowStr := time.Now().UTC().Format(time.RFC3339)
	_ = repo.UpdateDOOHBackfillStatus(ctx, src.ID, nowStr, "")

	if nurl != "" && netguard.ValidateURL(nurl, netguard.AllowPrivateURLs()) == nil {
		go func(winURL string) {
			wCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			nClient := netguard.NewHTTPClient(4*time.Second, netguard.AllowPrivateURLs())
			if req, err := http.NewRequestWithContext(wCtx, http.MethodGet, winURL, nil); err == nil {
				if resp, err := nClient.Do(req); err == nil {
					_ = resp.Body.Close()
				}
			}
		}(nurl)
	}

	return &BackfillFetchResult{Creative: creative, Bid: bid, Asset: asset}, nil
}

// ProcessDOOHBackfillAll periodically refreshes due programmatic backfill sources across all workspaces.
func (s *Scheduler) ProcessDOOHBackfillAll(ctx context.Context) int {
	if s.cas == nil {
		return 0
	}
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return 0
	}
	s.mu.Lock()
	client := s.httpClient
	s.mu.Unlock()

	now := time.Now().UTC()
	fetched := 0
	for _, t := range tenants {
		sources, err := s.repo.ListDOOHBackfillSources(ctx, t.ID)
		if err != nil {
			continue
		}
		for _, src := range sources {
			if !src.Enabled {
				continue
			}
			if src.LastFillAt != "" {
				if lastT, err := time.Parse(time.RFC3339, src.LastFillAt); err == nil && now.Sub(lastT) < 15*time.Minute {
					continue
				}
			}
			if _, fErr := FetchAndStoreDOOHBackfill(ctx, s.repo, s.cas, client, src, true); fErr == nil {
				fetched++
			}
		}
	}
	return fetched
}
