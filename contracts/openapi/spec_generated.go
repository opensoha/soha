// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.5"
	YAMLSHA256 = "cd0eff89a96bfacb8bfef3f7f33a13172bd920770971e9411a9ddd3be613e3d3"
	JSONSHA256 = "ffe520542d4abe0650e1d8fbce2a185f039b410392aeae81c4d41d8197bf8e06"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
