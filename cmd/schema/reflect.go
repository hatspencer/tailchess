// A small JSON Schema reflector: enough of draft 2020-12 to describe the result types of the
// commands that support --json, generated from the Go types so the schema cannot drift from
// what is emitted.
//
// Adapting the template: nothing to change unless your results use types this does not cover
// (maps of structs, interfaces); extend schemaOf for them.
//
// Rules, so a reader of a schema knows what a field promises:
//   - a field is required unless its json tag says omitempty
//   - a struct allows no other properties, so a consumer learns about a new field from the
//     schema rather than from a surprise
//   - a slice may be null, because a nil Go slice encodes as null
//   - time.Time is a date-time string
package schemacmd

import (
	"reflect"
	"strings"
	"time"
)

// Schema is one JSON Schema node. Fields are ordered for a stable encoding; maps would be
// sorted by encoding/json anyway, but a struct keeps "type" first, which reads better.
type Schema struct {
	Schema               string      `json:"$schema,omitempty"`
	ID                   string      `json:"$id,omitempty"`
	Title                string      `json:"title,omitempty"`
	Type                 any         `json:"type,omitempty"`
	Format               string      `json:"format,omitempty"`
	Properties           *Properties `json:"properties,omitempty"`
	Required             []string    `json:"required,omitempty"`
	AdditionalProperties any         `json:"additionalProperties,omitempty"`
	Items                *Schema     `json:"items,omitempty"`
}

// Properties keeps the struct's field order, which is the order a reader expects.
type Properties struct {
	Names  []string
	Values map[string]*Schema
}

// MarshalJSON writes the properties in field order.
func (p *Properties) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	b.WriteByte('{')
	for i, n := range p.Names {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := marshal(n)
		if err != nil {
			return nil, err
		}
		v, err := marshal(p.Values[n])
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return []byte(b.String()), nil
}

var timeType = reflect.TypeOf(time.Time{})

// Of is the schema of v's type.
func Of(v any) *Schema {
	return schemaOf(reflect.TypeOf(v))
}

func schemaOf(t reflect.Type) *Schema {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == timeType {
		return &Schema{Type: "string", Format: "date-time"}
	}
	switch t.Kind() {
	case reflect.Bool:
		return &Schema{Type: "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return &Schema{Type: "integer"}
	case reflect.Float32, reflect.Float64:
		return &Schema{Type: "number"}
	case reflect.String:
		return &Schema{Type: "string"}
	case reflect.Slice, reflect.Array:
		return &Schema{Type: []string{"array", "null"}, Items: schemaOf(t.Elem())}
	case reflect.Map:
		return &Schema{Type: "object", AdditionalProperties: schemaOf(t.Elem())}
	case reflect.Struct:
		return structSchema(t)
	}
	// interface{} and anything else: no constraint.
	return &Schema{}
}

func structSchema(t reflect.Type) *Schema {
	s := &Schema{Type: "object", Properties: &Properties{Values: map[string]*Schema{}}, AdditionalProperties: false}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
				walk(f.Type)
				continue
			}
			if name == "" {
				name = f.Name
			}
			s.Properties.Names = append(s.Properties.Names, name)
			s.Properties.Values[name] = schemaOf(f.Type)
			if !strings.Contains(","+opts+",", ",omitempty,") {
				s.Required = append(s.Required, name)
			}
		}
	}
	walk(t)
	return s
}
