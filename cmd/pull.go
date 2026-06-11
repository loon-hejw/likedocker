package cmd

import (
	"fmt"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/hejw/likedocker/internal/auth"
	"github.com/hejw/likedocker/internal/image"
	"github.com/hejw/likedocker/internal/registry"
	"github.com/spf13/cobra"
)

var (
	pullPlatform string
	pullUsername string
	pullPassword string
)

var pullCmd = &cobra.Command{
	Use:   "pull <name:tag>",
	Short: "Pull an image from a registry",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ref := args[0]
		r, err := name.ParseReference(ref, name.Insecure)
		if err != nil {
			return fmt.Errorf("parse ref: %w", err)
		}
		reg := r.Context().RegistryStr()

		var override auth.Credentials
		if pullUsername != "" && pullPassword != "" {
			override = auth.Credentials{Username: pullUsername, Password: pullPassword}
		}
		creds := auth.Resolve(auth.DefaultPath(), reg, override, nil)

		store := image.DefaultStore()
		fmt.Printf("Pulling %s ...\n", ref)
		pulled, err := registry.Pull(store, ref, pullPlatform, creds)
		if err != nil {
			return err
		}
		fmt.Printf("Pulled %s:%s (%d layers, %s)\n",
			pulled.Name, pulled.Tag, len(pulled.Layers), pulled.Platform)
		return nil
	},
}

func init() {
	pullCmd.Flags().StringVar(&pullPlatform, "platform", "", "platform to pull (os/arch); empty uses host linux")
	pullCmd.Flags().StringVar(&pullUsername, "username", "", "registry username (overrides stored credentials)")
	pullCmd.Flags().StringVar(&pullPassword, "password", "", "registry password (overrides stored credentials)")
	rootCmd.AddCommand(pullCmd)
}
