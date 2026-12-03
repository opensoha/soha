package networkaccess

import (
	"testing"

	domain "github.com/opensoha/soha/internal/domain/networkaccess"
)

func TestEndpointOnboardingPrincipalAcceptsSIDOrUnixUID(t *testing.T) {
	uid, root, invalid := 501, 0, 2147483648
	for _, test := range []struct {
		sid string
		uid *int
		ok  bool
	}{
		{"S-1-5-21-501", nil, true},
		{"", &uid, true},
		{"", nil, false},
		{"", &root, false},
		{"", &invalid, false},
		{"S-1-5-21-501", &uid, false},
		{"malformed", nil, false},
	} {
		if got := validEndpointOnboardingPrincipal(&domain.EndpointOnboardingInput{WindowsSID: test.sid, UnixUID: test.uid}); got != test.ok {
			t.Errorf("principal SID=%q UID=%v: got %t, want %t", test.sid, test.uid, got, test.ok)
		}
	}
}
