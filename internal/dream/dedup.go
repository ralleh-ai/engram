package dream

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
)

// consolidationFlagWriter is implemented by stores that can persist
// review-only dedup/contradiction flags produced during a dream cycle.
// Flags are additive/idempotent (upsert on the canonical pair key) and
// never cause deletion or mutation of the underlying memory objects.
type consolidationFlagWriter interface {
	UpsertConsolidationFlag(ctx context.Context, flag models.ConsolidationFlag) error
}

// dedupMinTokens is the minimum number of normalized content tokens a
// memory object must have before it is considered for similarity/
// contradiction comparison. Very short content produces unreliable
// Jaccard scores (e.g. two 2-word memories can trivially hit 1.0 overlap
// without actually being duplicates), so such objects are skipped.
const dedupMinTokens = 3

// duplicateSimilarityThreshold is the minimum Jaccard token-overlap score
// (0..1) for a same-type/same-scope pair to be flagged as a likely
// duplicate. This is a coarse lexical heuristic, not semantic similarity;
// see detectDuplicatesAndContradictions doc comment for limitations.
const duplicateSimilarityThreshold = 0.6

// contradictionOverlapThreshold is the minimum shared-subject-term Jaccard
// overlap for a same-type pair to be considered "about the same subject"
// for contradiction analysis.
const contradictionOverlapThreshold = 0.35

// negationMarkers is a small, English-only set of tokens whose presence in
// one memory but not a highly-overlapping other memory is treated as weak
// evidence of a negated/contradicting claim. This is intentionally crude:
// it has no real natural-language understanding of negation scope, no
// support for other languages, and cannot detect contradictions expressed
// without an explicit negation word (e.g. "the API is fast" vs "the API is
// slow" will NOT be caught by negation markers alone -- see the divergent
// non-shared-term signal below for that partial mitigation).
var negationMarkers = map[string]bool{
	"not": true, "no": true, "never": true, "isn't": true, "wasn't": true,
	"aren't": true, "weren't": true, "won't": true, "cannot": true,
	"can't": true, "doesn't": true, "didn't": true, "don't": true,
	"false": true, "incorrect": true, "wrong": true, "reverted": true,
	"deprecated": true, "outdated": true, "superseded": true,
}

// detectDuplicatesAndContradictions scans accepted memory objects (already
// filtered to non-derived types by the caller) and returns candidate
// consolidation flags.
//
// Duplicate detection method (v1, deliberately simple):
//   - Same normalized `type` AND same normalized `scope`.
//   - Content is lowercased, tokenized on whitespace/punctuation, and
//     compared via Jaccard similarity of the token sets (|A∩B| / |A∪B|).
//   - This is bag-of-words lexical overlap, NOT semantic similarity: it
//     has no notion of synonymy, paraphrase, or meaning. Two memories
//     that say the same thing in different words will NOT be flagged.
//     Two memories that share many literal words but mean different
//     things (e.g. same named entities discussed in unrelated contexts)
//     CAN produce false positives. If/when a real embedding path (see
//     Milestone 10.1 embedding providers) is wired into consolidation,
//     that would be a strictly better signal than this heuristic; this
//     function does not use embeddings and should not be described as
//     "semantic" dedup.
//
// Contradiction detection method (v1, deliberately simple):
//   - Same normalized `type`.
//   - Token overlap (Jaccard) at or above contradictionOverlapThreshold,
//     interpreted as "plausibly about the same subject" -- but below the
//     duplicateSimilarityThreshold (a near-identical pair is treated as a
//     duplicate candidate instead of a contradiction candidate).
//   - Evidence for "these may conflict" is either: (a) one memory
//     contains a negation-marker token (see negationMarkers) that the
//     other does not, on an otherwise-overlapping subject, or (b) the
//     pair's confidence values diverge by more than 0.3 while token
//     overlap is high, suggesting the assistant recorded differing
//     certainty about a similar claim.
//   - This heuristic has significant known limitations: it cannot detect
//     contradictions that don't share a negation marker or a confidence
//     gap (e.g. two purely factual claims that differ only in a number or
//     named value), it can false-positive on legitimate elaborations
//     ("X sometimes fails" vs "X rarely fails" is not really a
//     contradiction), and it has no real NLU. Treat all contradiction
//     flags as "worth a human glance", not proof of an actual conflict.
func detectDuplicatesAndContradictions(members []models.MemoryObject) []models.ConsolidationFlag {
	type scored struct {
		obj    models.MemoryObject
		tokens map[string]bool
	}
	items := make([]scored, 0, len(members))
	for _, m := range members {
		toks := tokenSet(m.Content)
		if len(toks) < dedupMinTokens {
			continue
		}
		items = append(items, scored{obj: m, tokens: toks})
	}

	flags := make([]models.ConsolidationFlag, 0)
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			a, b := items[i], items[j]
			if !strings.EqualFold(strings.TrimSpace(a.obj.Type), strings.TrimSpace(b.obj.Type)) {
				continue
			}
			sim := jaccard(a.tokens, b.tokens)

			if strings.EqualFold(strings.TrimSpace(a.obj.Scope), strings.TrimSpace(b.obj.Scope)) &&
				sim >= duplicateSimilarityThreshold {
				flags = append(flags, buildFlag(models.ConsolidationFlagDuplicate, a.obj, b.obj, sim, map[string]any{
					"method":       "jaccard_token_overlap",
					"shared_scope": a.obj.Scope,
				}))
				continue // treat as duplicate, not also a contradiction candidate
			}

			if sim >= contradictionOverlapThreshold && sim < duplicateSimilarityThreshold {
				negA := hasNegationOnly(a.tokens, b.tokens)
				negB := hasNegationOnly(b.tokens, a.tokens)
				confidenceGap := abs(a.obj.Confidence - b.obj.Confidence)
				if negA || negB || confidenceGap > 0.3 {
					evidence := map[string]any{
						"method":               "shared_subject_terms+negation_or_confidence_divergence",
						"token_overlap":        sim,
						"confidence_gap":       confidenceGap,
						"negation_marker_in_a": negA,
						"negation_marker_in_b": negB,
					}
					flags = append(flags, buildFlag(models.ConsolidationFlagContradiction, a.obj, b.obj, sim, evidence))
				}
			}
		}
	}
	return flags
}

