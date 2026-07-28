package models

// ConsolidationFlagType enumerates the kinds of review-only flags the
// dream/consolidation cycle can raise about a pair of memory objects.
type ConsolidationFlagType string

const (
	// ConsolidationFlagDuplicate marks two memory objects as likely
	// near-duplicates (same type+scope, high lexical overlap).
	ConsolidationFlagDuplicate ConsolidationFlagType = "duplicate"
	// ConsolidationFlagContradiction marks two memory objects as likely
	// making conflicting claims about the same subject.
	ConsolidationFlagContradiction ConsolidationFlagType = "contradiction"
)

// ConsolidationFlagStatus enumerates the review lifecycle of a flag. Flags
// are never auto-resolved by the consolidation cycle itself -- an operator
// (human or explicit governed action) must transition pending_review flags
// to resolved or dismissed.
const (
	ConsolidationFlagPendingReview = "pending_review"
	ConsolidationFlagResolved      = "resolved"
	ConsolidationFlagDismissed     = "dismissed"
)

// ConsolidationFlag is a persisted review-only signal produced during a
// dream/consolidation pass. It never causes automatic deletion or merging
// of memory objects -- it exists purely so an operator can review likely
// duplicate or contradictory memory and decide what (if anything) to do
// about it, consistent with how stale-memory retention in this codebase is
// review-only and never auto-deletes accepted memory.
type ConsolidationFlag struct {
	ID              string                `json:"id"`
	FlagType        ConsolidationFlagType `json:"flag_type"`
	PrimaryObjectID string                `json:"primary_object_id"`
	RelatedObjectID string                `json:"related_object_id"`
	SimilarityScore float64               `json:"similarity_score"`
	Evidence        map[string]any        `json:"evidence,omitempty"`
	Status          string                `json:"status"`
	CreatedAt       string                `json:"created_at"`
	UpdatedAt       string                `json:"updated_at"`
}
