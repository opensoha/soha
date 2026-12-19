// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.6"
	YAMLSHA256 = "95fea945e8d27661e0a2d2120e7cca9794a1d921750acf8255fd8bbd0a3f763e"
	JSONSHA256 = "a4321463fb7162fb75fe1f2e52d2f1892f57a39d79840e58a28d7b4e96501441"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
