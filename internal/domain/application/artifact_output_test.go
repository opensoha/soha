package application

import "testing"

func TestArtifactOutputConfiguration(t *testing.T) {
	spec, err := ArtifactOutputConfiguration(map[string]any{
		"artifactOutputSpec": map[string]any{
			"outputPaths":   []string{"dist/app-linux-amd64.tar.gz", "dist/*.apk"},
			"maxTotalBytes": 64 << 20,
			"runnerLabels":  map[string]string{"os": "darwin", "tool.xcode": "true"},
		},
	}, "app_package")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(spec.OutputPaths) != 2 || spec.MaxTotalBytes != 64<<20 {
		t.Fatalf("unexpected spec: %+v", spec)
	}
	for _, want := range []string{"platform", "arch", "appVersion"} {
		found := false
		for _, k := range spec.RequiredMetadataKeys {
			if k == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected app_package required metadata key %q in %v", want, spec.RequiredMetadataKeys)
		}
	}
	if _, err := ArtifactOutputConfiguration(map[string]any{
		"artifactOutputSpec": map[string]any{"outputPaths": []string{"../escape.apk"}},
	}, "file_artifact"); err == nil {
		t.Fatalf("expected path traversal rejection")
	}
}
