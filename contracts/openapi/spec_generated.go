// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.4"
	YAMLSHA256 = "c4d40d026afe0cdcb549597593685a137c0639225376a1033de2cc5b0bba24a3"
	JSONSHA256 = "3e36ec173c04cccb0a18b7a047927f82ab7c060a545f2437499c8e861c0aa886"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
