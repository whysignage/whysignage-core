package api

type AICatalogProvider struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	AuthModes      []string `json:"auth_modes"`
	SupportsImg2Img bool    `json:"supports_img2img"`
	SupportsOAuth  bool     `json:"supports_oauth"`
	DefaultModel   string   `json:"default_model"`
	Models         []string `json:"models"`
	LegalBadge     string   `json:"legal_badge"`
	LegalNote      string   `json:"legal_note"`
	DocsURL        string   `json:"docs_url"`
}

type AICatalogAspect struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Orientation string `json:"orientation"` // landscape | portrait | square | ultrawide
}

type AICatalogStyle struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	PromptSuffix string `json:"prompt_suffix"`
}

type AICatalog struct {
	Providers []AICatalogProvider `json:"providers"`
	Aspects   []AICatalogAspect   `json:"aspects"`
	Styles    []AICatalogStyle    `json:"styles"`
}

func BuildAICatalog() AICatalog {
	return AICatalog{
		Providers: []AICatalogProvider{
			{
				ID:              "openai",
				Name:            "OpenAI (GPT Image / ChatGPT OAuth)",
				AuthModes:       []string{"api_key", "oauth2"},
				SupportsImg2Img: true,
				SupportsOAuth:   true,
				DefaultModel:    "gpt-image-1",
				Models:          []string{"gpt-image-1", "gpt-image-1-mini", "dall-e-3"},
				LegalBadge:      "API + Official Partner OAuth",
				LegalNote:       "Use an OpenAI Platform API key or official 'Sign in with ChatGPT' OAuth credentials. Consumer browser session cookies are prohibited by OpenAI Terms.",
				DocsURL:         "https://platform.openai.com/docs/guides/image-generation",
			},
			{
				ID:              "google_vertex",
				Name:            "Google Cloud Vertex AI (OAuth / Service Account)",
				AuthModes:       []string{"oauth2", "service_account"},
				SupportsImg2Img: true,
				SupportsOAuth:   true,
				DefaultModel:    "imagen-3.0-generate-002",
				Models:          []string{"imagen-3.0-generate-002", "gemini-2.5-flash-image"},
				LegalBadge:      "OAuth 2.0 Enterprise · Zero Training",
				LegalNote:       "Connects via official Google Cloud OAuth 2.0 PKCE or GCP Service Account JSON. Customer prompts & outputs are never used to train Google models.",
				DocsURL:         "https://cloud.google.com/vertex-ai/generative-ai/docs/image/overview",
			},
			{
				ID:              "google_gemini",
				Name:            "Google AI Studio (Gemini / Imagen API Key)",
				AuthModes:       []string{"api_key"},
				SupportsImg2Img: true,
				SupportsOAuth:   false,
				DefaultModel:    "gemini-2.5-flash-image",
				Models:          []string{"gemini-2.5-flash-image", "imagen-3.0-generate-002"},
				LegalBadge:      "Developer API Key Required",
				LegalNote:       "Google ToS keeps consumer Gemini Advanced subscriptions strictly inside Google apps; third-party apps must authenticate with an AI Studio API key or Vertex AI OAuth.",
				DocsURL:         "https://ai.google.dev/gemini-api/docs/image-generation",
			},
			{
				ID:              "azure_openai",
				Name:            "Microsoft Azure OpenAI",
				AuthModes:       []string{"api_key", "entra_oauth"},
				SupportsImg2Img: true,
				SupportsOAuth:   true,
				DefaultModel:    "gpt-image-1",
				Models:          []string{"gpt-image-1", "dall-e-3"},
				LegalBadge:      "Enterprise Contract · Entra ID",
				LegalNote:       "Uses your organization's existing Microsoft Azure billing via Deployment API key or Microsoft Entra ID OAuth 2.0 Client Credentials.",
				DocsURL:         "https://learn.microsoft.com/azure/ai-services/openai/",
			},
			{
				ID:              "ideogram",
				Name:            "Ideogram v3 (Typography & Posters)",
				AuthModes:       []string{"api_key"},
				SupportsImg2Img: true,
				SupportsOAuth:   false,
				DefaultModel:    "V_3",
				Models:          []string{"V_3", "V_3_TURBO"},
				LegalBadge:      "API Ufficiale · Top Typography",
				LegalNote:       "Official Ideogram v3 API (~$0.03–$0.09/img), optimized for legible promo headlines, menus and retail sale signs.",
				DocsURL:         "https://developer.ideogram.ai/",
			},
			{
				ID:              "bfl_flux",
				Name:            "Black Forest Labs (FLUX Pro / Kontext)",
				AuthModes:       []string{"api_key"},
				SupportsImg2Img: true,
				SupportsOAuth:   false,
				DefaultModel:    "flux-pro-1.1",
				Models:          []string{"flux-pro-1.1", "flux-kontext-pro", "flux-dev"},
				LegalBadge:      "Official Direct API",
				LegalNote:       "Direct pay-as-you-go commercial API from Black Forest Labs; supports reference image editing via flux-kontext-pro.",
				DocsURL:         "https://docs.bfl.ml/",
			},
			{
				ID:              "recraft",
				Name:            "Recraft v3 (Brand Visuals & Vector SVG)",
				AuthModes:       []string{"api_key"},
				SupportsImg2Img: true,
				SupportsOAuth:   false,
				DefaultModel:    "recraftv3",
				Models:          []string{"recraftv3", "recraft20b"},
				LegalBadge:      "Official Commercial API",
				LegalNote:       "Generates crisp digital signage visuals (~$0.04 raster, $0.08 crisp SVG vectors).",
				DocsURL:         "https://www.recraft.ai/docs",
			},
			{
				ID:              "stability",
				Name:            "Stability AI (Stable Image Ultra / Core)",
				AuthModes:       []string{"api_key"},
				SupportsImg2Img: true,
				SupportsOAuth:   false,
				DefaultModel:    "core",
				Models:          []string{"core", "ultra", "sd3.5-large"},
				LegalBadge:      "Official Commercial API",
				LegalNote:       "Direct Stability Platform API with Text-to-Image and Sketch/Control Image-to-Image.",
				DocsURL:         "https://platform.stability.ai/docs/api-reference",
			},
			{
				ID:              "openrouter",
				Name:            "OpenRouter (Unified Multi-Model Key)",
				AuthModes:       []string{"api_key"},
				SupportsImg2Img: true,
				SupportsOAuth:   false,
				DefaultModel:    "google/gemini-2.5-flash-image",
				Models:          []string{"google/gemini-2.5-flash-image", "openai/gpt-image-1"},
				LegalBadge:      "BYO Aggregator Key",
				LegalNote:       "Routes to multiple licensed image models under one unified corporate OpenRouter balance.",
				DocsURL:         "https://openrouter.ai/docs",
			},
			{
				ID:              "local_openai",
				Name:            "Self-Hosted Local AI (ComfyUI / A1111 / LiteLLM)",
				AuthModes:       []string{"local", "api_key"},
				SupportsImg2Img: true,
				SupportsOAuth:   false,
				DefaultModel:    "flux-local",
				Models:          []string{"flux-local", "sdxl-local"},
				LegalBadge:      "100% Free · On-Premise GPU",
				LegalNote:       "Zero cloud costs and full data privacy using any OpenAI-compatible local image server protected by SSRF netguard.",
				DocsURL:         "https://github.com/whysignage/whysignage-core/blob/main/docs/AI_STUDIO_STUDY.md",
			},
		},
		Aspects: []AICatalogAspect{
			{ID: "16:9", Label: "16:9 Full HD Landscape", Width: 1920, Height: 1080, Orientation: "landscape"},
			{ID: "9:16", Label: "9:16 Vertical Totem", Width: 1080, Height: 1920, Orientation: "portrait"},
			{ID: "1:1", Label: "1:1 Square Kiosk", Width: 1080, Height: 1080, Orientation: "square"},
			{ID: "4:3", Label: "4:3 Classic Menu Board", Width: 1440, Height: 1080, Orientation: "landscape"},
			{ID: "3:4", Label: "3:4 Retail Poster", Width: 1080, Height: 1440, Orientation: "portrait"},
			{ID: "21:9", Label: "21:9 Ultrawide Shelf", Width: 2560, Height: 1080, Orientation: "ultrawide"},
			{ID: "32:9", Label: "32:9 Ribbon / Videowall", Width: 3840, Height: 1080, Orientation: "ultrawide"},
		},
		Styles: []AICatalogStyle{
			{ID: "photorealistic", Name: "Editorial Photo", PromptSuffix: "commercial photography, sharp focus, studio lighting, clean composition tailored for large digital signage display"},
			{ID: "minimal_luxury", Name: "Minimal Luxury", PromptSuffix: "minimalist luxury aesthetic, refined neutral tones, generous negative space for text overlay, subtle architectural lighting"},
			{ID: "retail_promo", Name: "Retail High Contrast", PromptSuffix: "bold vibrant commercial banner background, clean center composition, crisp contrast, zero blurry clutter"},
			{ID: "gastronomy", Name: "Food & Hospitality", PromptSuffix: "appetizing editorial food styling, shallow depth of field, warm natural bistro light, 8k restaurant poster aesthetic"},
			{ID: "corporate_clean", Name: "Corporate Lobby", PromptSuffix: "modern architectural corporate aesthetic, sleek glass and deep navy surfaces, calm refined professional mood"},
			{ID: "flat_vector", Name: "Clean Vector Art", PromptSuffix: "flat modern vector illustration, bold geometric shapes, crisp smooth edges, corporate brand graphic design"},
			{ID: "neon_nightlife", Name: "Lounge & Nightlife", PromptSuffix: "moody atmospheric lounge lighting, subtle amber and cobalt accents, dark background friendly to OLED screens"},
			{ID: "architectural", Name: "Wayfinding & Real Estate", PromptSuffix: "architectural daylight visualization, clean lines, balanced perspective, natural stone and wood textures"},
		},
	}
}

func resolveAspectDimensions(ratio string) (string, int, int) {
	for _, a := range BuildAICatalog().Aspects {
		if a.ID == ratio {
			return a.ID, a.Width, a.Height
		}
	}
	return "16:9", 1920, 1080
}

func resolveStyleSuffix(styleID string) string {
	for _, st := range BuildAICatalog().Styles {
		if st.ID == styleID {
			return st.PromptSuffix
		}
	}
	return ""
}
