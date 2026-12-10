package studio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"

	sjs "github.com/santhosh-tekuri/jsonschema/v6"
)

// Operation is one route in the embedded description.
type Operation struct {
	Method       string
	Path         string
	queryAllowed map[string]bool
	queryNeed    []string
	body         *sjs.Schema
	bodyRequired bool
}

type catalog struct {
	ops []Operation
}

var (
	loadOnce sync.Once
	loaded   *catalog
	loadErr  error
)

// Routes parses the embedded description. The result is cached.
func Routes() ([]Operation, error) {
	c, err := openCatalog()
	if err != nil {
		return nil, err
	}
	out := make([]Operation, len(c.ops))
	copy(out, c.ops)
	return out, nil
}

func openCatalog() (*catalog, error) {
	loadOnce.Do(func() {
		loaded, loadErr = parseCatalog(Description())
	})
	return loaded, loadErr
}

// ValidateRequest checks one request against the embedded description.
// path is the route under the API root, such as /studios/keys/self, without
// the /v0 prefix. body is nil when the request has no JSON body.
func ValidateRequest(method, path string, query url.Values, body []byte) error {
	c, err := openCatalog()
	if err != nil {
		return err
	}
	op := c.match(method, path)
	if op == nil {
		return fmt.Errorf("%s %s is not in the upload description", method, path)
	}
	seen := map[string]bool{}
	for name := range query {
		seen[name] = true
		if !op.queryAllowed[name] {
			return fmt.Errorf("%s %s has no query parameter %q", method, path, name)
		}
	}
	for _, name := range op.queryNeed {
		if !seen[name] || query.Get(name) == "" {
			return fmt.Errorf("%s %s requires query parameter %q", method, path, name)
		}
	}
	if len(body) == 0 {
		if op.bodyRequired {
			return fmt.Errorf("%s %s requires a JSON body", method, path)
		}
		return nil
	}
	if op.body == nil {
		return fmt.Errorf("%s %s takes no JSON body", method, path)
	}
	inst, err := sjs.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%s %s body: %w", method, path, err)
	}
	if err := op.body.Validate(inst); err != nil {
		return fmt.Errorf("%s %s body: %w", method, path, err)
	}
	return nil
}

func (c *catalog) match(method, path string) *Operation {
	method = strings.ToUpper(method)
	path = "/" + strings.Trim(path, "/")
	var found *Operation
	best := -1
	for i := range c.ops {
		op := &c.ops[i]
		if op.Method != method || !pathMatch(op.Path, path) {
			continue
		}
		literals := strings.Count(op.Path, "/") - strings.Count(op.Path, "{")
		if literals > best {
			found = op
			best = literals
		}
	}
	return found
}

func pathMatch(pattern, path string) bool {
	pp := splitPath(pattern)
	aa := splitPath(path)
	if len(pp) != len(aa) {
		return false
	}
	for i := range pp {
		if strings.HasPrefix(pp[i], "{") && strings.HasSuffix(pp[i], "}") {
			if aa[i] == "" {
				return false
			}
			continue
		}
		if pp[i] != aa[i] {
			return false
		}
	}
	return true
}

func splitPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

func parseCatalog(raw []byte) (*catalog, error) {
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("upload description: %w", err)
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("upload description is not an object")
	}
	paths, ok := root["paths"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("upload description has no paths")
	}
	var ops []Operation
	for path, item := range paths {
		methods, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("path %s is not an object", path)
		}
		for _, method := range []string{"get", "post", "patch", "delete"} {
			rawOp, ok := methods[method]
			if !ok {
				continue
			}
			op, err := compileOp(root, strings.ToUpper(method), path, rawOp)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", strings.ToUpper(method), path, err)
			}
			ops = append(ops, op)
		}
	}
	if len(ops) == 0 {
		return nil, fmt.Errorf("upload description has no operations")
	}
	return &catalog{ops: ops}, nil
}

func compileOp(root map[string]any, method, path string, raw any) (Operation, error) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return Operation{}, fmt.Errorf("operation is not an object")
	}
	op := Operation{Method: method, Path: path, queryAllowed: map[string]bool{}}
	if params, ok := obj["parameters"].([]any); ok {
		for _, item := range params {
			p, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if p["in"] != "query" {
				continue
			}
			name, _ := p["name"].(string)
			if name == "" {
				continue
			}
			op.queryAllowed[name] = true
			if req, _ := p["required"].(bool); req {
				op.queryNeed = append(op.queryNeed, name)
			}
		}
	}
	body, required, err := requestSchema(root, obj["requestBody"])
	if err != nil {
		return Operation{}, err
	}
	op.body = body
	op.bodyRequired = required
	return op, nil
}

func requestSchema(root map[string]any, raw any) (*sjs.Schema, bool, error) {
	if raw == nil {
		return nil, false, nil
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, false, fmt.Errorf("requestBody is not an object")
	}
	required, _ := obj["required"].(bool)
	content, _ := obj["content"].(map[string]any)
	media, _ := content["application/json"].(map[string]any)
	if media == nil {
		return nil, required, nil
	}
	schema, ok := media["schema"]
	if !ok {
		return nil, required, nil
	}
	resolved := resolveRefs(root, schema)
	compiled, err := compileSchema(resolved)
	if err != nil {
		return nil, false, err
	}
	return compiled, required, nil
}

func resolveRefs(root map[string]any, node any) any {
	switch n := node.(type) {
	case map[string]any:
		if ref, ok := n["$ref"].(string); ok && len(n) == 1 {
			return resolveRefs(root, pointer(root, ref))
		}
		out := make(map[string]any, len(n))
		for k, v := range n {
			out[k] = resolveRefs(root, v)
		}
		return out
	case []any:
		out := make([]any, len(n))
		for i, v := range n {
			out[i] = resolveRefs(root, v)
		}
		return out
	default:
		return node
	}
}

func pointer(root map[string]any, ref string) any {
	ref = strings.TrimPrefix(ref, "#/")
	var cur any = root
	if ref == "" {
		return cur
	}
	for _, part := range strings.Split(ref, "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = obj[part]
	}
	return cur
}

func compileSchema(schema any) (*sjs.Schema, error) {
	obj, ok := schema.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("schema is not an object")
	}
	obj["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	obj["$id"] = "https://haiven.dev/studio/upload-v0/request.json"
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	doc, err := sjs.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	c := sjs.NewCompiler()
	const id = "https://haiven.dev/studio/upload-v0/request.json"
	if err := c.AddResource(id, doc); err != nil {
		return nil, err
	}
	return c.Compile(id)
}
