package api

import (
	"context"
	"errors"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

// workspaceItemAllowed validates all embedded references before consigning
// player-visible content, independently of authorization of the outer object.
func (s *Server) workspaceItemAllowed(ctx context.Context, workspaceID string, item protocol.PlaylistItemSpec) bool {
	if item.DataSourceID != "" {
		v, err := s.repo.GetDataBoundSource(ctx, item.DataSourceID)
		if !errors.Is(err, db.ErrNotFound) && (err != nil || v.WorkspaceID != workspaceID) {
			return false
		}
	}
	if item.MediaID != "" {
		v, err := s.repo.GetMediaAsset(ctx, item.MediaID)
		if !errors.Is(err, db.ErrNotFound) && (err != nil || v.WorkspaceID != workspaceID) {
			return false
		}
	}
	if item.WayfinderBuildingID != "" {
		v, err := s.repo.GetWayfinderBuilding(ctx, item.WayfinderBuildingID)
		if !errors.Is(err, db.ErrNotFound) && (err != nil || v.WorkspaceID != workspaceID) {
			return false
		}
	}
	return true
}

func (s *Server) workspaceTemplateAllowed(ctx context.Context, workspaceID, id string) bool {
	if id == "" {
		return true
	}
	v, err := s.repo.GetTemplate(ctx, id)
	return err == nil && v.WorkspaceID == workspaceID
}

func (s *Server) workspacePlaylistAllowed(ctx context.Context, workspaceID, id string) bool {
	if id == "" {
		return true
	}
	v, err := s.repo.GetPlaylist(ctx, id)
	return err == nil && v.WorkspaceID == workspaceID
}

func (s *Server) workspaceZonesAllowed(ctx context.Context, workspaceID string, zones []protocol.ZoneSpec) bool {
	for _, z := range zones {
		if !s.workspacePlaylistAllowed(ctx, workspaceID, z.PlaylistID) ||
			!s.workspaceTemplateAllowed(ctx, workspaceID, z.ReturnTemplateID) ||
			(z.FixedItem != nil && !s.workspaceItemAllowed(ctx, workspaceID, *z.FixedItem)) {
			return false
		}
	}
	return true
}
