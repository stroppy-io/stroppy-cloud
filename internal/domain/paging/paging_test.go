package paging

import "testing"

func TestOf(t *testing.T) {
	t.Parallel()

	// Of is the page a client asked for; a request that is not a page size
	// gets the fallback.
	for _, tc := range []struct {
		name     string
		limit    int
		fallback int
		want     int
	}{
		{name: "the page asked for", limit: 30, fallback: 50, want: 30},
		{name: "the largest page", limit: Largest, fallback: 50, want: Largest},
		{name: "zero is not a size", limit: 0, fallback: 50, want: 50},
		{name: "negative is not a size", limit: -1, fallback: 50, want: 50},
		{name: "above the largest page", limit: Largest + 1, fallback: 50, want: 50},
		{name: "the fallback is the caller's", limit: 0, fallback: 20, want: 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := Of(tc.limit, tc.fallback); got != tc.want {
				t.Fatalf("Of(%d, %d) = %d, want %d", tc.limit, tc.fallback, got, tc.want)
			}
		})
	}
}

// Probe is the limit a list query runs with: a handler that was asked for the
// largest page asks the store for one row more to learn whether a next page
// exists. That one row past the page is a page, not a broken request: a store
// that answered it with the first page again ended every list at it.
func TestProbe(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		limit    int
		fallback int
		want     int
	}{
		{name: "a page and its probe", limit: 51, fallback: 50, want: 51},
		{name: "the largest page and its probe", limit: Largest + 1, fallback: 50, want: Largest + 1},
		{name: "the page itself", limit: Largest, fallback: 50, want: Largest},
		{name: "zero is not a size", limit: 0, fallback: 50, want: 50},
		{name: "negative is not a size", limit: -1, fallback: 50, want: 50},
		{name: "two past the page is not a size", limit: Largest + 2, fallback: 50, want: 50},
		{name: "the fallback is the caller's", limit: 0, fallback: 51, want: 51},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := Probe(tc.limit, tc.fallback); got != tc.want {
				t.Fatalf("Probe(%d, %d) = %d, want %d", tc.limit, tc.fallback, got, tc.want)
			}
		})
	}
}
