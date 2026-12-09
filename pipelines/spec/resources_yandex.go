package spec

// DiskBlockSize preserves explicit settings; otherwise large network disks use
// the smallest documented physical block size that can address their capacity.
func DiskBlockSize(gb, explicit int) int {
	if explicit != 0 {
		return explicit
	}
	block := 4096
	for gb > block*2 && block < 131072 {
		block *= 2
	}
	return block
}
