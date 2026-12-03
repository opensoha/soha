package ingestapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEndpointStatusConnectionRequiresVerifiedTCP(t *testing.T) {
	directory := t.TempDir()
	for _, sample := range []struct {
		name string
		dsn  string
		ok   bool
	}{
		{name: "unix socket", dsn: "host=/tmp/isolated-postgres dbname=soha sslmode=disable", ok: true},
		{name: "insecure TLS fallback", dsn: "host=localhost dbname=soha sslmode=prefer"},
		{name: "unverified TLS", dsn: "host=localhost dbname=soha sslmode=require"},
		{name: "bad connection settings", dsn: "host=localhost password=synthetic-private sslmode=unknown"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			file := filepath.Join(directory, "dsn")
			if err := os.WriteFile(file, []byte(sample.dsn), 0600); err != nil {
				t.Fatal(err)
			}
			pool, err := openEndpointStatus(t.Context(), file)
			if pool != nil {
				pool.Close()
			}
			if sample.ok != (err == nil && pool != nil) {
				t.Fatalf("accepted = %v, error = %v", pool != nil, err)
			}
			if err != nil && strings.Contains(err.Error(), "synthetic-private") {
				t.Fatal("connection password escaped the configuration boundary")
			}
		})
	}
}
