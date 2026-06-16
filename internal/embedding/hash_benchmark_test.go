package embedding

import "testing"

func BenchmarkHashProviderEmbed(b *testing.B) {
	provider := NewHashProvider(HashVectorSize)
	text := "Ship ENGRAM memory retrieval: decisions, procedures, constraints, telemetry, and graph relationships for agent workspace recall."

	b.ReportAllocs()
	b.SetBytes(int64(len(text)))
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		_ = provider.Embed(text)
	}
}
