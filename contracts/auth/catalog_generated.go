// Code generated from OpenSoha permission contracts. DO NOT EDIT.

package auth

import _ "embed"

const (
	PermissionCatalogVersion       = "2.0.0"
	PermissionCatalogContentSHA256 = "216ab3dede93d4319a8798a60b01bd7506d27a52d8ec3dccb30b7840f49b386f"
	PermissionCatalogSHA256        = "5eb06e4a4019e947efd9ceda14190f2850dc0d181f571b0998348c388d6a414f"
)

//go:embed permission-catalog.json
var permissionCatalogJSON []byte

// PermissionCatalogJSON returns a copy of the canonical permission catalog.
func PermissionCatalogJSON() []byte { return append([]byte(nil), permissionCatalogJSON...) }
