package db

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestPostgresMigrationsUseUniqueSequencesAfterLegacyBaseline(t *testing.T) {
	directory := filepath.Join("..", "..", "..", "migrations", "postgres")
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}

	namePattern := regexp.MustCompile(`^[0-9]{4}_[a-z0-9_]+\.sql$`)
	seen := make(map[int]string)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		if !namePattern.MatchString(name) {
			t.Errorf("invalid migration filename %q", name)
			continue
		}
		number, err := strconv.Atoi(name[:4])
		if err != nil {
			t.Errorf("parse migration sequence %q: %v", name, err)
			continue
		}
		if number <= 153 {
			continue
		}
		if previous, ok := seen[number]; ok {
			t.Errorf("duplicate migration sequence %04d: %s and %s", number, previous, name)
			continue
		}
		seen[number] = name
	}
}
