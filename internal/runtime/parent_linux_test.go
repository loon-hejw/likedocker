package runtime

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"

	"github.com/hejw/likedocker/internal/cgroups"
	"github.com/hejw/likedocker/internal/core/storage"
	"github.com/hejw/likedocker/internal/network"
	"github.com/hejw/likedocker/internal/state"
)

func TestBuildInitCommandSetsNamespaceFlags(t *testing.T) {
	cmd := buildInitCommand(ContainerSpec{Args: []string{"/bin/true"}}, "", nil)
	const required = syscall.CLONE_NEWUTS | syscall.CLONE_NEWPID | syscall.CLONE_NEWNS | syscall.CLONE_NEWNET | syscall.CLONE_NEWIPC
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.Cloneflags&required != required {
		t.Fatalf("init command missing namespaces: %+v", cmd.SysProcAttr)
	}
}

// The helper stands in for init in an unprivileged test. Its only input is the readiness pipe.
func TestStartupChild(t *testing.T) {
	marker := os.Getenv("TEST_LIKEDOCKER_STARTUP_MARKER")
	if marker == "" {
		return
	}
	pipe := os.NewFile(syncFD, "sync")
	if err := waitForParent(pipe); err != nil {
		os.Exit(2)
	}
	if err := os.WriteFile(marker, []byte("released"), 0600); err != nil {
		os.Exit(3)
	}
	os.Exit(0)
}

func TestStartupRollsBackBeforeRelease(t *testing.T) {
	for _, stage := range []string{"network", "partial network", "network cleanup", "initial save", "release", "exit save", "success"} {
		t.Run(stage, func(t *testing.T) {
			st := state.NewStore(t.TempDir())
			marker := filepath.Join(t.TempDir(), "ran")
			failure := errors.New(stage)
			cleanupFailure := errors.New("cannot remove port mapping")
			partial := network.Result{IP: "172.18.0.2", HostVeth: "lkh12345678", Ports: []network.PortMapping{{Host: 8080, Container: 80}}}
			var child *exec.Cmd
			var order []string
			var ops startupOps
			ops.command = func(_ ContainerSpec, _ string, pipe *os.File) *exec.Cmd {
				child = exec.Command(os.Args[0], "-test.run=^TestStartupChild$")
				child.Env = append(os.Environ(), "TEST_LIKEDOCKER_STARTUP_MARKER="+marker)
				child.ExtraFiles = []*os.File{pipe}
				return child
			}
			ops.network = func(_ string, _ network.Request) (*network.Result, error) {
				order = append(order, "network")
				if stage == "network" {
					return nil, failure
				}
				if stage == "partial network" || stage == "network cleanup" {
					return &partial, failure
				}
				return &network.Result{}, nil
			}
			ops.teardown = func(_, _, veth, ip string, ports []network.PortMapping) error {
				order = append(order, "teardown")
				if child.ProcessState == nil {
					t.Error("teardown started before child was reaped")
				}
				if stage == "partial network" || stage == "network cleanup" {
					if veth != partial.HostVeth || ip != partial.IP || !reflect.DeepEqual(ports, partial.Ports) {
						t.Fatalf("lost partial network during rollback: %s %s %v", veth, ip, ports)
					}
				}
				if stage == "network cleanup" {
					return cleanupFailure
				}
				return nil
			}
			ops.save = func(c *state.Container) error {
				label := "initial save"
				if c.Status == state.StatusExited {
					label = "exit save"
				}
				order = append(order, label)
				if label == stage {
					return failure
				}
				return st.Save(c)
			}
			ops.release = func(w *os.File) error {
				order = append(order, "release")
				if stage == "release" {
					return failure
				}
				_, err := w.Write([]byte{syncReady})
				return err
			}
			id, err := startContainer(st, ContainerSpec{Args: []string{"probe"}}, ops)
			if stage == "success" && err != nil {
				t.Fatal(err)
			}
			if stage != "success" && !errors.Is(err, failure) {
				t.Fatalf("got %v", err)
			}
			_, ran := os.Stat(marker)
			if stage == "network cleanup" {
				record, loadErr := st.Load(id)
				if !errors.Is(err, cleanupFailure) || !errors.Is(ran, os.ErrNotExist) || loadErr != nil {
					t.Fatalf("failed rollback: %q %v %v %v", id, err, ran, loadErr)
				}
				if record.Status != state.StatusExited || record.IP != partial.IP || record.HostVeth != partial.HostVeth || !reflect.DeepEqual(record.Ports, partial.Ports) {
					t.Fatalf("incomplete cleanup record: %+v", record)
				}
				return
			}
			if stage == "exit save" || stage == "success" {
				if ran != nil || id == "" || !reflect.DeepEqual(order, []string{"network", "initial save", "release", "exit save"}) {
					t.Fatalf("committed run %q %v %v", id, ran, order)
				}
			} else {
				dirs, err := os.ReadDir(filepath.Join(st.Root, "containers"))
				if err != nil || len(dirs) != 0 || id != "" || !errors.Is(ran, os.ErrNotExist) {
					t.Fatalf("rollback: %q, %v, %v, %v", id, dirs, ran, err)
				}
				if stage != "network" && order[len(order)-1] != "teardown" {
					t.Fatalf("cleanup order %v", order)
				}
			}
		})
	}
}

func TestStartupCleansRejectedLimit(t *testing.T) {
	st := state.NewStore(t.TempDir())
	root := t.TempDir()
	control := filepath.Join(root, "cgroup.subtree_control")
	if err := os.WriteFile(control, []byte("pids"), 0644); err != nil {
		t.Fatal(err)
	}
	group := func(id string) (*cgroups.Cgroup, error) { return cgroups.NewAt(root, id) }
	id, err := startContainer(st, ContainerSpec{Args: []string{"probe"}, CPU: "NaN"}, startupOps{group: group})
	if err == nil || id != "" {
		t.Fatalf("unexpected result %q %v", id, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].IsDir() {
		t.Fatalf("cgroup cleanup: %v %v", entries, err)
	}
	if data, err := os.ReadFile(control); err != nil || string(data) != "pids" {
		t.Fatalf("rejected limit changed delegated controllers: %q %v", data, err)
	}
	entries, err = os.ReadDir(filepath.Dir(storage.ContainerDir(st.Root, "example")))
	if err != nil || len(entries) != 0 {
		t.Fatalf("container cleanup: %v %v", entries, err)
	}
}
