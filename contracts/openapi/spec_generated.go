// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.6"
	YAMLSHA256 = "aba01e62f03f2b6099484a7877c75d34792bc1fe509c9dd38da310c763678313"
	JSONSHA256 = "237368a487cafedcbaee32ed9449c3793b3342ddaa86979573865ad813c60829"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
