package dream

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/telemetry"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

type store interface {
	ListMemoryObjects(ctx context.Context, limit int) ([]models.MemoryObject, error)
	CreateMemoryObject(ctx context.Context, m models.MemoryObject, env contracts.MutationEnvelope) (models.MemoryObject, error)
	DeprecateMemoryObject(ctx context.Context, objectID, reason string, env contracts.MutationEnvelope) (models.MemoryObject, error)
	UpsertMemoryRelationship(ctx context.Context, rel models.MemoryRelationship, env contracts.MutationEnvelope) (models.MemoryRelationship, error)
}

// flagStore is an optional extension of store: stores that also implement
// consolidationFlagWriter get dedup/contradiction flags persisted during the
// dream cycle. This is a separate optional interface (rather than adding
// the method to `store` directly) so any existing store fakes/mocks that
// satisfy `store` today keep compiling without modification.
type flagStore interface {
	store
	consolidationFlagWriter
}

type indexer interface {
	IndexMemory(ctx context.Context, obj models.MemoryObject) error
}

type Options struct {
	Limit           int
	ClusterMinSize  int
	StaleDays       int
	ApplyRetirement bool
	Now             time.Time
}

type Report struct {
	Scanned             int      `json:"scanned"`
	Clusters            int      `json:"clusters"`
	SummariesCreated    int      `json:"summaries_created"`
	ConceptsCreated     int      `json:"concepts_created"`
	RelationshipsUpsert int      `json:"relationships_upserted"`
	Retired             int      `json:"retired"`
	FlagsCreated        int      `json:"flags_created"`
	Errors              []string `json:"errors,omitempty"`
}

type Service struct {
	store store
	index indexer
	now   func() time.Time
}

func NewService(store store, indexers ...indexer) *Service {
	s := &Service{store: store, now: func() time.Time { return time.Now().UTC() }}
	if len(indexers) > 0 {
		s.index = indexers[0]
	}
	return s
}

