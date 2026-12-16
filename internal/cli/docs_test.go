package cli

import (
	"reflect"
	"testing"
)

// list and search read only the pages linked from the portal; --page reads
// any page by name, without naming the unlinked ones here.
func TestPagesFor(t *testing.T) {
	got, err := pagesFor("")
	if err != nil || !reflect.DeepEqual(got, []string{"cloudgaming", "webapp"}) {
		t.Fatalf("all pages: %v %v", got, err)
	}
	got, err = pagesFor("another-page")
	if err != nil || !reflect.DeepEqual(got, []string{"another-page"}) {
		t.Fatalf("a page by name: %v %v", got, err)
	}
	for _, bad := range []string{"../x", "a/b", "Web App"} {
		if _, err := pagesFor(bad); err == nil {
			t.Fatalf("%q was accepted", bad)
		}
	}
}