// buildFlag canonicalizes pair ordering (lexicographically smaller
// object_id first) so repeated dream cycles upsert the same flag id
// instead of creating duplicate rows for (A,B) vs (B,A).
func buildFlag(flagType models.ConsolidationFlagType, a, b models.MemoryObject, score float64, evidence map[string]any) models.ConsolidationFlag {
	primary, related := a.ObjectID, b.ObjectID
	if related < primary {
		primary, related = related, primary
	}
	id := "flag-" + string(flagType) + "-" + shortHash(string(flagType)+":"+primary+":"+related)
	return models.ConsolidationFlag{
		ID:              id,
		FlagType:        flagType,
		PrimaryObjectID: primary,
		RelatedObjectID: related,
		SimilarityScore: score,
		Evidence:        evidence,
		Status:          models.ConsolidationFlagPendingReview,
	}
}

func tokenSet(content string) map[string]bool {
	out := map[string]bool{}
	for _, raw := range strings.Fields(strings.ToLower(content)) {
		tok := strings.Trim(raw, ",.;:!?()[]{}\"'")
		if tok == "" {
			continue
		}
		out[tok] = true
	}
	return out
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// hasNegationOnly reports whether `has` contains a negation marker token
// that `other` does not, i.e. a candidate signal that `has`'s memory
// negates something `other` asserts.
func hasNegationOnly(has, other map[string]bool) bool {
	for tok := range has {
		if negationMarkers[tok] && !other[tok] {
			return true
		}
	}
	return false
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// persistFlags writes flags via the store, skipping silently (but counting
// errors) when the configured store does not implement consolidationFlagWriter --
// this keeps the dedup/contradiction feature additive and backward
// compatible with any store fake that doesn't yet support it.
func persistFlags(ctx context.Context, w consolidationFlagWriter, flags []models.ConsolidationFlag, now string) (created int, errs []string) {
	if w == nil {
		return 0, nil
	}
	for _, f := range flags {
		f.CreatedAt = now
		f.UpdatedAt = now
		if err := w.UpsertConsolidationFlag(ctx, f); err != nil {
			errs = append(errs, fmt.Sprintf("flag(%s:%s:%s): %s", f.FlagType, f.PrimaryObjectID, f.RelatedObjectID, err.Error()))
			continue
		}
		created++
	}
	sort.Strings(errs)
	return created, errs
}
