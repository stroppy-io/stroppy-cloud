package provider

import "github.com/stroppy-io/stroppy-cloud/pipelines/spec"

// CatalogEntry is what the profile forms show of a cloud: its title, the
// schemas of its settings and credentials and where it places machines.
type CatalogEntry struct {
	Kind              Kind
	Title             string
	SettingsSchema    string
	CredentialsSchema string
	// Locations are zones (yandex) or regions (aws), in order of preference.
	Locations []Location
}

// Location is a zone or a region with its title.
type Location struct {
	ID    string
	Title string
}

// Catalog lists every cloud a profile may name.
//
//nolint:gosec // schema ids, not credentials
func Catalog() []CatalogEntry {
	return []CatalogEntry{
		{
			Kind: KindYandex, Title: "Yandex Cloud",
			SettingsSchema: "provider.yandex.settings@1", CredentialsSchema: "provider.yandex.credentials@1",
			Locations: yandexLocations(),
		},
		{
			Kind: KindAWS, Title: "Amazon Web Services",
			SettingsSchema: "provider.aws.settings@1", CredentialsSchema: "provider.aws.credentials@1",
			Locations: []Location{
				{ID: "eu-central-1", Title: "Europe (Frankfurt)"},
				{ID: "eu-west-1", Title: "Europe (Ireland)"},
				{ID: "eu-north-1", Title: "Europe (Stockholm)"},
				{ID: "us-east-1", Title: "US East (N. Virginia)"},
				{ID: "us-east-2", Title: "US East (Ohio)"},
				{ID: "us-west-2", Title: "US West (Oregon)"},
				{ID: "ap-southeast-1", Title: "Asia Pacific (Singapore)"},
				{ID: "ap-northeast-1", Title: "Asia Pacific (Tokyo)"},
			},
		},
	}
}

// yandexLocations are the zones a profile may name, the recommended first:
// a placement without explicit zones takes the profile's zone and the next
// ones from here.
func yandexLocations() []Location {
	zones := spec.YandexZoneChoices()

	locations := make([]Location, 0, len(zones))
	for index, zone := range zones {
		title := zone
		if index == 0 {
			title += " (recommended)"
		}

		locations = append(locations, Location{ID: zone, Title: title})
	}

	return locations
}
