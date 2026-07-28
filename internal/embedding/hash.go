package embedding

import (
	"hash/fnv"
	"math"
	"regexp"
	"strings"
)

const HashVectorSize = 256

var tokenRE = regexp.MustCompile(`[a-z0-9_]+`)

// HashProvider is a deterministic bag-of-words hashing embedder. It is NOT a
// semantic embedding model: it has no notion of meaning, synonymy, or context
// beyond raw token identity/hashing. It exists as an offline/degraded fallback
// when no real embedding model (e.g. via Qdrant/pgvector-backed semantic
// providers) is configured. Nothing in this codebase should label
// HashProvider results as "semantic" search.
type HashProvider struct {
	Size int
}

func NewHashProvider(size int) HashProvider {
	if size <= 0 {
		size = HashVectorSize
	}
	return HashProvider{Size: size}
}

// IsHashFallback reports that this embedder is the degraded hash-based
// fallback rather than a real semantic embedding model. Used by callers to
// decide retrieval_source labeling and startup/health warnings.
func (p HashProvider) IsHashFallback() bool { return true }

func (p HashProvider) Embed(text string) []float32 {
	size := p.Size
	if size <= 0 {
		size = HashVectorSize
	}
	vec := make([]float32, size)
	tokens := tokenRE.FindAllString(strings.ToLower(text), -1)
	for _, token := range tokens {
		idx := hashToken(token) % uint64(size)
		vec[idx] += 1
	}
	normalize(vec)
	return vec
}

func hashToken(token string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(token))
	return h.Sum64()
}

func normalize(vec []float32) {
	var sum float64
	for _, v := range vec {
		sum += float64(v * v)
	}
	if sum == 0 {
		return
	}
	norm := float32(math.Sqrt(sum))
	for i := range vec {
		vec[i] /= norm
	}
}
