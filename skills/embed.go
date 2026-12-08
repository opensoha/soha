package skillscatalog

import _ "embed"

// IndexJSON embeds the validated official OpenSoha skills catalog index.
//
//go:embed skills/index.json
var IndexJSON []byte
