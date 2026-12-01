package rpc

// GuestImage is stored outside the OCI root on its read-only workload drive.
type GuestImage struct {
	Writable   bool     `json:"-"`
	Env        []string `json:"env,omitempty"`
	WorkingDir string   `json:"working_dir,omitempty"`
	Args       []string `json:"args,omitempty"`
}
