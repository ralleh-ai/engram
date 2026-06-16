package contracts

import "testing"

func TestMutationEnvelopeWithDefaultsAndValidation(t *testing.T) {
	env := MutationEnvelope{ActorID: "  ", MutationID: "mut-1", Signature: " "}
	merged := env.WithDefaults(MutationEnvelope{ActorID: "system", Signature: "unsigned"})
	if merged.ActorID != "system" {
		t.Fatalf("expected default actor_id system, got %q", merged.ActorID)
	}
	if merged.MutationID != "mut-1" {
		t.Fatalf("expected existing mutation_id to be preserved, got %q", merged.MutationID)
	}
	if merged.Signature != "unsigned" {
		t.Fatalf("expected default signature unsigned, got %q", merged.Signature)
	}
	if err := merged.Validate(); err != nil {
		t.Fatalf("expected merged envelope to validate: %v", err)
	}
}

func TestMutationEnvelopeValidateRequiresFields(t *testing.T) {
	if err := (MutationEnvelope{}).Validate(); err == nil {
		t.Fatal("expected validation error for missing fields")
	}
}
