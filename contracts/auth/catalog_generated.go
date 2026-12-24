// Code generated from OpenSoha permission contracts. DO NOT EDIT.

package auth

import _ "embed"

const (
	PermissionCatalogVersion       = "2.0.0"
	PermissionCatalogContentSHA256 = "3ded943dfa7fb59ce0b3bb2a7b4bb15fbea7769385835a764913292d34de7383"
	PermissionCatalogSHA256        = "3f9d2918f0f219bb429ecb5d817b888de85b6b90e0cb4fef021079e596e2f84a"
)

//go:embed permission-catalog.json
var permissionCatalogJSON []byte

// PermissionCatalogJSON returns a copy of the canonical permission catalog.
func PermissionCatalogJSON() []byte { return append([]byte(nil), permissionCatalogJSON...) }
