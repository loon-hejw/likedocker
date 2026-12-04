package rpc

// PostRestore is accepted only on the private host/guest connection while the
// workload cgroup is frozen. No credential values travel in this message.
type PostRestore struct {
	Entropy  []byte `json:"entropy"`
	UnixNano int64  `json:"unix_nano"`
	CacheSeq uint64 `json:"cache_seq"`
	CA       []byte `json:"ca,omitempty"`
}
