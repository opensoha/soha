// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.6"
	YAMLSHA256 = "005a77f942d9d5ef07319b1ef43d012b18264e65403f4145be6dfaaef23f331b"
	JSONSHA256 = "bc3b3e942d3c0265d1dd54454ee52061affb1ea6ded194c98a56a0e14b75a44b"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
