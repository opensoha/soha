// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.6"
	YAMLSHA256 = "ef0cedd7dc6997c3ccb06cbc68161a34fda23ac577a5ecc5fb526dd7a7e6c332"
	JSONSHA256 = "d75b6020e1a75f96396fd9a2e6874b768d8b9ad5e8952710a790d62a1d919dc7"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
