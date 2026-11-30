package config

import (
	"context"
	"testing"
)

func TestSingletonExternalNameWithoutID(t *testing.T) {
	for _, r := range []string{
		"groundcover_logspipeline",
		"groundcover_metricspipeline",
		"groundcover_tracespipeline",
		"groundcover_metricsaggregation",
	} {
		t.Run(r, func(t *testing.T) {
			en := ExternalNameConfigs[r]
			// Singleton state has no "id" attribute.
			name, err := en.GetExternalNameFn(map[string]any{"updated_at": "2026-01-01T00:00:00Z"})
			if err != nil {
				t.Fatalf("GetExternalNameFn: %v", err)
			}
			if name == "" {
				t.Fatal("GetExternalNameFn returned an empty external name")
			}
			id, err := en.GetIDFn(context.Background(), name, nil, nil)
			if err != nil || id != name {
				t.Fatalf("GetIDFn = %q, %v; want %q", id, err, name)
			}
		})
	}
}
