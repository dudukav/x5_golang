package api

import _ "embed"

//go:embed openapi.yaml
var spec []byte

func OpenAPI() []byte {
	return spec
}
