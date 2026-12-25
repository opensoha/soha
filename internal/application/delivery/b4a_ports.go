package delivery

import (
	"context"
	"io"
	"net/http"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

// DockerComposeRuntimeReader provides read-only Compose project runtime projection
// under caller authorization (never bypassing Docker project view checks).
type DockerComposeRuntimeReader interface {
	GetDeliveryProjectRuntime(ctx context.Context, principal domainidentity.Principal, hostID, projectID string) (domaindelivery.ComposeProjectRuntime, error)
}

type ChannelSoftwareUploadRequest struct {
	StorageIntegrationID string
	SoftwareID           string
	Name                 string
	Description          string
	Publisher            string
	Category             string
	Visibility           string
	Version              string
	Platform             string
	Arch                 string
	FileName             string
}

type ChannelSoftwareUploadReceipt struct {
	PackageID    string
	DownloadPath string
	SHA256       string
}

type ChannelSoftwarePublisher interface {
	PublishFile(ctx context.Context, principal domainidentity.Principal, req ChannelSoftwareUploadRequest, content io.Reader) (ChannelSoftwareUploadReceipt, error)
}

type ChannelSoftwareRemover interface {
	DeletePackage(ctx context.Context, principal domainidentity.Principal, packageID string) error
}

type ChannelObjectWriter interface {
	Put(ctx context.Context, integrationID, key string, content io.Reader) (int64, string, error)
}

type ChannelObjectDeleter interface {
	Delete(ctx context.Context, integrationID, key string) error
}

type ChannelAppHostingPublishReceipt struct {
	RevisionID string
	PreviewURL string
}

type ChannelAppHostingPublisher interface {
	PublishStaticBundle(ctx context.Context, principal domainidentity.Principal, appID, fileName, version, releaseNotes string, content io.Reader) (ChannelAppHostingPublishReceipt, error)
}

type ChannelAppHostingReverter interface {
	RevertStaticRevision(ctx context.Context, principal domainidentity.Principal, appID, withdrawnRevisionID, reason string) (string, error)
}

type ChannelSecretResolver interface {
	ResolveChannelSecret(ctx context.Context, principal domainidentity.Principal, secretRef string) (string, error)
}

// ChannelHTTPClientFactory returns an SSRF-guarded HTTP client pinned to an approved
// remote address for outbound controlled_webhook dispatch and reprobe calls.
type ChannelHTTPClientFactory func(ctx context.Context, scheme, host, port string, allowPrivate bool) (*http.Client, error)

func (s *Service) SetDockerComposeRuntimeReader(reader DockerComposeRuntimeReader) {
	s.dockerRuntime = reader
}

func (s *Service) SetChannelSoftwarePublisher(publisher ChannelSoftwarePublisher) {
	s.channelSoftware = publisher
}

func (s *Service) SetChannelObjectWriter(writer ChannelObjectWriter) {
	s.channelObjectStore = writer
}

func (s *Service) SetChannelAppHostingPublisher(publisher ChannelAppHostingPublisher) {
	s.channelAppHosting = publisher
}

func (s *Service) SetChannelSecretResolver(resolver ChannelSecretResolver) {
	s.channelSecrets = resolver
}

func (s *Service) SetChannelHTTPClientFactory(factory ChannelHTTPClientFactory) {
	s.channelHTTPClient = factory
}
