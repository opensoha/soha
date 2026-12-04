// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.5"
	YAMLSHA256 = "ae2c5dce1ba569e32eb5ecbe1b1c9e3f467c87e62ce24f7dc6272b01f198b5ee"
	JSONSHA256 = "6a8bce75037e4c6ea2f06850244bf0f78f2199ecb0a353d7ee7ff2c682e7e0a7"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
