// Code generated from OpenSoha permission contracts. DO NOT EDIT.

package auth

import _ "embed"

const (
	PermissionCatalogVersion = "2.0.0"
	PermissionCatalogContentSHA256 = "a19104b6b29ddfd972da7fdb98d2fe63ac19c42997c7552d1cdea3ffab79c7c1"
	PermissionCatalogSHA256 = "0bb21d74a049a8133ce4facc63f0aaa6372e5e661ad9a59ee2b1c540d7759247"
)

//go:embed permission-catalog.json
var permissionCatalogJSON []byte

// PermissionCatalogJSON returns a copy of the canonical permission catalog.
func PermissionCatalogJSON() []byte { return append([]byte(nil), permissionCatalogJSON...) }
