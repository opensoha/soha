// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.5"
	YAMLSHA256 = "fbd40a53587df2492ee1f2d1047c9ab2532da755aab26e77e61237627aca6826"
	JSONSHA256 = "5ae516d8c4230806426c74f06dc9440f0f323c245bb71bdfd234974f3eebedf3"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
