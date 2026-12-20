package transport

import (
	"context"
	"fmt"

	"github.com/getkin/kin-openapi/openapi3"
)

func loadRequestSchemas(
	openAPIPath string,
	paths ...string,
) (map[string]*openapi3.Schema, error) {
	document, err := openapi3.NewLoader().LoadFromFile(openAPIPath)
	if err != nil {
		return nil, err
	}
	if err := document.Validate(context.Background()); err != nil {
		return nil, err
	}

	schemas := make(map[string]*openapi3.Schema, len(paths))
	for _, path := range paths {
		pathItem := document.Paths.Value(path)
		if pathItem == nil || pathItem.Post == nil ||
			pathItem.Post.RequestBody == nil {
			return nil, fmt.Errorf(
				"в контракте отсутствует тело запроса "+
					"для POST %s",
				path,
			)
		}

		content := pathItem.Post.RequestBody.Value.Content
		jsonBody := content.Get("application/json")
		if jsonBody == nil || jsonBody.Schema == nil {
			return nil, fmt.Errorf(
				"в контракте отсутствует JSON-схема "+
					"для POST %s",
				path,
			)
		}
		schemas[path] = jsonBody.Schema.Value
	}
	return schemas, nil
}
