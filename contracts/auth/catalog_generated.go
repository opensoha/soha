// Code generated from OpenSoha permission contracts. DO NOT EDIT.

package auth

import _ "embed"

const (
	PermissionCatalogVersion = "2.0.0"
	PermissionCatalogContentSHA256 = "14eabc58a670d6de07f80eb2fb634568399d0ee7258f958f3b2f7a973654b17d"
	PermissionCatalogSHA256 = "bbfded035f828a41c47640b28d0de7d2097953990af7bfb8e179149fbbd5fc48"
)

//go:embed permission-catalog.json
var permissionCatalogJSON []byte

// PermissionCatalogJSON returns a copy of the canonical permission catalog.
func PermissionCatalogJSON() []byte { return append([]byte(nil), permissionCatalogJSON...) }
