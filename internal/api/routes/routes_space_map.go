package routes

import "github.com/gin-gonic/gin"

func registerSpaceMapRoutes(protected gin.IRoutes, deps Dependencies) {
	if deps.SpaceMap == nil {
		return
	}
	const base = "/space-map"
	protected.GET(base+"/floors", deps.SpaceMap.ListFloors)
	protected.POST(base+"/floors/import-seat-map", deps.SpaceMap.ImportSeatMap)
	protected.POST(base+"/avatar/generate", deps.SpaceMap.GenerateAvatar)
	protected.GET(base+"/floors/:floorId", deps.SpaceMap.GetFloor)
	protected.PUT(base+"/floors/:floorId", deps.SpaceMap.SaveFloor)
	protected.GET(base+"/floors/:floorId/seats/:seatId/showcase", deps.SpaceMap.GetShowcase)
	protected.GET(base+"/people", deps.SpaceMap.SearchPeople)
	protected.GET(base+"/assistant-visits", deps.SpaceMap.ListAssistantVisits)
	protected.POST(base+"/activity", deps.SpaceMap.RecordActivity)
	protected.GET(base+"/resources/:resourceKind/:resourceId", deps.SpaceMap.LocateResource)
}
