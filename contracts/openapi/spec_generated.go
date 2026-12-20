// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.6"
	YAMLSHA256 = "15b47b638e57fe3c10a6ede8328894e2aa9160f1c11cf48e26b256c1ba5a4930"
	JSONSHA256 = "45ad01dae937a7b6819c46b9b8e5aa63a41c2dfbe34742aa9de934bccb592716"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
