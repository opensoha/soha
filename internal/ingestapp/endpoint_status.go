package ingestapp

import (
	"context"
	"crypto/tls"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opensoha/soha/internal/platform/securefile"
)

func openEndpointStatus(ctx context.Context, dsnFile string) (*pgxpool.Pool, error) {
	if strings.TrimSpace(dsnFile) == "" {
		return nil, nil
	}
	raw, err := securefile.Read(dsnFile, 8192, true)
	if err != nil {
		return nil, errors.New("read ingest endpoint status connection file")
	}
	defer clear(raw)
	poolConfig, err := pgxpool.ParseConfig(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, errors.New("invalid ingest endpoint status connection file")
	}
	if !protectedEndpointStatusConnection(poolConfig.ConnConfig.Host, poolConfig.ConnConfig.TLSConfig) {
		return nil, errors.New("ingest endpoint status TCP connections require sslmode=verify-full")
	}
	for _, fallback := range poolConfig.ConnConfig.Fallbacks {
		if !protectedEndpointStatusConnection(fallback.Host, fallback.TLSConfig) {
			return nil, errors.New("ingest endpoint status fallback TCP connections require sslmode=verify-full")
		}
	}
	poolConfig.ConnConfig.ConnectTimeout = 2 * time.Second
	poolConfig.MinConns, poolConfig.MinIdleConns, poolConfig.MaxConns = 0, 0, 4
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, errors.New("initialize ingest endpoint status connections")
	}
	return pool, nil
}

func protectedEndpointStatusConnection(host string, connTLS *tls.Config) bool {
	return strings.HasPrefix(host, "/") || connTLS != nil && !connTLS.InsecureSkipVerify && connTLS.ServerName != ""
}
