package sohaapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProxyPartialInputKeepsOmissionSeparateFromEmptyContent(t *testing.T) {
	var input NetworkProxyConfigurationPatchInput
	if err := json.Unmarshal([]byte(`{"expectedRevision":4,"enabled":false,"clearBinding":true}`), &input); err != nil {
		t.Fatal(err)
	}
	if input.Content != nil || !input.ClearBinding {
		t.Fatalf("partial input = %#v", input)
	}
	payload, err := json.Marshal(input)
	if err != nil || strings.Contains(string(payload), `"content"`) {
		t.Fatalf("omitted content encoded as %s, %v", payload, err)
	}
	if err := json.Unmarshal([]byte(`{"expectedRevision":4,"enabled":true,"content":""}`), &input); err != nil {
		t.Fatal(err)
	}
	if input.Content == nil || *input.Content != "" {
		t.Fatal("explicit empty content lost its presence for server-side rejection")
	}
}
