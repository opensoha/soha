package sohaapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPodStatusSDKKeepsZeroExitCode(t *testing.T) {
	code := int32(0)
	encoded, err := json.Marshal(KubernetesPodContainerStatus{ExitCode: &code})
	if err != nil || !strings.Contains(string(encoded), `"exitCode":0`) {
		t.Fatalf("successful termination was lost: %s, %v", encoded, err)
	}
}
