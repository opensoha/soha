package routes

import (
	"time"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
)

func registerEndpointOnboardingRoutes(protected gin.IRoutes, deps Dependencies) {
	h := deps.EndpointOnboarding
	if h == nil {
		return
	}
	const base = "/network-access/endpoint-onboarding"
	protected.GET(base+"/policy", h.Policy)
	protected.PUT(base+"/policy", h.PutPolicy)
	protected.POST(base+"/requests", h.Request)
	protected.POST(base+"/requests/:requestID/authorization", h.AuthorizeCertificate)
	protected.POST(base+"/requests/:requestID/handoff", h.Handoff)
	protected.GET(base+"/requests/:requestID", h.OwnRequest)
	protected.GET(base+"/devices", h.OwnDevices)
	protected.POST(base+"/devices/:requestID/remove", h.Change("remove"))
	protected.GET(base+"/admin/requests", h.AdminRequests)
	for _, action := range []string{"approve", "reject", "revoke", "unblock"} {
		protected.POST(base+"/admin/requests/:requestID/"+action, h.Change(action))
	}
}

func registerPublicEndpointOnboardingRoutes(public gin.IRoutes, deps Dependencies) {
	if h := deps.EndpointOnboarding; h != nil {
		limits := apiMiddleware.NewBoundedRateLimiter(10_000)
		public.POST("/public/network-access/endpoint-onboarding/requests/:requestID/certificates",
			limits.Middleware("endpoint-certificate-exchange", 30, time.Minute, nil), h.ExchangeCertificate)
	}
}
