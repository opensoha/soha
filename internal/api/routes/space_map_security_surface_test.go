package routes

import appaccess "github.com/opensoha/soha/internal/application/access"

func spaceMapMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if method == "PUT" && path == "/api/v1/space-map/floors/:floorId" {
		return nonPlatformMutationEntry("SpaceMapFloor", "update", appaccess.PermSpaceMapLayoutsManage, false), true
	}
	if method == "POST" && path == "/api/v1/space-map/floors/import-seat-map" {
		return nonPlatformMutationEntry("SpaceMapFloor", "create", appaccess.PermSpaceMapLayoutsManage, false), true
	}
	if method == "POST" && path == "/api/v1/space-map/avatar/generate" {
		return nonPlatformMutationEntry("SpaceMapAvatar", "create", appaccess.PermObserveAIChatUse, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}
