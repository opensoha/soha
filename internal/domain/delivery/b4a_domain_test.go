package delivery

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func TestValidateDockerConfigFileMounts(t *testing.T) {
	valid, err := ValidateDockerConfigFileMounts([]sohaapi.DockerConfigFileMount{
		{
			ReleaseBundleFilePath: "configs/nginx.conf",
			TargetRelativePath:    "conf.d/nginx.conf",
			Mode:                  "0644",
		},
	})
	if err != nil {
		t.Fatalf("expected valid configFileMounts, got error: %v", err)
	}
	if len(valid) != 1 || valid[0].TargetRelativePath != "conf.d/nginx.conf" {
		t.Fatalf("unexpected cleaned mounts: %+v", valid)
	}

	cases := []struct {
		name  string
		mount sohaapi.DockerConfigFileMount
	}{
		{"traversal_src", sohaapi.DockerConfigFileMount{ReleaseBundleFilePath: "../secret", TargetRelativePath: "conf/a.conf"}},
		{"traversal_dst", sohaapi.DockerConfigFileMount{ReleaseBundleFilePath: "a.conf", TargetRelativePath: "conf/../../etc/passwd"}},
		{"absolute_dst", sohaapi.DockerConfigFileMount{ReleaseBundleFilePath: "a.conf", TargetRelativePath: "/etc/nginx.conf"}},
		{"dotenv_overwrite", sohaapi.DockerConfigFileMount{ReleaseBundleFilePath: "env.txt", TargetRelativePath: ".env"}},
		{"dotenv_nested", sohaapi.DockerConfigFileMount{ReleaseBundleFilePath: "env.txt", TargetRelativePath: "sub/.env.prod"}},
		{"compose_overwrite", sohaapi.DockerConfigFileMount{ReleaseBundleFilePath: "c.yml", TargetRelativePath: "docker-compose.yml"}},
		{"bad_mode", sohaapi.DockerConfigFileMount{ReleaseBundleFilePath: "a.conf", TargetRelativePath: "conf/a.conf", Mode: "0999"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateDockerConfigFileMounts([]sohaapi.DockerConfigFileMount{tc.mount}); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestValidateArtifactPublishConfiguration(t *testing.T) {
	validCases := []sohaapi.ArtifactPublishConfiguration{
		{
			ChannelKind: ChannelKindSoftwareLibrary,
			ChannelKey:  "beta",
			SoftwareID:  "demo-desktop",
		},
		{
			ChannelKind:   ChannelKindObjectStorageOrAppHosting,
			ChannelKey:    "cdn-prod",
			StoragePrefix: "releases/demo-app",
			PublicBaseURL: "https://cdn.example.com",
		},
		{
			ChannelKind:         ChannelKindControlledWebhook,
			ChannelKey:          "app-store",
			WebhookURL:          "https://hooks.example.com/publish",
			WebhookSecretRef:    "secret-ref-channel-webhook", // #nosec G101 -- Synthetic test secret reference name, not a credential.
			ProbeURL:            "https://downloads.example.com/latest.json",
			ProbeExpectedStatus: 200,
			AllowedWebhookHosts: []string{"hooks.example.com"},
			RequireChannelAck:   true,
		},
	}
	for _, cfg := range validCases {
		if err := ValidateArtifactPublishConfiguration(&cfg); err != nil {
			t.Fatalf("expected valid config %+v, got %v", cfg, err)
		}
	}

	invalidCases := []sohaapi.ArtifactPublishConfiguration{
		{ChannelKind: "unknown"},
		{ChannelKind: ChannelKindSoftwareLibrary},
		{ChannelKind: ChannelKindObjectStorageOrAppHosting, StoragePrefix: "../escape"},
		{ChannelKind: ChannelKindControlledWebhook, WebhookURL: "https://hooks.example.com/hook"},
		{ChannelKind: ChannelKindControlledWebhook, WebhookURL: "http://insecure.example.com/hook", WebhookSecretRef: "sec"},
		// #nosec G101 -- Synthetic URL with embedded credentials verifying rejection.
		{ChannelKind: ChannelKindControlledWebhook, WebhookURL: "https://user:pass@hooks.example.com/hook", WebhookSecretRef: "sec"},
		{ChannelKind: ChannelKindControlledWebhook, WebhookURL: "https://hooks.example.com/hook", WebhookSecretRef: "sec", ProbeExpectedStatus: 302},
		{ChannelKind: ChannelKindControlledWebhook, WebhookURL: "https://hooks.example.com/hook", WebhookSecretRef: "sec", ProbeExpectedStatus: 500},
	}
	for _, cfg := range invalidCases {
		if err := ValidateArtifactPublishConfiguration(&cfg); err == nil {
			t.Fatalf("expected invalid config error for %+v", cfg)
		}
	}
}

func TestSelectBundleFilesForChannel(t *testing.T) {
	digestA := "sha256:" + strings.Repeat("a", 64)
	digestB := "sha256:" + strings.Repeat("b", 64)
	bundle := ReleaseBundle{
		ID: "bundle-1",
		PackageFiles: []BundlePackageFile{
			{ArtifactID: "art-1", Path: "dist/app-android-arm64.apk", Platform: "android", Arch: "arm64", SHA256: digestA, SizeBytes: 1024},
			{ArtifactID: "art-2", Path: "dist/app-darwin-arm64.dmg", Platform: "darwin", Arch: "arm64", SHA256: digestB, SizeBytes: 2048},
		},
	}

	selected, err := SelectBundleFilesForChannel(bundle, []sohaapi.ArtifactChannelFileSelector{{Platform: "android", PathPattern: "*.apk"}}, nil)
	if err != nil {
		t.Fatalf("select by selector failed: %v", err)
	}
	if len(selected) != 1 || selected[0].SHA256 != digestA {
		t.Fatalf("unexpected selector result: %+v", selected)
	}

	explicit, err := SelectBundleFilesForChannel(bundle, nil, []string{"dist/app-darwin-arm64.dmg"})
	if err != nil {
		t.Fatalf("select explicit failed: %v", err)
	}
	if len(explicit) != 1 || explicit[0].SHA256 != digestB {
		t.Fatalf("unexpected explicit result: %+v", explicit)
	}

	if _, err := SelectBundleFilesForChannel(bundle, nil, []string{"dist/missing.apk"}); err == nil {
		t.Fatal("expected error for missing explicit file path")
	}
}

func TestChannelPublicationRedactsSecretsInJSON(t *testing.T) {
	pub := ChannelPublication{
		ID:                    "pub-1",
		ApplicationID:         "app-1",
		ChannelKind:           ChannelKindControlledWebhook,
		ExecutionStatus:       ChannelExecutionCompleted,
		TargetEffectiveStatus: ChannelEffectivePendingAck,
		VerificationStatus:    ChannelVerificationPending,
		AckTokenHash:          "super-secret-hash",
		AckSecretRef:          "secret://webhook-signing",
	}
	encoded, err := json.Marshal(pub)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	text := string(encoded)
	if strings.Contains(text, "super-secret-hash") || strings.Contains(text, "webhook-signing") {
		t.Fatalf("expected ackTokenHash/ackSecretRef redacted from JSON, got %s", text)
	}
}
