package provider

import (
	"context"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"gopkg.in/yaml.v3"
)

// TestAPICoverage keeps the provider in step with the SolidPing API.
//
// api/openapi.yaml is the spec of SOLIDPING_VERSION (GNUmakefile, bumped by Renovate; `make api`
// downloads it). api/coverage.yaml classifies each of its operations: managed by a resource or a
// data source, skipped with a reason, or a known gap. Each request field of an operation a
// resource manages must be one of its attributes (the snake_case form of the field), renamed, or
// skipped with a reason.
//
// The test fails on what nobody has decided about yet: an operation or a request field the spec
// gained, an entry that names something the spec or the provider no longer has. Known gaps are
// listed in the output and do not fail it.
func TestAPICoverage(t *testing.T) {
	spec := loadAPISpec(t, "../../api/openapi.yaml")
	cov := loadCoverage(t, "../../api/coverage.yaml")
	schemas := providerAttributes(t)

	var problems []string

	fail := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	// Where each operation is classified: by any number of types, or else once as skipped or gap.
	where := map[string]string{}
	classify := func(op, place string) {
		prev, seen := where[op]
		if seen && (!strings.HasPrefix(prev, "covered:") || !strings.HasPrefix(place, "covered:")) {
			fail("%s is classified twice in api/coverage.yaml: %s and %s", op, prev, place)
		}

		where[op] = place

		if _, ok := spec.ops[op]; !ok {
			fail("%s (%s) is not an operation of api/openapi.yaml: remove it from api/coverage.yaml", op, place)
		}
	}

	for typ, ops := range cov.Covered {
		if _, ok := schemas[typ]; !ok {
			fail("api/coverage.yaml: covered type %s is not a resource or data source of the provider", typ)
		}

		for _, op := range ops {
			classify(op, "covered:"+typ)
		}
	}

	for _, group := range cov.Skipped {
		if strings.TrimSpace(group.Reason) == "" {
			fail("api/coverage.yaml: a skipped group has no reason")
		}

		for _, op := range group.Operations {
			classify(op, "skipped")
		}
	}

	var gaps []string

	for _, group := range cov.Gaps {
		for _, op := range group.Operations {
			classify(op, "gap")
			gaps = append(gaps, fmt.Sprintf("%s (%s)", op, group.Note))
		}
	}

	for _, op := range spec.sortedOps() {
		if _, ok := where[op]; !ok {
			o := spec.ops[op]
			fail("%s (%s %s) is not classified in api/coverage.yaml: manage it with a resource or a "+
				"data source, or list it under skipped (with a reason) or gaps", op, o.method, o.path)
		}
	}

	// Request fields of the write operations each resource manages.
	for typ, ops := range cov.Covered {
		if strings.HasPrefix(typ, "data.") {
			continue
		}

		attrs := schemas[typ]
		rules := cov.Fields[typ]

		seen := map[string]bool{}

		for _, op := range ops {
			for _, field := range spec.ops[op].fields {
				if seen[field] {
					continue
				}

				seen[field] = true

				attr := snakeCase(field)
				if renamed, ok := rules.Rename[field]; ok {
					attr = renamed
				}

				if _, ok := rules.Skip[field]; ok {
					continue
				}

				if note, ok := rules.Gaps[field]; ok {
					if attrs[attr] {
						fail("%s: %s is listed as a gap but attribute %q exists: remove it from fields.%s.gaps "+
							"in api/coverage.yaml", typ, field, attr, typ)
					}

					gaps = append(gaps, fmt.Sprintf("%s.%s (%s)", typ, field, note))

					continue
				}

				if !attrs[attr] {
					fail("%s: request field %q of %s has no attribute %q: add it, or rename, skip or "+
						"list it as a gap under fields.%s in api/coverage.yaml", typ, field, op, attr, typ)
				}
			}
		}

		for field, attr := range rules.Rename {
			if !attrs[attr] {
				fail("api/coverage.yaml: %s renames %s to %q, which is not one of its attributes", typ, field, attr)
			}
		}
	}

	for typ := range cov.Fields {
		if _, ok := cov.Covered[typ]; !ok {
			fail("api/coverage.yaml: fields.%s names a type that covers no operation", typ)
		}
	}

	sort.Strings(gaps)

	for _, gap := range gaps {
		t.Logf("known gap: %s", gap)
	}

	sort.Strings(problems)

	for _, p := range problems {
		t.Error(p)
	}
}

type coverageFile struct {
	Covered map[string][]string `yaml:"covered"`
	Skipped []struct {
		Reason     string   `yaml:"reason"`
		Operations []string `yaml:"operations"`
	} `yaml:"skipped"`
	Gaps []struct {
		Note       string   `yaml:"note"`
		Operations []string `yaml:"operations"`
	} `yaml:"gaps"`
	Fields map[string]struct {
		Rename map[string]string `yaml:"rename"`
		Skip   map[string]string `yaml:"skip"`
		Gaps   map[string]string `yaml:"gaps"`
	} `yaml:"fields"`
}

