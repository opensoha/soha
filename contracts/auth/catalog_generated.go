// Code generated from OpenSoha permission contracts. DO NOT EDIT.

package auth

import _ "embed"

const (
	PermissionCatalogVersion       = "2.0.0"
	PermissionCatalogContentSHA256 = "b3b30797d46d51ac01cec35e9caaed9781910f4351b98fe92665da1b131748b6"
	PermissionCatalogSHA256        = "c2f08aa3d0d008c6a8ec57bd444b86ce317b89ab7c4b5f0028eaf6d3091cdaa6"
)

//go:embed permission-catalog.json
var permissionCatalogJSON []byte

// PermissionCatalogJSON returns a copy of the canonical permission catalog.
func PermissionCatalogJSON() []byte { return append([]byte(nil), permissionCatalogJSON...) }
