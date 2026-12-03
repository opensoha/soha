package virtualization

import (
	"testing"

	"k8s.io/apimachinery/pkg/api/resource"
)

func TestParseQuantityBytesMatchesKubernetesResourceQuantity(t *testing.T) {
	t.Parallel()
	samples := []string{
		"0", "1", "512Mi", "4Gi", "1.5Gi", "2048Ki", "1Ti", "2Pi", "1Ei",
		"1000n", "500u", "500m", "1500m", "-500m", "100k", "256M", "10G", "2T",
		".5Gi", "+2Gi", "-1024Mi", "12e6", "1.5E9",
		"", "invalid", "10GiB", "4gi", "1_000Mi", "1e3Ki", "1e3M", "NaN", "Inf", "999Ei", "1e999",
	}
	for _, sample := range samples {
		gotVal, gotOK := parseQuantityBytes(sample)
		k8sQty, k8sErr := resource.ParseQuantity(sample)
		if k8sErr != nil {
			if gotOK {
				t.Fatalf("parseQuantityBytes(%q) = (%d, true), want invalid (%v)", sample, gotVal, k8sErr)
			}
			continue
		}
		// resource.Quantity.Value() overflows/saturates on values exceeding int64; parseQuantityBytes rejects int64 overflow.
		if sample == "999Ei" || sample == "1e999" {
			if gotOK {
				t.Fatalf("expected overflow rejection for %q, got %d", sample, gotVal)
			}
			continue
		}
		wantVal := k8sQty.Value()
		if !gotOK || gotVal != wantVal {
			t.Fatalf("parseQuantityBytes(%q) = (%d, %v), want (%d, true)", sample, gotVal, gotOK, wantVal)
		}
	}

	if got := metadataMemoryMiB(map[string]string{"memory": "4Gi"}, "memory"); got != 4096 {
		t.Fatalf("metadataMemoryMiB(4Gi) = %d, want 4096", got)
	}
	if got := metadataStorageGiB(map[string]string{"disk": "1536Mi"}, "disk"); got != 2 {
		t.Fatalf("metadataStorageGiB(1536Mi) = %d, want 2", got)
	}
}
