package cluster

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type publicRoutes map[string]bool

func (routes publicRoutes) HandleFunc(pattern string, _ func(http.ResponseWriter, *http.Request)) {
	if strings.Contains(pattern, "/v1/") {
		routes[strings.ReplaceAll(pattern, "...}", "}")] = true
	}
}

func TestOpenAPIMatchesPublicRoutes(t *testing.T) {
	data, err := os.ReadFile("../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		OpenAPI string
		Paths   map[string]map[string]yaml.Node
	}
	if err := yaml.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(spec.OpenAPI, "3.1.") {
		t.Fatalf("OpenAPI version %q", spec.OpenAPI)
	}
	routes := publicRoutes{}
	new(server).registerRoutes(routes)
	for path, item := range spec.Paths {
		for method := range item {
			if method == "parameters" {
				continue
			}
			key := strings.ToUpper(method) + " " + path
			if !routes[key] {
				t.Errorf("undispatched OpenAPI operation %s", key)
			}
			delete(routes, key)
		}
	}
	for key := range routes {
		t.Errorf("public route missing from OpenAPI: %s", key)
	}
}