func loadCoverage(t *testing.T, path string) *coverageFile {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var cov coverageFile

	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)

	if err := dec.Decode(&cov); err != nil {
		t.Fatalf("%s: %v", path, err)
	}

	return &cov
}

type apiOperation struct {
	method string
	path   string
	fields []string // top-level properties of the JSON request body
}

type apiSpec struct {
	ops     map[string]apiOperation
	schemas map[string]map[string]any
}

func (s *apiSpec) sortedOps() []string {
	ops := make([]string, 0, len(s.ops))
	for op := range s.ops {
		ops = append(ops, op)
	}

	sort.Strings(ops)

	return ops
}

func loadAPISpec(t *testing.T, path string) *apiSpec {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run `make api`)", err)
	}

	var doc struct {
		Paths      map[string]map[string]map[string]any `yaml:"paths"`
		Components struct {
			Schemas map[string]map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}

	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}

	spec := &apiSpec{ops: map[string]apiOperation{}, schemas: doc.Components.Schemas}

	for p, item := range doc.Paths {
		for method, op := range item {
			if !slices.Contains([]string{"get", "post", "put", "patch", "delete"}, method) {
				continue
			}

			id, _ := op["operationId"].(string)
			if id == "" {
				t.Fatalf("%s %s has no operationId", method, p)
			}

			spec.ops[id] = apiOperation{
				method: strings.ToUpper(method),
				path:   p,
				fields: spec.requestFields(op),
			}
		}
	}

	return spec
}

func (s *apiSpec) requestFields(op map[string]any) []string {
	body, _ := op["requestBody"].(map[string]any)
	content, _ := body["content"].(map[string]any)
	media, _ := content["application/json"].(map[string]any)
	schema, _ := media["schema"].(map[string]any)

	props := map[string]bool{}
	s.collectProperties(schema, props, 0)

	fields := make([]string, 0, len(props))
	for f := range props {
		fields = append(fields, f)
	}

	sort.Strings(fields)

	return fields
}

func (s *apiSpec) collectProperties(schema map[string]any, into map[string]bool, depth int) {
	if schema == nil || depth > 10 {
		return
	}

	if ref, ok := schema["$ref"].(string); ok {
		s.collectProperties(s.schemas[ref[strings.LastIndex(ref, "/")+1:]], into, depth+1)
	}

	if all, ok := schema["allOf"].([]any); ok {
		for _, sub := range all {
			m, _ := sub.(map[string]any)
			s.collectProperties(m, into, depth+1)
		}
	}

	if props, ok := schema["properties"].(map[string]any); ok {
		for name := range props {
			into[name] = true
		}
	}
}

// providerAttributes maps each resource type, and each data source type prefixed with "data.",
// to the set of its top-level attribute and block names.
func providerAttributes(t *testing.T) map[string]map[string]bool {
	t.Helper()

	ctx := context.Background()
	p := New("test")().(*solidpingProvider)
	out := map[string]map[string]bool{}

	for _, newResource := range p.Resources(ctx) {
		r := newResource()

		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "solidping"}, &meta)

		var sch resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &sch)

		attrs := map[string]bool{}
		collectAttributes(sch.Schema.Attributes, sch.Schema.Blocks, attrs)
		out[meta.TypeName] = attrs
	}

	for _, newDataSource := range p.DataSources(ctx) {
		d := newDataSource()

		var meta datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "solidping"}, &meta)

		out["data."+meta.TypeName] = map[string]bool{}
	}

	return out
}

// collectAttributes adds the names of the attributes and blocks, nested ones included: the request
// fields of a sub-collection (the dependencies of a check, the resources of a section) are the
// attributes of a nested object.
func collectAttributes(attrs map[string]rschema.Attribute, blocks map[string]rschema.Block, into map[string]bool) {
	for name, a := range attrs {
		into[name] = true

		switch n := a.(type) {
		case rschema.ListNestedAttribute:
			collectAttributes(n.NestedObject.Attributes, nil, into)
		case rschema.SetNestedAttribute:
			collectAttributes(n.NestedObject.Attributes, nil, into)
		case rschema.MapNestedAttribute:
			collectAttributes(n.NestedObject.Attributes, nil, into)
		case rschema.SingleNestedAttribute:
			collectAttributes(n.Attributes, nil, into)
		}
	}

	for name, b := range blocks {
		into[name] = true

		switch n := b.(type) {
		case rschema.ListNestedBlock:
			collectAttributes(n.NestedObject.Attributes, n.NestedObject.Blocks, into)
		case rschema.SetNestedBlock:
			collectAttributes(n.NestedObject.Attributes, n.NestedObject.Blocks, into)
		case rschema.SingleNestedBlock:
			collectAttributes(n.Attributes, n.Blocks, into)
		}
	}
}

// snakeCase turns an API field name (checkGroupUid) into an attribute name (check_group_uid).
func snakeCase(s string) string {
	var b strings.Builder

	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}

			b.WriteRune(unicode.ToLower(r))

			continue
		}

		b.WriteRune(r)
	}

	return b.String()
}
