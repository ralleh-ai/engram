package embedding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOllamaProviderEmbedContext(t *testing.T) {
	var gotPath string
	var gotBody ollamaEmbedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ollamaEmbedResponse{Embedding: []float32{0.1, 0.2, 0.3}})
	}))
	defer srv.Close()

	provider, err := NewOllamaProvider(HTTPConfig{BaseURL: srv.URL, Model: "nomic-embed-text", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("NewOllamaProvider: %v", err)
	}
	if provider.IsHashFallback() {
		t.Fatalf("expected IsHashFallback=false for OllamaProvider")
	}

	vec, err := provider.EmbedContext(context.Background(), "hello world")
	if err != nil {
		t.Fatalf("EmbedContext: %v", err)
	}
	if len(vec) != 3 {
		t.Fatalf("unexpected vector length: %d", len(vec))
	}
	if gotPath != "/api/embeddings" {
		t.Fatalf("unexpected request path: %s", gotPath)
	}
	if gotBody.Model != "nomic-embed-text" || gotBody.Prompt != "hello world" {
		t.Fatalf("unexpected request body: %+v", gotBody)
	}
}

func TestOllamaProviderEmbedContextErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()

	provider, err := NewOllamaProvider(HTTPConfig{BaseURL: srv.URL, Model: "nomic-embed-text"})
	if err != nil {
		t.Fatalf("NewOllamaProvider: %v", err)
	}
	if _, err := provider.EmbedContext(context.Background(), "hello"); err == nil {
		t.Fatalf("expected error on 500 response")
	}
}

func TestOllamaProviderEmbedContextEmptyVector(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ollamaEmbedResponse{Embedding: nil})
	}))
	defer srv.Close()

	provider, err := NewOllamaProvider(HTTPConfig{BaseURL: srv.URL, Model: "nomic-embed-text"})
	if err != nil {
		t.Fatalf("NewOllamaProvider: %v", err)
	}
	if _, err := provider.EmbedContext(context.Background(), "hello"); err == nil {
		t.Fatalf("expected error on empty embedding vector")
	}
}

func TestNewOllamaProviderMisconfiguration(t *testing.T) {
	if _, err := NewOllamaProvider(HTTPConfig{Model: "nomic-embed-text"}); err == nil {
		t.Fatalf("expected error when base_url is missing")
	}
	if _, err := NewOllamaProvider(HTTPConfig{BaseURL: "http://localhost:11434"}); err == nil {
		t.Fatalf("expected error when model is missing")
	}
}

func TestOpenAICompatibleProviderEmbedContext(t *testing.T) {
	var gotAuth string
	var gotBody openAIEmbedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(openAIEmbedResponse{Data: []struct {
			Embedding []float32 `json:"embedding"`
		}{{Embedding: []float32{0.4, 0.5}}}})
	}))
	defer srv.Close()

	provider, err := NewOpenAICompatibleProvider(HTTPConfig{BaseURL: srv.URL, APIKey: "secret-key", Model: "text-embedding-3-small"})
	if err != nil {
		t.Fatalf("NewOpenAICompatibleProvider: %v", err)
	}
	if provider.IsHashFallback() {
		t.Fatalf("expected IsHashFallback=false for OpenAICompatibleProvider")
	}

	vec, err := provider.EmbedContext(context.Background(), "hello world")
	if err != nil {
		t.Fatalf("EmbedContext: %v", err)
	}
	if len(vec) != 2 {
		t.Fatalf("unexpected vector length: %d", len(vec))
	}
	if gotAuth != "Bearer secret-key" {
		t.Fatalf("unexpected Authorization header: %q", gotAuth)
	}
	if gotBody.Model != "text-embedding-3-small" || gotBody.Input != "hello world" {
		t.Fatalf("unexpected request body: %+v", gotBody)
	}
}

