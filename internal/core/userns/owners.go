// Package userns translates OCI file owners for root-managed, writable images.
package userns

import "fmt"

// ServiceUID owns data volumes created for locally managed isolated services.
const ServiceUID = 65534

const (
	ImageBase  = 100000
	ImageCount = 65536
	TaskUID    = 1000
)

func HostOwner(id, taskOwner int) (int, error) {
	return mapOwner(id, TaskUID, taskOwner)
}

// ServiceOwner maps namespace root to nobody while preserving the image's other numeric IDs.
func ServiceOwner(id, _ int) (int, error) {
	return mapOwner(id, 0, ServiceUID)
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
