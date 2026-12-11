// Package paging bounds the pages of the server's lists: the largest page a
// client may ask for, and the limit a list query runs with.
package paging

// Largest is the largest page a list hands out.
const Largest = 200

// Default is the page a list hands out when the client names none.
const Default = 50

// Of is the page a client asked for: fallback when the request is not a page
// size (not positive, or above Largest).
func Of(limit, fallback int) int {
	if limit <= 0 || limit > Largest {
		return fallback
	}

	return limit
}

// Probe is the limit a list query runs with. A handler asked for a page asks
// the store for one row more, to learn whether a next page exists: that row
// past the page is still the largest page's query, not a broken request.
func Probe(limit, fallback int) int {
	if limit <= 0 || limit > Largest+1 {
		return fallback
	}

	return limit
}
