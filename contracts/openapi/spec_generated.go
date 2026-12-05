// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.5"
	YAMLSHA256 = "4a7c57e608543ff3cfe18604dca19557d42241ca12e9450383cbfe6fa1266c9f"
	JSONSHA256 = "10b76e8d173ebc8b3aa02e7477145865c3302b58537585282dd8c2151c20f5e5"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
