package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"syscall"

	"github.com/hejw/likedocker/internal/auth"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var (
	loginUsername string
	loginPassword string
)

var loginCmd = &cobra.Command{
	Use:   "login <registry>",
	Short: "Store credentials for a registry",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		registry := args[0]
		user := loginUsername
		pass := loginPassword

		reader := bufio.NewReader(os.Stdin)
		if user == "" {
			fmt.Print("Username: ")
			line, err := reader.ReadString('\n')
			if err != nil {
				return fmt.Errorf("read username: %w", err)
			}
			user = strings.TrimSpace(line)
		}
		if pass == "" {
			fmt.Print("Password: ")
			b, err := term.ReadPassword(int(syscall.Stdin))
			fmt.Println()
			if err != nil {
				return fmt.Errorf("read password: %w", err)
			}
			pass = string(b)
		}
		if err := auth.Save(auth.DefaultPath(), registry, auth.Credentials{Username: user, Password: pass}); err != nil {
			return err
		}
		fmt.Printf("Saved credentials for %s\n", registry)
		return nil
	},
}

var logoutCmd = &cobra.Command{
	Use:   "logout <registry>",
	Short: "Remove stored credentials for a registry",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := auth.Remove(auth.DefaultPath(), args[0]); err != nil {
			return err
		}
		fmt.Printf("Removed credentials for %s\n", args[0])
		return nil
	},
}

func init() {
	loginCmd.Flags().StringVarP(&loginUsername, "username", "u", "", "username (skips prompt)")
	loginCmd.Flags().StringVarP(&loginPassword, "password", "p", "", "password (skips prompt)")
	rootCmd.AddCommand(loginCmd)
	rootCmd.AddCommand(logoutCmd)
}
