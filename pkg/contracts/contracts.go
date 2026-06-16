package contracts

import (
	"fmt"
	"strings"
)

type MutationEnvelope struct {
	ActorID    string `json:"actor_id"`
	MutationID string `json:"mutation_id"`
	Signature  string `json:"signature"`
}

func (e MutationEnvelope) Normalized() MutationEnvelope {
	e.ActorID = strings.TrimSpace(e.ActorID)
	e.MutationID = strings.TrimSpace(e.MutationID)
	e.Signature = strings.TrimSpace(e.Signature)
	return e
}

func (e MutationEnvelope) WithDefaults(defaults MutationEnvelope) MutationEnvelope {
	e = e.Normalized()
	defaults = defaults.Normalized()
	if e.ActorID == "" {
		e.ActorID = defaults.ActorID
	}
	if e.MutationID == "" {
		e.MutationID = defaults.MutationID
	}
	if e.Signature == "" {
		e.Signature = defaults.Signature
	}
	return e
}

func (e MutationEnvelope) Validate() error {
	e = e.Normalized()
	if e.ActorID == "" {
		return fmt.Errorf("envelope.actor_id is required")
	}
	if e.MutationID == "" {
		return fmt.Errorf("envelope.mutation_id is required")
	}
	if e.Signature == "" {
		return fmt.Errorf("envelope.signature is required")
	}
	return nil
}

type MemoryWriteRequest struct {
	ObjectID       string           `json:"object_id,omitempty"`
	Type           string           `json:"type"`
	Content        string           `json:"content"`
	SourceRefs     []string         `json:"source_refs"`
	Relationships  []Relationship   `json:"relationships,omitempty"`
	Confidence     float64          `json:"confidence,omitempty"`
	Classification string           `json:"classification,omitempty"`
	Scope          string           `json:"scope,omitempty"`
	Visibility     string           `json:"visibility,omitempty"`
	Agent          string           `json:"agent,omitempty"`
	Workspace      string           `json:"workspace,omitempty"`
	Importance     float64          `json:"importance,omitempty"`
	TTLSeconds     int              `json:"ttl_seconds,omitempty"`
	SchemaVersion  string           `json:"schema_version,omitempty"`
	Envelope       MutationEnvelope `json:"envelope,omitempty"`
}

type MemoryCorrectRequest struct {
	Content    string           `json:"content"`
	Reason     string           `json:"reason"`
	SourceRefs []string         `json:"source_refs,omitempty"`
	Relationships []Relationship `json:"relationships,omitempty"`
	Force      bool             `json:"force,omitempty"`
	Envelope   MutationEnvelope `json:"envelope"`
}

type Relationship struct {
	TargetID   string   `json:"target_id"`
	Relation   string   `json:"relation"`
	Confidence float64  `json:"confidence,omitempty"`
	SourceRefs []string `json:"source_refs,omitempty"`
}

type MemoryDeprecateRequest struct {
	Reason   string           `json:"reason"`
	Force    bool             `json:"force,omitempty"`
	Envelope MutationEnvelope `json:"envelope"`
}

type MemoryHistoryRequest struct {
	Action string
	Before int
	Limit  int
}

type SearchResponse struct {
	Results []map[string]any `json:"results"`
}
