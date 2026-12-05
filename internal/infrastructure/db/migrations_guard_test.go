package db

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestPostgresMigrationsUseUniqueSequences(t *testing.T) {
	directory := filepath.Join("..", "..", "..", "migrations", "postgres")
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}

	namePattern := regexp.MustCompile(`^[0-9]{4}_[a-z0-9_]+\.sql$`)
	seen := make(map[int]string)
	hasBaseline := false
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		if name == "0001_init.sql" {
			hasBaseline = true
		}
		if !namePattern.MatchString(name) {
			t.Errorf("invalid migration filename %q", name)
			continue
		}
		number, err := strconv.Atoi(name[:4])
		if err != nil || number < 1 {
			t.Errorf("parse migration sequence %q: %v", name, err)
			continue
		}
		if previous, ok := seen[number]; ok {
			t.Errorf("duplicate migration sequence %04d: %s and %s", number, previous, name)
			continue
		}
		seen[number] = name
	}
	if !hasBaseline {
		t.Errorf("missing baseline migration 0001_init.sql")
	}
}
