package spec

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// YandexProfile is the part of the provider's settings the interpreter
// reads: the folder the run's resources live in and the zone.
type YandexProfile struct {
	CloudID  string `json:"cloud_id"`
	FolderID string `json:"folder_id"`
	Zone     string `json:"zone"`
}

// ErrYandexFolder is settings without the folder the run's resources live in.
var ErrYandexFolder = errors.New("yandex settings: folder_id is required")

// YandexProfileOf reads the provider settings; a Yandex run names its folder.
func YandexProfileOf(settings json.RawMessage) (YandexProfile, error) {
	var profile YandexProfile

	if len(settings) > 0 {
		if err := json.Unmarshal(settings, &profile); err != nil {
			return YandexProfile{}, fmt.Errorf("yandex settings: %w", err)
		}
	}

	if profile.FolderID == "" {
		return YandexProfile{}, ErrYandexFolder
	}

	return profile, nil
}

// YandexZoneChoices orders the catalog's zones for implicit placement.
func YandexZoneChoices() []string {
	return []string{"ru-central1-d", "ru-central1-e", "ru-central1-a", "ru-central1-b"}
}

var ErrYandexPlacement = errors.New("invalid Yandex placement")

// YandexPlacement uses explicit profile zones or the profile's primary
// zone followed by the next choices from the product catalog.
func YandexPlacement(settings json.RawMessage, primary string, count int) ([]string, error) {
	choices := YandexZoneChoices()
	if count < 1 || count > len(choices) {
		return nil, fmt.Errorf("%w: zone count %d", ErrYandexPlacement, count)
	}

	var profile struct {
		Zones []string `json:"zones"`
	}

	if len(settings) > 0 {
		if err := json.Unmarshal(settings, &profile); err != nil {
			return nil, fmt.Errorf("decode placement: %w", err)
		}
	}

	zones := profile.Zones
	if len(zones) == 0 {
		zones = []string{primary}

		for _, zone := range choices {
			if zone != primary && len(zones) < count {
				zones = append(zones, zone)
			}
		}
	}

	if len(zones) < count {
		return nil, fmt.Errorf("%w: needs %d distinct physical zones", ErrYandexPlacement, count)
	}

	seen := map[string]bool{}
	for _, zone := range zones {
		if !slices.Contains(choices, zone) || seen[zone] {
			return nil, fmt.Errorf("%w: invalid or repeated zone %q", ErrYandexPlacement, zone)
		}

		seen[zone] = true
	}

	return zones[:count], nil
}

// YC disk types used by the product catalog.
const (
	YandexDiskSSD           = "network-ssd"
	YandexDiskHDD           = "network-hdd"
	YandexDiskNonreplicated = "network-ssd-nonreplicated"
	YandexDiskUltra         = "network-ssd-io-m3"
)

// The write ceilings of YC network disks (compute/concepts/limits): a VM
// writes at most 100 MB/s per vCPU and 1 GB/s in all, a nonreplicated disk
// 82 MB/s per allocation block.
const (
	YandexVMWriteMBPerVCPU          = 100
	YandexVMWriteMBMax              = 1000
	YandexNonreplicatedBlockWriteMB = 82
)

// DiskAllocation is the catalog's minimum and allocation step in GiB.
type DiskAllocation struct {
	MinGB  int
	StepGB int
}

// YandexDiskAllocation gives the product's allocation policy for a physical
// YC disk type. An unknown type has no allocation policy.
func YandexDiskAllocation(kind string) DiskAllocation {
	const standardGB, fastGB = 4, 93

	switch kind {
	case YandexDiskSSD, YandexDiskHDD:
		return DiskAllocation{MinGB: standardGB, StepGB: standardGB}
	case YandexDiskNonreplicated, YandexDiskUltra:
		return DiskAllocation{MinGB: fastGB, StepGB: fastGB}
	default:
		return DiskAllocation{}
	}
}
