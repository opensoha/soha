package release

import (
	"context"
	"strings"
)

type expectedResourceUIDKey struct{}
type internalReleaseAuthKey struct{}

// InternalReleaseAuthorization is a server-internal capability attached only by
// confirmed control-plane delivery execution paths (never decoded from HTTP DTOs).
type InternalReleaseAuthorization struct {
	PlanID                   string
	ApplicationID            string
	ApplicationEnvironmentID string
	TargetID                 string
	ReleaseBundleID          string
	ImmutableImage           string
	ArtifactDigest           string
}

func WithExpectedResourceUID(ctx context.Context, uid string) context.Context {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return ctx
	}
	return context.WithValue(ctx, expectedResourceUIDKey{}, uid)
}

func ExpectedResourceUID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	uid, _ := ctx.Value(expectedResourceUIDKey{}).(string)
	return strings.TrimSpace(uid)
}

func WithInternalAuthorization(ctx context.Context, auth InternalReleaseAuthorization) context.Context {
	return context.WithValue(ctx, internalReleaseAuthKey{}, auth)
}

func InternalAuthorizationFrom(ctx context.Context) (InternalReleaseAuthorization, bool) {
	if ctx == nil {
		return InternalReleaseAuthorization{}, false
	}
	auth, ok := ctx.Value(internalReleaseAuthKey{}).(InternalReleaseAuthorization)
	return auth, ok && strings.TrimSpace(auth.PlanID) != ""
}
