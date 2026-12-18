// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.6"
	YAMLSHA256 = "e127af48fd5b2fba1b8b952f2ba94d546579dcaaa8412d74745d258eff4e9008"
	JSONSHA256 = "e59775a12341d2d1c5bc2e63e17f2579c4b8fc72c1b0eb3629f93a6eb3cb6ca9"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
