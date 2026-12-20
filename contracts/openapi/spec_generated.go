// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.6"
	YAMLSHA256 = "8faf030c88c9948befd141376d2b2673fb73300a1ba33c0c42cfdbc72b8cefb7"
	JSONSHA256 = "a44b623f442e662d31f51373d415f01095870e79c1f0a2d107361f54a3427640"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