func (s *Service) RunCycle(ctx context.Context, opts Options) (rep Report, err error) {
	start := time.Now()
	ctx, span := telemetry.Start(ctx, "dream.run_cycle")
	defer func() {
		telemetry.Observe("dream", start, err)
		telemetry.End(span, err)
	}()

	if s == nil || s.store == nil {
		return Report{}, fmt.Errorf("dream service is not initialized")
	}
	now := opts.Now.UTC()
	if now.IsZero() {
		now = s.now().UTC()
	}
	if opts.Limit <= 0 || opts.Limit > 2000 {
		opts.Limit = 500
	}
	if opts.ClusterMinSize <= 0 {
		opts.ClusterMinSize = 2
	}
	if opts.StaleDays <= 0 {
		opts.StaleDays = 45
	}

	objs, err := s.store.ListMemoryObjects(ctx, opts.Limit)
	if err != nil {
		return Report{}, err
	}

	rep = Report{Scanned: len(objs), Errors: []string{}}
	accepted := make([]models.MemoryObject, 0, len(objs))
	for _, o := range objs {
		if strings.EqualFold(strings.TrimSpace(o.Status), models.MemoryStatusAccepted) {
			accepted = append(accepted, o)
		}
	}
	clusters := clusterMemories(accepted)
	rep.Clusters = len(clusters)

	if fw, ok := s.store.(consolidationFlagWriter); ok {
		flags := detectDuplicatesAndContradictions(accepted)
		created, flagErrs := persistFlags(ctx, fw, flags, now.Format(time.RFC3339))
		rep.FlagsCreated = created
		rep.Errors = append(rep.Errors, flagErrs...)
	}

	envBase := contracts.MutationEnvelope{ActorID: "dream-engine", Signature: "dream-cycle"}
	cycleTag := now.Format("20060102")
	cycleRef := "task:dream-cycle:" + cycleTag

	for key, members := range clusters {
		if len(members) < opts.ClusterMinSize {
			continue
		}
		sort.Slice(members, func(i, j int) bool { return members[i].UpdatedAt > members[j].UpdatedAt })

		summaryStart := time.Now()
		summary := buildSummaryMemory(key, members, cycleTag, now)
		env := envBase
		env.MutationID = "mut-dream-summary-" + shortHash(summary.ObjectID)
		createdSummary, err := s.store.CreateMemoryObject(ctx, summary, env)
		telemetry.Observe("summarize", summaryStart, err)
		if err == nil {
			rep.SummariesCreated++
			if s.index != nil {
				_ = s.index.IndexMemory(ctx, createdSummary)
			}
			for i := 0; i < len(members) && i < 6; i++ {
				rel := models.MemoryRelationship{
					SourceObjectID: createdSummary.ObjectID,
					Relation:       models.RelationSummarizes,
					TargetObjectID: members[i].ObjectID,
					Confidence:     0.8,
					SourceRefs:     []string{cycleRef},
				}
				relEnv := envBase
				relEnv.MutationID = "mut-dream-rel-" + shortHash(createdSummary.ObjectID+":"+members[i].ObjectID)
				if _, rErr := s.store.UpsertMemoryRelationship(ctx, rel, relEnv); rErr == nil {
					rep.RelationshipsUpsert++
				}
			}
		} else if !isAlreadyExists(err) {
			rep.Errors = append(rep.Errors, "summary("+key+"): "+err.Error())
		}

		concept := buildConceptMemory(key, members, cycleTag, now)
		env.MutationID = "mut-dream-concept-" + shortHash(concept.ObjectID)
		createdConcept, err := s.store.CreateMemoryObject(ctx, concept, env)
		if err == nil {
			rep.ConceptsCreated++
			if s.index != nil {
				_ = s.index.IndexMemory(ctx, createdConcept)
			}
			if createdSummary.ObjectID != "" {
				rel := models.MemoryRelationship{
					SourceObjectID: createdConcept.ObjectID,
					Relation:       models.RelationDerivedFrom,
					TargetObjectID: createdSummary.ObjectID,
					Confidence:     0.75,
					SourceRefs:     []string{cycleRef},
				}
				relEnv := envBase
				relEnv.MutationID = "mut-dream-concept-rel-" + shortHash(createdConcept.ObjectID+":"+createdSummary.ObjectID)
				if _, rErr := s.store.UpsertMemoryRelationship(ctx, rel, relEnv); rErr == nil {
					rep.RelationshipsUpsert++
				}
			}
		} else if !isAlreadyExists(err) {
			rep.Errors = append(rep.Errors, "concept("+key+"): "+err.Error())
		}
	}

	if opts.ApplyRetirement {
		cutoff := now.AddDate(0, 0, -opts.StaleDays)
		for _, obj := range accepted {
			if !eligibleForRetirement(obj, cutoff) {
				continue
			}
			env := envBase
			env.MutationID = "mut-dream-retire-" + shortHash(obj.ObjectID)
			if _, err := s.store.DeprecateMemoryObject(ctx, obj.ObjectID, "dream cycle retirement: stale low-signal memory", env); err == nil {
				rep.Retired++
			} else if !isAlreadyExists(err) {
				rep.Errors = append(rep.Errors, "retire("+obj.ObjectID+"): "+err.Error())
			}
		}
	}

	return rep, nil
}

func clusterMemories(items []models.MemoryObject) map[string][]models.MemoryObject {
	out := map[string][]models.MemoryObject{}
	for _, obj := range items {
		if obj.Type == "relationship" || obj.Type == "concept" || obj.Type == "summary" {
			continue
		}
		k := strings.TrimSpace(strings.ToLower(obj.Classification))
		if k == "" {
			k = "general"
		}
		out[k] = append(out[k], obj)
	}
	return out
}

