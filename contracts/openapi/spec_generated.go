// Code generated from OpenSoha contracts. DO NOT EDIT.

package openapi

import _ "embed"

const (
	Version    = "0.2.6"
	YAMLSHA256 = "5c424deca1de7da19cfe341b2f53bd26570b80994e4cc78781c29ec31cc39e8e"
	JSONSHA256 = "5c0799bfb70d59f1c5ad9aaeb9103e0c295ae43ec33eec342bef6bed0564bf08"
)

//go:embed soha-api.yaml
var yamlSpec []byte

//go:embed soha-api.json
var jsonSpec []byte

// YAML returns a copy of the canonical OpenAPI YAML document.
func YAML() []byte { return append([]byte(nil), yamlSpec...) }

// JSON returns a copy of the canonical OpenAPI JSON document.
func JSON() []byte { return append([]byte(nil), jsonSpec...) }
