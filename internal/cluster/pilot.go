package cluster

import (
	"log"
	"os"
	"sync/atomic"
)

var pilotEnabled = os.Getenv("LIKEDOCKER_PILOT_METRICS") == "1"
var activeReconciles atomic.Int64

func observeReconcile() func() {
	if !pilotEnabled {
		return func() {}
	}
	log.Printf("pilot_reconcile_active=%d", activeReconciles.Add(1))
	return func() { activeReconciles.Add(-1) }
}
