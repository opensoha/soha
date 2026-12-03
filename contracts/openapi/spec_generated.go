// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.3"
	YAMLSHA256 = "59dd12a54fab2d125d81ca3b8a71f8105248bdeb97d4a641ff0ae4bba8916bc2"
	JSONSHA256 = "1e43c21c72069e0e803e25c0cef1a0e2952f0b0fcdec1c87abbcd4d09f692cc7"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
