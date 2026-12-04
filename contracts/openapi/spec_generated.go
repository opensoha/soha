// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.5"
	YAMLSHA256 = "a8ebca8303eccd7788c5080e5626ddc9a78ce96a5f9eb68caca1c51c636ce3a4"
	JSONSHA256 = "88135cf681118939ad521b5d95b05110344d4ba15de9aa5e3a6daa19036f910c"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
