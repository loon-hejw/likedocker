package cmd

import (
	"fmt"

	"github.com/hejw/likedocker/internal/network"
	"github.com/hejw/likedocker/internal/runtime"
	"github.com/hejw/likedocker/internal/volume"
	"github.com/spf13/cobra"
)

var (
	runHostname    string
	runImage       string
	runMemory      string
	runCPU         string
	runName        string
	runDetach      bool
	runNetwork     string
	runPublish     []string
	runVolumes     []string
	runPrivileged  bool
)

// validateRunArgs rejects the one impossible combination: no command and no
// image to take an entrypoint from. With an image, an empty command falls back
// to the image's entrypoint+cmd (applied in runtime.Run).
func validateRunArgs(args []string, imageRef string) error {
	if len(args) == 0 && imageRef == "" {
		return fmt.Errorf("no command given and no --image to take an entrypoint from")
	}
	return nil
}

var runCmd = &cobra.Command{
	Use:   "run [flags] -- COMMAND [ARG...]",
	Short: "Run a command in a new set of namespaces",
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := validateRunArgs(args, runImage); err != nil {
			return err
		}
		var ports []network.PortMapping
		for _, p := range runPublish {
			host, ctr, err := network.ParsePortMapping(p)
			if err != nil {
				return err
			}
			ports = append(ports, network.PortMapping{Host: host, Container: ctr})
		}
		var mounts []volume.Mount
		vs := volume.DefaultStore()
		for _, v := range runVolumes {
			m, err := vs.Resolve(v)
			if err != nil {
				return err
			}
			mounts = append(mounts, m)
		}
		spec := runtime.ContainerSpec{
			Hostname:    runHostname,
			Name:        runName,
			Image:       runImage,
			Memory:      runMemory,
			CPU:         runCPU,
			Detach:      runDetach,
			NetworkMode: runNetwork,
			Ports:       ports,
			Mounts:      mounts,
			Args:        args,
			Privileged:  runPrivileged,
		}
		id, err := runtime.Run(spec)
		if err != nil {
			return err
		}
		if runDetach {
			// Print the container id like docker does for detached runs.
			fmt.Println(id)
		}
		return nil
	},
}

func init() {
	runCmd.Flags().StringVar(&runHostname, "hostname", "likedocker", "hostname inside the container")
	runCmd.Flags().StringVar(&runImage, "image", "", "image to use as the container rootfs (name:tag); empty uses the host rootfs")
	runCmd.Flags().StringVar(&runMemory, "memory", "", "memory limit, e.g. 256m or 1g; empty means no limit")
	runCmd.Flags().StringVar(&runCPU, "cpu", "", "cpu limit, e.g. 0.5 or 50%; empty means no limit")
	runCmd.Flags().StringVar(&runName, "name", "", "assign a name to the container")
	runCmd.Flags().BoolVarP(&runDetach, "detach", "d", false, "run container in background and print its id")
	runCmd.Flags().StringVar(&runNetwork, "network", "bridge", "network mode: bridge or none")
	runCmd.Flags().StringArrayVarP(&runPublish, "publish", "p", nil, "publish a container port to the host (host:container)")
	runCmd.Flags().StringArrayVarP(&runVolumes, "volume", "v", nil, "bind mount a volume (name:/path or /host/path:/path)")
	runCmd.Flags().BoolVar(&runPrivileged, "privileged", false, "mount cgroup2 in the container so an inner likedocker can use --memory/--cpu (nested)")
	rootCmd.AddCommand(runCmd)
}
