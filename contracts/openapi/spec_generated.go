// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.5"
	YAMLSHA256 = "06e09e2a305697467306a0427b6e1a024c4d67a5f3ff5867f42ee788820b067a"
	JSONSHA256 = "e8ac4311c8976331b596b6469794cceae346ff2a01297b002a0e46d60015e5a1"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
