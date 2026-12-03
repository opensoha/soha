package networkingest

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/opensoha/soha/internal/networkidentity"
)

type endpointStatusQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// EndpointStatus can only check or confirm the certificate exposed by the
// verified ingest TLS connection. Its database account needs EXECUTE on two
// functions in Core's database; it requires no table permissions.
type EndpointStatus struct {
	db endpointStatusQueryer
}

func NewEndpointStatus(db endpointStatusQueryer) *EndpointStatus {
	return &EndpointStatus{db: db}
}

func (s *EndpointStatus) CheckEndpoint(ctx context.Context, peer networkidentity.Identity) (bool, error) {
	return s.query(ctx, peer, "SELECT public.soha_endpoint_ingest_check($1::text, $2::text)")
}

func (s *EndpointStatus) ConfirmEndpoint(ctx context.Context, peer networkidentity.Identity) (bool, error) {
	return s.query(ctx, peer, "SELECT public.soha_endpoint_ingest_confirm($1::text, $2::text)")
}

func (s *EndpointStatus) query(ctx context.Context, peer networkidentity.Identity, statement string) (bool, error) {
	if peer.Scope != networkidentity.ScopeIngest || peer.Kind != "endpoint" ||
		!networkidentity.IsManagedEndpointCertificate(peer.Certificate) {
		return false, nil
	}
	var allowed bool
	err := s.db.QueryRow(ctx, statement, peer.ID, peer.CertificateFingerprint).Scan(&allowed)
	return allowed, err
}
