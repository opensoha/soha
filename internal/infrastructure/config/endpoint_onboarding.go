package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

const endpointCertificateDefaultTTL = 30 * 24 * time.Hour

type EndpointOnboardingConfig struct {
	CAFile              string        `mapstructure:"ca_file"`
	KeyFile             string        `mapstructure:"key_file"`
	ControlURL          string        `mapstructure:"control_url"`
	ControlServerName   string        `mapstructure:"control_server_name"`
	ControlServerCAFile string        `mapstructure:"control_server_ca_file"`
	IngestURL           string        `mapstructure:"ingest_url"`
	IngestServerName    string        `mapstructure:"ingest_server_name"`
	IngestServerCAFile  string        `mapstructure:"ingest_server_ca_file"`
	CertificateTTL      time.Duration `mapstructure:"certificate_ttl"`
}

func (c EndpointOnboardingConfig) Configured() bool {
	return c.CAFile != ""
}

func (c EndpointOnboardingConfig) Validate() error {
	fields := []string{c.CAFile, c.KeyFile, c.ControlURL, c.ControlServerName, c.ControlServerCAFile, c.IngestURL, c.IngestServerName, c.IngestServerCAFile}
	configured := 0
	for _, field := range fields {
		if field == "" {
			continue
		}
		if strings.TrimSpace(field) != field {
			return fmt.Errorf("endpoint_onboarding values cannot have surrounding whitespace")
		}
		configured++
	}
	if configured == 0 {
		return nil
	}
	if configured != len(fields) {
		return fmt.Errorf("endpoint_onboarding requires ca_file, key_file and both listener URLs, names and server CA files")
	}
	for _, origin := range []string{c.ControlURL, c.IngestURL} {
		if !validEndpointOnboardingOrigin(origin) {
			return fmt.Errorf("endpoint_onboarding listener URLs must be HTTPS origins")
		}
	}
	for _, name := range []string{c.ControlServerName, c.IngestServerName} {
		if len(name) > 253 || strings.ContainsAny(name, " /?#@\t\r\n") {
			return fmt.Errorf("endpoint_onboarding listener server names are invalid")
		}
	}
	if ttl := c.TTL(); ttl < 3*time.Minute || ttl > endpointCertificateDefaultTTL {
		return fmt.Errorf("endpoint_onboarding.certificate_ttl must be between 3m and 720h")
	}
	return nil
}

func validEndpointOnboardingOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !u.ForceQuery && u.RawQuery == "" &&
		u.Fragment == "" && (u.EscapedPath() == "" || u.EscapedPath() == "/") && len(origin) <= 512
}

func (c EndpointOnboardingConfig) TTL() time.Duration {
	if c.CertificateTTL == 0 {
		return endpointCertificateDefaultTTL
	}
	return c.CertificateTTL
}

func (c *EndpointOnboardingConfig) expandEnv() {
	for _, field := range []*string{&c.CAFile, &c.KeyFile, &c.ControlURL, &c.ControlServerName, &c.ControlServerCAFile,
		&c.IngestURL, &c.IngestServerName, &c.IngestServerCAFile} {
		*field = os.ExpandEnv(*field)
	}
}

func endpointOnboardingDefaults(v *viper.Viper) {
	for _, name := range []string{"ca_file", "key_file", "control_url", "control_server_name", "control_server_ca_file",
		"ingest_url", "ingest_server_name", "ingest_server_ca_file"} {
		v.SetDefault("endpoint_onboarding."+name, "")
	}
	v.SetDefault("endpoint_onboarding.certificate_ttl", "720h")
}
