package cluster

import (
	"context"
	"testing"

	"github.com/hejw/likedocker/internal/core/taskstate"
	"github.com/hejw/likedocker/internal/driver/microvm"
)

type stoppedDisks struct {
	workerDisks
	disk    *microvm.Task
	removed bool
}

func (d *stoppedDisks) Inspect(string, string) (*microvm.Task, error) { return d.disk, nil }

func (d *stoppedDisks) Remove(context.Context, string) error {
	d.removed = true
	d.disk = nil
	return nil
}

func TestWorkerVerifiesDiskBeforeRemoval(t *testing.T) {
	task := Task{ID: "fixture", Spec: Spec{Storage: "nfs", CPUs: 1, Memory: 512, Disk: 2}}
	disk := &microvm.Task{ClusterManaged: true, State: taskstate.Stopped, Storage: "nfs", CPUs: 1, Memory: 512, Disk: 2}
	disks := &stoppedDisks{disk: disk}
	w := worker{disks: disks}
	disk.Memory = 256
	cmd := command{Op: opRemove, Task: task}
	if o := w.apply(t.Context(), cmd); o.State != taskstate.Unknown || o.Error == "" || disks.removed {
		t.Fatalf("mismatched manifest: %+v", o)
	}
	disk.Memory = 512
	if o := w.apply(t.Context(), cmd); o.State != taskstate.Absent || o.Error != "" || !disks.removed {
		t.Fatalf("verified removal: %+v", o)
	}
}
