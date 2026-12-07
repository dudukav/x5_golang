#!/bin/sh
set -eu
cd "$(dirname "$0")"

if [ "${OAPI_CODEGEN:-}" ]; then
    "$OAPI_CODEGEN" --config oapi-codegen.yaml openapi.yaml
else
    go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.6.0 --config oapi-codegen.yaml openapi.yaml
fi

# Customize only the generated request decoder calls.
output=../../internal/transport/openapi/api.gen.go
sed 's/json\.NewDecoder(r\.Body)\.Decode(\&body)/decodeJSONBody(r.Body, \&body)/g' "$output" > "$output.tmp"
mv "$output.tmp" "$output"
gofmt -w "$output"
