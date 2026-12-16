package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func fieldsOut(t *testing.T, fields []string, v string) (string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	p := &Printer{Out: &out, Err: &errOut, Fields: fields}
	if err := p.JSON(json.RawMessage(v)); err != nil {
		t.Fatal(err)
	}
	var compact bytes.Buffer
	_ = json.Compact(&compact, out.Bytes())
	return compact.String(), errOut.String()
}

func TestFields(t *testing.T) {
	cases := []struct{ in, want string }{
		// rows of a list; the other fields stay
		{`{"purchases":[{"id":1,"amount":300,"note":"x"}],"next":"1"}`, `{"next":"1","purchases":[{"amount":300,"id":1}]}`},
		// one object inside
		{`{"purchase":{"id":1,"amount":300,"note":"x"}}`, `{"purchase":{"amount":300,"id":1}}`},
		// a plain object
		{`{"id":1,"amount":300,"note":"x"}`, `{"amount":300,"id":1}`},
		// an array of objects
		{`[{"id":1,"note":"x"}]`, `[{"id":1}]`},
	}
	for _, c := range cases {
		if got, _ := fieldsOut(t, []string{"id", "amount"}, c.in); got != c.want {
			t.Errorf("%s: got %s, want %s", c.in, got, c.want)
		}
	}
	// no field matched: a warning names the fields there are
	if _, warn := fieldsOut(t, []string{"nope"}, `{"purchases":[{"id":1,"amount":3}]}`); !strings.Contains(warn, "fields: amount,id") {
		t.Errorf("warning %q", warn)
	}
}
