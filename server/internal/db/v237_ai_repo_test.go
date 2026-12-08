package db

import (
	"context"
	"testing"
	"time"
)

func TestV237AIStudioRepositoryLifecycle(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer d.Close()

	repo := NewRepository(d)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("workspace: %v", err)
	}

	conn := &AIProviderConnection{
		WorkspaceID:  ws.ID,
		Name:         "Company OpenAI Studio",
		ProviderType: "openai",
		AuthMode:     "api_key",
		APIKeyEnc:    "encrypted-blob-1",
		DefaultModel: "gpt-image-1",
		DailyLimit:   50,
		Enabled:      true,
		IsDefault:    true,
	}
	if err := repo.CreateAIProviderConnection(ctx, conn); err != nil {
		t.Fatalf("create ai connection: %v", err)
	}
	if !conn.HasAPIKey {
		t.Fatalf("expected HasAPIKey=true")
	}

	list, err := repo.ListAIProviderConnections(ctx, ws.ID)
	if err != nil || len(list) != 1 || list[0].ID != conn.ID {
		t.Fatalf("unexpected connections: %+v err=%v", list, err)
	}

	st := &AIOAuthState{
		State:        "state-pkce-1",
		WorkspaceID:  ws.ID,
		ConnectionID: conn.ID,
		CodeVerifier: "verifier-xyz",
		RedirectURI:  "http://localhost/api/v1/ai/oauth/callback",
		ExpiresAt:    time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339),
	}
	if err := repo.SaveAIOAuthState(ctx, st); err != nil {
		t.Fatalf("save oauth state: %v", err)
	}
	consumed, err := repo.ConsumeAIOAuthState(ctx, st.State)
	if err != nil || consumed.CodeVerifier != "verifier-xyz" {
		t.Fatalf("consume oauth state: %+v err=%v", consumed, err)
	}
	if _, err := repo.ConsumeAIOAuthState(ctx, st.State); err == nil {
		t.Fatalf("expected second consume of single-use oauth state to fail")
	}

	gen := &AIGeneration{
		WorkspaceID:    ws.ID,
		ConnectionID:   conn.ID,
		ProviderType:   "openai",
		Model:          "gpt-image-1",
		Mode:           "text2img",
		Prompt:         "Modern minimalist restaurant promo poster",
		AspectRatio:    "16:9",
		TargetWidth:    1920,
		TargetHeight:   1080,
		FitExactCanvas: true,
		OutputSHA256:   "deadbeef",
		OutputMimeType: "image/png",
		OutputBytes:    2048,
		Status:         "completed",
	}
	if err := repo.CreateAIGeneration(ctx, gen); err != nil {
		t.Fatalf("create generation: %v", err)
	}
	cnt, err := repo.CountAIGenerationsSince(ctx, conn.ID, time.Now().UTC().Add(-time.Hour).Format(time.RFC3339))
	if err != nil || cnt != 1 {
		t.Fatalf("expected count 1, got %d err=%v", cnt, err)
	}
}
