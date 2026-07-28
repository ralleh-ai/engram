package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Provider is the general embedding abstraction. Embed returns a fixed-size
// vector for the given text. Real implementations may fail (network error,
// non-2xx response, malformed payload); callers should treat errors as
// operational failures, not silently fall back to hash embeddings.
type Provider interface {
	Embed(text string) []float32
}

// ProviderCtx is implemented by embedding providers that support context
// propagation (timeouts/cancellation) for real network calls. HashProvider
// does not need this since it is pure/local.
type ProviderCtx interface {
	EmbedContext(ctx context.Context, text string) ([]float32, error)
}

// HTTPConfig configures an HTTP-backed embedding provider (Ollama or an
// OpenAI-compatible embeddings endpoint).
type HTTPConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	Timeout time.Duration
}

// OllamaProvider calls a local (or remote) Ollama server's /api/embeddings
// endpoint. See https://github.com/ollama/ollama/blob/main/docs/api.md#generate-embeddings.
type OllamaProvider struct {
	cfg    HTTPConfig
	client *http.Client
}

func NewOllamaProvider(cfg HTTPConfig) (*OllamaProvider, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("embedding.base_url is required for ollama provider")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("embedding.model is required for ollama provider")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	cfg.BaseURL = base
	return &OllamaProvider{cfg: cfg, client: &http.Client{Timeout: cfg.Timeout}}, nil
}

// IsHashFallback reports false: this is a real embedding provider.
func (p *OllamaProvider) IsHashFallback() bool { return false }

type ollamaEmbedRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
}

type ollamaEmbedResponse struct {
	Embedding []float32 `json:"embedding"`
}

func (p *OllamaProvider) EmbedContext(ctx context.Context, text string) ([]float32, error) {
	if p == nil {
		return nil, fmt.Errorf("ollama provider is not initialized")
	}
	body, err := json.Marshal(ollamaEmbedRequest{Model: p.cfg.Model, Prompt: text})
	if err != nil {
		return nil, fmt.Errorf("marshal ollama embed request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+"/api/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build ollama embed request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call ollama embeddings endpoint: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read ollama embed response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ollama embeddings endpoint returned status=%d body=%s", resp.StatusCode, truncate(string(raw), 500))
	}
	var parsed ollamaEmbedResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode ollama embed response: %w", err)
	}
	if len(parsed.Embedding) == 0 {
		return nil, fmt.Errorf("ollama embeddings endpoint returned an empty vector")
	}
	return parsed.Embedding, nil
}

// Embed implements the simple Provider interface used by index.Service. On
// error it returns nil; callers using the ProviderCtx path (preferred) get
// the actual error instead of a silent empty vector.
func (p *OllamaProvider) Embed(text string) []float32 {
	vec, err := p.EmbedContext(context.Background(), text)
	if err != nil {
		return nil
	}
	return vec
}

// OpenAICompatibleProvider calls an OpenAI-compatible /v1/embeddings
// endpoint (OpenAI itself, or any compatible local/hosted server).
type OpenAICompatibleProvider struct {
	cfg    HTTPConfig
	client *http.Client
}

func NewOpenAICompatibleProvider(cfg HTTPConfig) (*OpenAICompatibleProvider, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("embedding.base_url is required for openai_compatible provider")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("embedding.model is required for openai_compatible provider")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	cfg.BaseURL = base
	return &OpenAICompatibleProvider{cfg: cfg, client: &http.Client{Timeout: cfg.Timeout}}, nil
}

func (p *OpenAICompatibleProvider) IsHashFallback() bool { return false }

type openAIEmbedRequest struct {
	Model string `json:"model"`
	Input string `json:"input"`
}

type openAIEmbedResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

func (p *OpenAICompatibleProvider) EmbedContext(ctx context.Context, text string) ([]float32, error) {
	if p == nil {
		return nil, fmt.Errorf("openai_compatible provider is not initialized")
	}
	body, err := json.Marshal(openAIEmbedRequest{Model: p.cfg.Model, Input: text})
	if err != nil {
		return nil, fmt.Errorf("marshal openai embed request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build openai embed request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(p.cfg.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call openai-compatible embeddings endpoint: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read openai embed response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openai-compatible embeddings endpoint returned status=%d body=%s", resp.StatusCode, truncate(string(raw), 500))
	}
	var parsed openAIEmbedResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode openai embed response: %w", err)
	}
	if len(parsed.Data) == 0 || len(parsed.Data[0].Embedding) == 0 {
		return nil, fmt.Errorf("openai-compatible embeddings endpoint returned no embedding data")
	}
	return parsed.Data[0].Embedding, nil
}

func (p *OpenAICompatibleProvider) Embed(text string) []float32 {
	vec, err := p.EmbedContext(context.Background(), text)
	if err != nil {
		return nil
	}
	return vec
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// Config mirrors the `embedding` YAML/env config block used to select and
// construct a provider.
type Config struct {
	Provider string `yaml:"provider"` // "hash" | "ollama" | "openai_compatible"
	Model    string `yaml:"model"`
	BaseURL  string `yaml:"base_url"`
	APIKey   string `yaml:"api_key"`
}

// NewProvider selects and constructs an embedding provider from cfg. When
// cfg.Provider is empty or "hash", it returns the deterministic HashProvider
// (degraded offline fallback). Real providers ("ollama", "openai_compatible")
// require base_url and model to be set.
func NewProvider(cfg Config, vectorSize int) (Provider, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	switch provider {
	case "", "hash":
		return NewHashProvider(vectorSize), nil
	case "ollama":
		return NewOllamaProvider(HTTPConfig{BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, Model: cfg.Model})
	case "openai_compatible":
		return NewOpenAICompatibleProvider(HTTPConfig{BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, Model: cfg.Model})
	default:
		return nil, fmt.Errorf("embedding.provider is not supported: %q (expected hash|ollama|openai_compatible)", cfg.Provider)
	}
}