func TestOpenAICompatibleProviderEmbedContextNoAPIKey(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(openAIEmbedResponse{Data: []struct {
			Embedding []float32 `json:"embedding"`
		}{{Embedding: []float32{0.1}}}})
	}))
	defer srv.Close()

	provider, err := NewOpenAICompatibleProvider(HTTPConfig{BaseURL: srv.URL, Model: "text-embedding-3-small"})
	if err != nil {
		t.Fatalf("NewOpenAICompatibleProvider: %v", err)
	}
	if _, err := provider.EmbedContext(context.Background(), "hello"); err != nil {
		t.Fatalf("EmbedContext: %v", err)
	}
	if gotAuth != "" {
		t.Fatalf("expected no Authorization header without api_key, got %q", gotAuth)
	}
}

func TestOpenAICompatibleProviderEmbedContextErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("unauthorized"))
	}))
	defer srv.Close()

	provider, err := NewOpenAICompatibleProvider(HTTPConfig{BaseURL: srv.URL, Model: "text-embedding-3-small"})
	if err != nil {
		t.Fatalf("NewOpenAICompatibleProvider: %v", err)
	}
	if _, err := provider.EmbedContext(context.Background(), "hello"); err == nil {
		t.Fatalf("expected error on 401 response")
	}
}

func TestNewOpenAICompatibleProviderMisconfiguration(t *testing.T) {
	if _, err := NewOpenAICompatibleProvider(HTTPConfig{Model: "text-embedding-3-small"}); err == nil {
		t.Fatalf("expected error when base_url is missing")
	}
	if _, err := NewOpenAICompatibleProvider(HTTPConfig{BaseURL: "http://localhost:1234"}); err == nil {
		t.Fatalf("expected error when model is missing")
	}
}

func TestNewProviderSelectsHashByDefault(t *testing.T) {
	provider, err := NewProvider(Config{}, HashVectorSize)
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	detector, ok := provider.(interface{ IsHashFallback() bool })
	if !ok || !detector.IsHashFallback() {
		t.Fatalf("expected default provider to be the hash fallback")
	}

	provider, err = NewProvider(Config{Provider: "hash"}, HashVectorSize)
	if err != nil {
		t.Fatalf("NewProvider(hash): %v", err)
	}
	if detector, ok := provider.(interface{ IsHashFallback() bool }); !ok || !detector.IsHashFallback() {
		t.Fatalf("expected explicit hash provider to be the hash fallback")
	}
}

func TestNewProviderOllama(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ollamaEmbedResponse{Embedding: []float32{1, 2, 3}})
	}))
	defer srv.Close()

	provider, err := NewProvider(Config{Provider: "ollama", BaseURL: srv.URL, Model: "nomic-embed-text"}, HashVectorSize)
	if err != nil {
		t.Fatalf("NewProvider(ollama): %v", err)
	}
	if _, ok := provider.(*OllamaProvider); !ok {
		t.Fatalf("expected *OllamaProvider, got %T", provider)
	}
}

func TestNewProviderOpenAICompatible(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(openAIEmbedResponse{Data: []struct {
			Embedding []float32 `json:"embedding"`
		}{{Embedding: []float32{1}}}})
	}))
	defer srv.Close()

	provider, err := NewProvider(Config{Provider: "openai_compatible", BaseURL: srv.URL, Model: "text-embedding-3-small"}, HashVectorSize)
	if err != nil {
		t.Fatalf("NewProvider(openai_compatible): %v", err)
	}
	if _, ok := provider.(*OpenAICompatibleProvider); !ok {
		t.Fatalf("expected *OpenAICompatibleProvider, got %T", provider)
	}
}

func TestNewProviderUnknown(t *testing.T) {
	if _, err := NewProvider(Config{Provider: "not-a-real-provider"}, HashVectorSize); err == nil {
		t.Fatalf("expected error for unknown provider")
	} else if !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestNewProviderMisconfigurationIsFatalStyleError(t *testing.T) {
	if _, err := NewProvider(Config{Provider: "ollama"}, HashVectorSize); err == nil {
		t.Fatalf("expected error when ollama provider has no base_url/model")
	}
	if _, err := NewProvider(Config{Provider: "openai_compatible", BaseURL: "http://localhost:1234"}, HashVectorSize); err == nil {
		t.Fatalf("expected error when openai_compatible provider has no model")
	}
}
