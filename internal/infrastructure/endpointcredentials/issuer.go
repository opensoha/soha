package endpointcredentials

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"strings"

	access "github.com/opensoha/soha/internal/application/networkaccess"
	config "github.com/opensoha/soha/internal/infrastructure/config"
	"github.com/opensoha/soha/internal/networkidentity"
	"github.com/opensoha/soha/internal/platform/securefile"
)

func LoadIssuer(cfg config.EndpointOnboardingConfig) (access.EndpointCertificateIssue, error) {
	if !cfg.Configured() {
		return nil, nil
	}
	issuer, err := networkidentity.LoadEndpointIssuer(cfg.CAFile, cfg.KeyFile)
	if err != nil {
		return nil, err
	}
	control, err := loadListenerTrust(cfg.ControlURL, cfg.ControlServerName, cfg.ControlServerCAFile)
	if err != nil {
		return nil, fmt.Errorf("load endpoint network control server CA: %w", err)
	}
	ingest, err := loadListenerTrust(cfg.IngestURL, cfg.IngestServerName, cfg.IngestServerCAFile)
	if err != nil {
		return nil, fmt.Errorf("load endpoint ingest server CA: %w", err)
	}
	return (access.EndpointCertificateSigner{Issuer: issuer, Control: control, Ingest: ingest, TTL: cfg.TTL()}).Sign, nil
}

func loadListenerTrust(url, serverName, path string) (access.EndpointTLSCredentials, error) {
	raw, err := securefile.Read(path, 128<<10, false)
	if err != nil {
		return access.EndpointTLSCredentials{}, err
	}
	for remaining := bytes.TrimSpace(raw); len(remaining) > 0; {
		block, rest := pem.Decode(remaining)
		if block == nil || block.Type != "CERTIFICATE" || !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE-----")) {
			return access.EndpointTLSCredentials{}, fmt.Errorf("TLS roots must be PEM certificates")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !cert.IsCA {
			return access.EndpointTLSCredentials{}, fmt.Errorf("TLS root is not a CA certificate")
		}
		remaining = bytes.TrimSpace(rest)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return access.EndpointTLSCredentials{}, fmt.Errorf("TLS roots must contain at least one certificate")
	}
	return access.EndpointTLSCredentials{URL: strings.TrimSuffix(url, "/"), ServerName: serverName, CAPEM: string(raw)}, nil
}