func buildSummaryMemory(clusterKey string, members []models.MemoryObject, cycleTag string, now time.Time) models.MemoryObject {
	parts := make([]string, 0, 4)
	for i := 0; i < len(members) && i < 4; i++ {
		parts = append(parts, summarizeLine(members[i].Content))
	}
	content := fmt.Sprintf("Dream summary (%s): %s", clusterKey, strings.Join(parts, " | "))
	return models.MemoryObject{
		ObjectID:       "mem-dream-summary-" + shortHash(cycleTag+":"+clusterKey),
		Type:           "summary",
		SchemaVer:      "v1",
		Content:        content,
		SourceRefs:     []string{"task:dream-cycle:" + cycleTag},
		Confidence:     0.76,
		Classification: clusterKey,
		Scope:          "local",
		Visibility:     "workspace",
		Agent:          "dream-engine",
		Workspace:      firstWorkspace(members),
		Importance:     0.7,
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      now.Format(time.RFC3339),
		UpdatedAt:      now.Format(time.RFC3339),
	}
}

func buildConceptMemory(clusterKey string, members []models.MemoryObject, cycleTag string, now time.Time) models.MemoryObject {
	content := fmt.Sprintf("Concepts (%s): %s", clusterKey, extractConceptTokens(members))
	return models.MemoryObject{
		ObjectID:       "mem-dream-concept-" + shortHash(cycleTag+":"+clusterKey),
		Type:           "concept",
		SchemaVer:      "v1",
		Content:        content,
		SourceRefs:     []string{"task:dream-cycle:" + cycleTag},
		Confidence:     0.72,
		Classification: clusterKey,
		Scope:          "local",
		Visibility:     "workspace",
		Agent:          "dream-engine",
		Workspace:      firstWorkspace(members),
		Importance:     0.65,
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      now.Format(time.RFC3339),
		UpdatedAt:      now.Format(time.RFC3339),
	}
}

func extractConceptTokens(members []models.MemoryObject) string {
	freq := map[string]int{}
	for _, m := range members {
		for _, raw := range strings.Fields(strings.ToLower(m.Content)) {
			tok := strings.Trim(raw, ",.;:!?()[]{}\"'")
			if len(tok) < 5 {
				continue
			}
			freq[tok]++
		}
	}
	type kv struct {
		k string
		v int
	}
	arr := make([]kv, 0, len(freq))
	for k, v := range freq {
		arr = append(arr, kv{k: k, v: v})
	}
	sort.Slice(arr, func(i, j int) bool {
		if arr[i].v == arr[j].v {
			return arr[i].k < arr[j].k
		}
		return arr[i].v > arr[j].v
	})
	parts := make([]string, 0, 5)
	for i := 0; i < len(arr) && i < 5; i++ {
		parts = append(parts, arr[i].k)
	}
	if len(parts) == 0 {
		return "general-context"
	}
	return strings.Join(parts, ", ")
}

func summarizeLine(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 100 {
		return s
	}
	return s[:100] + "…"
}

func firstWorkspace(items []models.MemoryObject) string {
	for _, i := range items {
		if strings.TrimSpace(i.Workspace) != "" {
			return i.Workspace
		}
	}
	return ""
}

func eligibleForRetirement(obj models.MemoryObject, cutoff time.Time) bool {
	if strings.TrimSpace(obj.PromotedAt) != "" {
		return false
	}
	if obj.Confidence >= 0.45 || obj.Importance >= 0.45 {
		return false
	}
	t := strings.ToLower(strings.TrimSpace(obj.Type))
	if t != "conversation" && t != "summary" {
		return false
	}
	updatedAt, err := time.Parse(time.RFC3339, strings.TrimSpace(obj.UpdatedAt))
	if err != nil {
		return false
	}
	return updatedAt.Before(cutoff)
}

func shortHash(s string) string {
	sum := sha1.Sum([]byte(strings.TrimSpace(s)))
	return hex.EncodeToString(sum[:])[:12]
}

func isAlreadyExists(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "already exists")
}
