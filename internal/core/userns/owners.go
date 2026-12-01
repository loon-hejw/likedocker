// Package userns translates OCI file owners for root-managed, writable images.
package userns

import "fmt"

const (
	ImageBase  = 100000
	ImageCount = 65536
	TaskUID    = 1000
)

func HostOwner(id, taskOwner int) (int, error) {
	return mapOwner(id, TaskUID, taskOwner)
}

func mapOwner(id, guestID, hostID int) (int, error) {
	if id < 0 || id >= ImageCount {
		return 0, fmt.Errorf("OCI owner %d exceeds the sandbox ID range", id)
	}
	if id == guestID {
		return hostID, nil
	}
	return ImageBase + id, nil
}

func ImageOwner(id, taskOwner int) (int, error) {
	if id == taskOwner {
		return TaskUID, nil
	}
	if id < ImageBase || id >= ImageBase+ImageCount {
		return 0, fmt.Errorf("unmapped owner %d in private image layer", id)
	}
	return id - ImageBase, nil
}
