package identityprovider

import (
	"errors"
	"net/http"

	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

var ErrAuthorizationCodeReplayed = errors.New("authorization code replay detected")

func oauthInvalidClientError(description string, basicChallenge bool) error {
	wwwAuth := ""
	if basicChallenge {
		wwwAuth = `Basic realm="soha"`
	}
	return &domainprovider.OAuthError{
		HTTPStatus:      http.StatusUnauthorized,
		Code:            "invalid_client",
		Description:     description,
		WWWAuthenticate: wwwAuth,
		Err:             apperrors.ErrUnauthorized,
	}
}

func oauthInvalidRequestError(description string) error {
	return &domainprovider.OAuthError{
		HTTPStatus:  http.StatusBadRequest,
		Code:        "invalid_request",
		Description: description,
		Err:         apperrors.ErrInvalidArgument,
	}
}

func oauthInvalidGrantError(description string, underlying error) error {
	if underlying == nil {
		underlying = apperrors.ErrUnauthorized
	}
	return &domainprovider.OAuthError{
		HTTPStatus:  http.StatusBadRequest,
		Code:        "invalid_grant",
		Description: description,
		Err:         underlying,
	}
}

func oauthUnauthorizedClientError(description string) error {
	return &domainprovider.OAuthError{
		HTTPStatus:  http.StatusBadRequest,
		Code:        "unauthorized_client",
		Description: description,
		Err:         apperrors.ErrInvalidArgument,
	}
}

func oauthUnsupportedGrantTypeError(description string) error {
	return &domainprovider.OAuthError{
		HTTPStatus:  http.StatusBadRequest,
		Code:        "unsupported_grant_type",
		Description: description,
		Err:         apperrors.ErrInvalidArgument,
	}
}

func oauthInvalidScopeError(description string) error {
	return &domainprovider.OAuthError{
		HTTPStatus:  http.StatusBadRequest,
		Code:        "invalid_scope",
		Description: description,
		Err:         apperrors.ErrInvalidArgument,
	}
}

func oauthInvalidTokenError(description string) error {
	return &domainprovider.OAuthError{
		HTTPStatus:      http.StatusUnauthorized,
		Code:            "invalid_token",
		Description:     description,
		WWWAuthenticate: `Bearer realm="soha", error="invalid_token"`,
		Err:             apperrors.ErrUnauthorized,
	}
}
