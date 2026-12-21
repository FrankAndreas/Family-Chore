package api

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// exactCase is the API-wide middleware that makes a body's keys match a property only in the letter case the property is
// named in, as pydantic does: Huma (validation and decoding alike) matches keys case-insensitively, so "Role_Id" would
// change a role where Python ignored the key like any unknown one, and "MULTIPLIER_VALUE" would count as the required
// key. The keys that name no property of the operation's body schema are dropped before Huma reads the body.
func exactCase(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		op := ctx.Operation()
		// Huma decodes a body as JSON when it has no Content-Type, too (and FastAPI did)
		kind := strings.ToLower(ctx.Header("Content-Type"))
		if op == nil || op.RequestBody == nil || (kind != "" && !strings.Contains(kind, "json")) {
			next(ctx)
			return
		}
		media := op.RequestBody.Content["application/json"]
		if media == nil || media.Schema == nil {
			next(ctx)
			return
		}
		limit := op.MaxBodyBytes
		if limit <= 0 {
			limit = 1024 * 1024
		}
		body, err := io.ReadAll(io.LimitReader(ctx.BodyReader(), limit+1))
		if err != nil || int64(len(body)) > limit {
			// Huma answers an unreadable or too big body itself
			next(&withBody{inner: ctx, body: io.MultiReader(bytes.NewReader(body), ctx.BodyReader())})
			return
		}
		next(&withBody{inner: ctx, body: bytes.NewReader(exactKeys(body, media.Schema, api.OpenAPI().Components.Schemas))})
	}
}

// withBody is a context whose request body is another.
type withBody struct {
	inner
	body io.Reader
}

// inner names the embedded context otherwise than Context, which huma.Context has as a method
type inner = huma.Context

func (c *withBody) BodyReader() io.Reader { return c.body }

// Unwrap lets humago.Unwrap reach the request.
func (c *withBody) Unwrap() huma.Context { return c.inner }

// exactKeys is the JSON text without the object keys that name no property of the schema (at any depth). Text that
// isn't what the schema takes is returned as it is: Huma reports it.
func exactKeys(data []byte, schema *huma.Schema, registry huma.Registry) []byte {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil || decoder.More() {
		return data
	}
	out, err := json.Marshal(strip(value, schema, registry, 0))
	if err != nil {
		return data
	}
	return out
}

func strip(value any, schema *huma.Schema, registry huma.Registry, depth int) any {
	if schema == nil || depth > 20 {
		return value
	}
	if schema.Ref != "" {
		schema = registry.SchemaFromRef(schema.Ref)
		if schema == nil {
			return value
		}
	}
	switch v := value.(type) {
	case map[string]any:
		if len(schema.Properties) > 0 {
			for key, inner := range v {
				property, ok := schema.Properties[key]
				if !ok {
					delete(v, key)
					continue
				}
				v[key] = strip(inner, property, registry, depth+1)
			}
		} else if values, ok := schema.AdditionalProperties.(*huma.Schema); ok {
			for key, inner := range v {
				v[key] = strip(inner, values, registry, depth+1)
			}
		}
	case []any:
		for i, item := range v {
			v[i] = strip(item, schema.Items, registry, depth+1)
		}
	}
	return value
}
