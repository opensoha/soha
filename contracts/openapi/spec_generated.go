// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.5"
	YAMLSHA256 = "e5fb47e72d009e75a671c75e94cb36aebe20e93a763c385e0b96d68efed6eb49"
	JSONSHA256 = "c788ab52a2291d91a208c033f9a869883df5bab119bb1540d44620439fdaed88"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
