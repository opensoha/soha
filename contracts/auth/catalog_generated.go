// Code generated from OpenSoha permission contracts. DO NOT EDIT.

package auth

import _ "embed"

const (
	PermissionCatalogVersion       = "2.0.0"
	PermissionCatalogContentSHA256 = "91ad1e5c5485db5210dbae9c3c9a91b9bae6a52d72adc6addd7bc6adeaa99dad"
	PermissionCatalogSHA256        = "e0aefba3aa67a4abf267551bed8f55689078ed2c30248f0157e5544dc9788601"
)

//go:embed permission-catalog.json
var permissionCatalogJSON []byte

// PermissionCatalogJSON returns a copy of the canonical permission catalog.
func PermissionCatalogJSON() []byte { return append([]byte(nil), permissionCatalogJSON...) }
