// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.6"
	YAMLSHA256 = "67f11dd0cc5d8a1db4532eaf9d3d6237737bb0b1e2c4ace075f8bfbe88142789"
	JSONSHA256 = "c7e39483ebe3d860e2ba19986de460b82df7d572f2afa8eaf898ee7aa2554759"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
