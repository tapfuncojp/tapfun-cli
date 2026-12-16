package output

import (
	"encoding/json"
	"sort"
	"strings"
)

// project keeps only the given fields of a result (--fields), so that an
// agent reads less. It picks the rows to cut down like this:
//   - an array of objects: each object
//   - an object with lists in it ({"purchases":[...],"next":...}): the objects
//     in those lists; the other fields stay
//   - an object holding one object ({"purchase":{...}}): that object
//   - any other object: the object itself
//
// It also returns the field names that exist where it cut, for a hint when
// none of the requested ones did.
func project(v any, fields []string) (any, []string, bool) {
	keep := map[string]bool{}
	for _, f := range fields {
		keep[f] = true
	}
	seen := map[string]bool{}
	matched := false
	cut := func(m map[string]any) map[string]any {
		out := map[string]any{}
		for k, val := range m {
			seen[k] = true
			if keep[k] {
				out[k] = val
				matched = true
			}
		}
		return out
	}
	rows := func(a []any) ([]any, bool) {
		out := make([]any, 0, len(a))
		objects := false
		for _, x := range a {
			if m, ok := x.(map[string]any); ok {
				out = append(out, cut(m))
				objects = true
			} else {
				out = append(out, x)
			}
		}
		return out, objects
	}

	switch t := v.(type) {
	case []any:
		out, _ := rows(t)
		v = out
	case map[string]any:
		lists := false
		for k, val := range t {
			if a, ok := val.([]any); ok {
				if out, objects := rows(a); objects {
					t[k] = out
					lists = true
				}
			}
		}
		if !lists {
			if len(t) == 1 {
				for k, val := range t {
					if inner, ok := val.(map[string]any); ok {
						t[k] = cut(inner)
						break
					}
					v = cut(t)
				}
			} else {
				v = cut(t)
			}
		}
	}
	names := make([]string, 0, len(seen))
	for k := range seen {
		names = append(names, k)
	}
	sort.Strings(names)
	return v, names, matched
}

// projectJSON applies Fields to v. It returns v unchanged when no fields are set.
func (p *Printer) projectJSON(v any) any {
	if len(p.Fields) == 0 {
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return v
	}
	out, names, matched := project(generic, p.Fields)
	if !matched && len(names) > 0 {
		p.Warn("none of --fields %s is in the result; fields: %s", strings.Join(p.Fields, ","), strings.Join(names, ","))
	}
	return out
}
