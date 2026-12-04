package artifact

import (
	"strings"
	"testing"
)

func TestArtifactMetadataQuery_UsesTypedLookup(t *testing.T) {
	tests := []struct {
		name       string
		artifactID string
		hash       string
		wantLookup string
		wantSQL    string
	}{
		{name: "artifact ID", artifactID: "artifact-id", wantLookup: "artifact-id", wantSQL: "id=$2::uuid"},
		{name: "hash", hash: "sha256", wantLookup: "sha256", wantSQL: "sha256=$2"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			query, lookup := artifactMetadataQuery(test.artifactID, test.hash)
			if lookup != test.wantLookup {
				t.Fatalf("lookup=%q, want %q", lookup, test.wantLookup)
			}
			if !strings.Contains(query, test.wantSQL) {
				t.Fatalf("query=%q, want typed predicate %q", query, test.wantSQL)
			}
		})
	}
}
