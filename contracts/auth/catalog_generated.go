// Code generated from OpenSoha permission contracts. DO NOT EDIT.

package auth

import _ "embed"

const (
	PermissionCatalogVersion       = "2.0.0"
	PermissionCatalogContentSHA256 = "8ff867228e131189631deecce60eefe5e671723ffbd170cfc70a91c0135ac603"
	PermissionCatalogSHA256        = "e379b81c6f1a75d7b3ad332720e6122af5d7a36a61f3e975762dc0e5209f9c0d"
)

//go:embed permission-catalog.json
var permissionCatalogJSON []byte

// PermissionCatalogJSON returns a copy of the canonical permission catalog.
func PermissionCatalogJSON() []byte { return append([]byte(nil), permissionCatalogJSON...) }
