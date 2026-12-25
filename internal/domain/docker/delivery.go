package docker

// MaterializedConfigFile carries verified configuration bytes inside the
// server-encrypted delivery payload and the authenticated Agent dispatch.
type MaterializedConfigFile struct {
	TargetRelativePath string `json:"targetRelativePath"`
	SHA256             string `json:"sha256"`
	Mode               string `json:"mode,omitempty"`
	ContentBase64      string `json:"contentBase64"`
}

// PreparedDeliveryProject is persisted only inside the server's frozen batch.
// Ciphertext contains Compose and environment values; public plans expose only digests.
type PreparedDeliveryProject struct {
	HostID           string            `json:"hostId"`
	ProjectID        string            `json:"projectId"`
	ProjectDigest    string            `json:"projectDigest"`
	RenderedDigest   string            `json:"renderedDigest,omitempty"`
	ExpectedServices []string          `json:"expectedServices,omitempty"`
	Images           map[string]string `json:"images,omitempty"`
	Ciphertext       string            `json:"ciphertext"`
}
