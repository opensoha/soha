// Code generated from OpenSoha permission contracts. DO NOT EDIT.

package auth

import _ "embed"

const (
	PermissionCatalogVersion       = "2.0.0"
	PermissionCatalogContentSHA256 = "a9122d88cc03ff2fe584e8c2df615b0ac824ebe091ef9378d2be1ad691ee71e6"
	PermissionCatalogSHA256        = "aeb65e47db51ff86ffd53ad7de2929033a9d532f4e867c746668123a55944812"
)

//go:embed permission-catalog.json
var permissionCatalogJSON []byte

// PermissionCatalogJSON returns a copy of the canonical permission catalog.
func PermissionCatalogJSON() []byte { return append([]byte(nil), permissionCatalogJSON...) }
